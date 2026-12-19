//! The B+tree itself: searching, inserting with page splits, deleting and
//! range scans, on top of the pager.

use std::path::Path;

use crate::Error;
use crate::node::{
    Internal, Leaf, MAX_KEY, MAX_VALUE, Node, PAGE_SIZE, PageId, split_internal, split_leaf,
};
use crate::pager::Pager;

pub struct Db {
    pager: Pager,
}

/// What an insert into a subtree reports back to its parent: nothing, or
/// "I split: here is the first key of my new right sibling, and its page".
type Split = Option<(Vec<u8>, PageId)>;

/// A key and its value, as returned by a scan.
pub type Entry = (Vec<u8>, Vec<u8>);

#[derive(Debug, Default, Clone, PartialEq)]
pub struct Stats {
    pub keys: u64,
    pub height: usize,
    pub leaf_pages: usize,
    pub internal_pages: usize,
    pub file_pages: u32,
    /// How full leaf pages are on average, in percent.
    pub leaf_fill: f64,
    pub disk_reads: u64,
    pub disk_writes: u64,
}

impl Db {
    pub fn open(path: impl AsRef<Path>) -> Result<Db, Error> {
        Ok(Db {
            pager: Pager::open(path.as_ref())?,
        })
    }

    pub fn len(&self) -> u64 {
        self.pager.header.key_count
    }

    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// Pages read from the file so far (cached pages don't count).
    pub fn disk_reads(&self) -> u64 {
        self.pager.disk_reads
    }

    /// Looks a key up: one page per level of the tree, so about 3 page
    /// reads even for millions of keys.
    pub fn get(&mut self, key: &[u8]) -> Result<Option<Vec<u8>>, Error> {
        let leaf = self.find_leaf(key)?.1;
        Ok(leaf
            .keys
            .binary_search_by(|k| k.as_slice().cmp(key))
            .ok()
            .map(|i| leaf.values[i].clone()))
    }

    // Walks from the root down to the leaf that would hold `key`.
    fn find_leaf(&mut self, key: &[u8]) -> Result<(PageId, Leaf), Error> {
        let mut id = self.pager.header.root;
        for _ in 0..64 {
            match self.pager.get(id)? {
                Node::Leaf(leaf) => return Ok((id, leaf)),
                Node::Internal(node) => id = node.children[node.child_index(key)],
            }
        }
        Err(Error::Corrupt(
            "the tree is more than 64 levels deep (a cycle?)".into(),
        ))
    }

    /// Inserts or replaces a key. Returns the old value, if there was one.
    pub fn put(&mut self, key: &[u8], value: &[u8]) -> Result<Option<Vec<u8>>, Error> {
        if key.len() > MAX_KEY {
            return Err(Error::KeyTooLarge(key.len()));
        }
        if value.len() > MAX_VALUE {
            return Err(Error::ValueTooLarge(value.len()));
        }
        let root = self.pager.header.root;
        let mut old = None;
        if let Some((separator, right)) = self.insert(root, key, value, &mut old, 0)? {
            // The root itself split, so the tree grows one level taller.
            // This is the only way a B+tree gets taller, which keeps every
            // leaf at the same depth.
            let new_root = self.pager.allocate();
            let node = Internal {
                keys: vec![separator],
                children: vec![root, right],
            };
            self.pager.put(new_root, Node::Internal(node));
            self.pager.set_root(new_root);
        }
        if old.is_none() {
            self.pager.add_keys(1);
        }
        Ok(old)
    }

    fn insert(
        &mut self,
        id: PageId,
        key: &[u8],
        value: &[u8],
        old: &mut Option<Vec<u8>>,
        depth: usize,
    ) -> Result<Split, Error> {
        if depth > 64 {
            return Err(Error::Corrupt(
                "the tree is more than 64 levels deep (a cycle?)".into(),
            ));
        }
        match self.pager.get(id)? {
            Node::Leaf(mut leaf) => {
                match leaf.keys.binary_search_by(|k| k.as_slice().cmp(key)) {
                    Ok(i) => *old = Some(std::mem::replace(&mut leaf.values[i], value.to_vec())),
                    Err(i) => {
                        leaf.keys.insert(i, key.to_vec());
                        leaf.values.insert(i, value.to_vec());
                    }
                }
                if leaf.encoded_len() <= PAGE_SIZE {
                    self.pager.put(id, Node::Leaf(leaf));
                    return Ok(None);
                }
                // Too big for one page: move the upper half to a new page
                // and link it into the chain of leaves.
                let right = split_leaf(&mut leaf);
                let right_id = self.pager.allocate();
                leaf.next = right_id;
                let separator = right.keys[0].clone();
                self.pager.put(id, Node::Leaf(leaf));
                self.pager.put(right_id, Node::Leaf(right));
                Ok(Some((separator, right_id)))
            }
            Node::Internal(mut node) => {
                let i = node.child_index(key);
                let Some((separator, new_child)) =
                    self.insert(node.children[i], key, value, old, depth + 1)?
                else {
                    return Ok(None);
                };
                // A child split: add its new sibling next to it.
                node.keys.insert(i, separator);
                node.children.insert(i + 1, new_child);
                if node.encoded_len() <= PAGE_SIZE {
                    self.pager.put(id, Node::Internal(node));
                    return Ok(None);
                }
                let (up, right) = split_internal(&mut node);
                let right_id = self.pager.allocate();
                self.pager.put(id, Node::Internal(node));
                self.pager.put(right_id, Node::Internal(right));
                Ok(Some((up, right_id)))
            }
        }
    }

    /// Removes a key. Returns its value, if it was there.
    ///
    /// Pages are not merged when they get emptier. Many real databases do
    /// the same and leave the space for future inserts (see the README).
    pub fn delete(&mut self, key: &[u8]) -> Result<Option<Vec<u8>>, Error> {
        let (id, mut leaf) = self.find_leaf(key)?;
        let Ok(i) = leaf.keys.binary_search_by(|k| k.as_slice().cmp(key)) else {
            return Ok(None);
        };
        leaf.keys.remove(i);
        let value = leaf.values.remove(i);
        self.pager.put(id, Node::Leaf(leaf));
        self.pager.add_keys(-1);
        Ok(Some(value))
    }

    /// Keys in `[from, to)` in order (either end may be open), at most
    /// `limit` of them. Finds the first leaf by searching, then just
    /// follows the `next` links along the bottom of the tree.
    pub fn scan(
        &mut self,
        from: Option<&[u8]>,
        to: Option<&[u8]>,
        limit: usize,
    ) -> Result<Vec<Entry>, Error> {
        let mut out = Vec::new();
        let (_, mut leaf) = self.find_leaf(from.unwrap_or(&[]))?;
        let mut hops = 0;
        loop {
            for (k, v) in leaf.keys.iter().zip(&leaf.values) {
                if from.is_some_and(|f| k.as_slice() < f) {
                    continue;
                }
                if to.is_some_and(|t| k.as_slice() >= t) || out.len() >= limit {
                    return Ok(out);
                }
                out.push((k.clone(), v.clone()));
            }
            if leaf.next == 0 {
                return Ok(out);
            }
            hops += 1;
            if hops > self.pager.header.page_count {
                return Err(Error::Corrupt("the leaf chain has a cycle".into()));
            }
            leaf = match self.pager.get(leaf.next)? {
                Node::Leaf(l) => l,
                Node::Internal(_) => {
                    return Err(Error::Corrupt("a leaf points to an internal page".into()));
                }
            };
        }
    }

    /// Writes all changes to disk.
    pub fn flush(&mut self) -> Result<(), Error> {
        self.pager.flush()
    }

    pub fn stats(&mut self) -> Result<Stats, Error> {
        let mut s = Stats {
            keys: self.len(),
            file_pages: self.pager.header.page_count,
            ..Stats::default()
        };
        let mut used = 0usize;
        let mut level = vec![self.pager.header.root];
        while !level.is_empty() {
            s.height += 1;
            let mut next = Vec::new();
            for id in level {
                match self.pager.get(id)? {
                    Node::Leaf(l) => {
                        s.leaf_pages += 1;
                        used += l.encoded_len();
                    }
                    Node::Internal(n) => {
                        s.internal_pages += 1;
                        next.extend(n.children);
                    }
                }
            }
            level = next;
        }
        s.leaf_fill = 100.0 * used as f64 / (s.leaf_pages * PAGE_SIZE) as f64;
        s.disk_reads = self.pager.disk_reads;
        s.disk_writes = self.pager.disk_writes;
        Ok(s)
    }

    /// Checks every rule a B+tree must follow. Used by the tests after
    /// random operations, and by the `check` command. Returns the first
    /// problem found.
    pub fn check(&mut self) -> Result<(), Error> {
        let mut leaves = Vec::new();
        let mut leaf_depth = None;
        let mut count = 0u64;
        let root = self.pager.header.root;
        self.check_node(
            root,
            None,
            None,
            0,
            &mut leaf_depth,
            &mut leaves,
            &mut count,
        )?;
        if count != self.len() {
            return Err(Error::Corrupt(format!(
                "header counts {} keys, the tree has {count}",
                self.len()
            )));
        }
        // The leaf chain must visit the leaves in exactly tree order.
        for pair in leaves.windows(2) {
            let Node::Leaf(l) = self.pager.get(pair[0])? else {
                unreachable!()
            };
            if l.next != pair[1] {
                return Err(Error::Corrupt(format!(
                    "leaf {} points to {}, expected {}",
                    pair[0], l.next, pair[1]
                )));
            }
        }
        if let Some(&last) = leaves.last()
            && let Node::Leaf(l) = self.pager.get(last)?
            && l.next != 0
        {
            return Err(Error::Corrupt(format!(
                "the last leaf {last} points to {}",
                l.next
            )));
        }
        Ok(())
    }

    #[allow(clippy::too_many_arguments)]
    fn check_node(
        &mut self,
        id: PageId,
        lo: Option<&[u8]>,
        hi: Option<&[u8]>,
        depth: usize,
        leaf_depth: &mut Option<usize>,
        leaves: &mut Vec<PageId>,
        count: &mut u64,
    ) -> Result<(), Error> {
        let bad = |msg: String| Err(Error::Corrupt(format!("page {id}: {msg}")));
        if depth > 64 {
            return bad("too deep".into());
        }
        let node = self.pager.get(id)?;
        if !node.fits() {
            return bad("larger than a page".into());
        }
        let keys = match &node {
            Node::Leaf(l) => &l.keys,
            Node::Internal(n) => &n.keys,
        };
        if keys.windows(2).any(|w| w[0] >= w[1]) {
            return bad("keys are not in order".into());
        }
        if keys.iter().any(|k| {
            lo.is_some_and(|lo| k.as_slice() < lo) || hi.is_some_and(|hi| k.as_slice() >= hi)
        }) {
            return bad("a key is outside the range its parent allows".into());
        }
        match node {
            Node::Leaf(l) => {
                if *leaf_depth.get_or_insert(depth) != depth {
                    return bad("leaves are at different depths".into());
                }
                leaves.push(id);
                *count += l.keys.len() as u64;
            }
            Node::Internal(n) => {
                if n.children.len() != n.keys.len() + 1 || n.keys.is_empty() {
                    return bad(format!(
                        "{} keys but {} children",
                        n.keys.len(),
                        n.children.len()
                    ));
                }
                for (i, &child) in n.children.iter().enumerate() {
                    let child_lo = if i == 0 {
                        lo
                    } else {
                        Some(n.keys[i - 1].as_slice())
                    };
                    let child_hi = if i == n.keys.len() {
                        hi
                    } else {
                        Some(n.keys[i].as_slice())
                    };
                    self.check_node(
                        child,
                        child_lo,
                        child_hi,
                        depth + 1,
                        leaf_depth,
                        leaves,
                        count,
                    )?;
                }
            }
        }
        Ok(())
    }

    /// Draws the tree (for small databases), e.g.
    /// `[p3: "m"]` over `{p1: a b c}` and `{p2: m n}`.
    pub fn dump(&mut self) -> Result<String, Error> {
        let mut out = String::new();
        let root = self.pager.header.root;
        self.dump_node(root, 0, &mut out)?;
        Ok(out)
    }

    fn dump_node(&mut self, id: PageId, depth: usize, out: &mut String) -> Result<(), Error> {
        let pad = "    ".repeat(depth);
        match self.pager.get(id)? {
            Node::Leaf(l) => {
                let keys: Vec<String> = l.keys.iter().map(|k| show(k)).collect();
                let next = if l.next == 0 {
                    String::new()
                } else {
                    format!(" → p{}", l.next)
                };
                out.push_str(&format!("{pad}leaf p{id}: {}{next}\n", keys.join(" ")));
            }
            Node::Internal(n) => {
                let keys: Vec<String> = n.keys.iter().map(|k| show(k)).collect();
                out.push_str(&format!("{pad}internal p{id}: {}\n", keys.join(" | ")));
                for child in n.children {
                    self.dump_node(child, depth + 1, out)?;
                }
            }
        }
        Ok(())
    }
}

/// A key or value as text if it's printable, otherwise as hex.
pub fn show(bytes: &[u8]) -> String {
    match std::str::from_utf8(bytes) {
        Ok(s) if !s.chars().any(char::is_control) => s.to_string(),
        _ => format!(
            "0x{}",
            bytes.iter().map(|b| format!("{b:02x}")).collect::<String>()
        ),
    }
}

impl Drop for Db {
    fn drop(&mut self) {
        // Best effort; call flush() yourself to see errors.
        let _ = self.pager.flush();
    }
}
