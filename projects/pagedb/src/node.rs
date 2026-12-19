//! B+tree nodes and how they are laid out inside a 4 KiB page.
//!
//! A database file is an array of fixed-size pages. Page 0 is the header;
//! every other page holds one node of the tree:
//!
//! ```text
//! leaf page                          internal page
//! ┌──────┬───────┬──────────┐        ┌──────┬───────┬──────────┐
//! │ kind │ count │ next     │        │ kind │ count │ child 0  │
//! ├──────┴───────┴──────────┤        ├──────┴───────┴──────────┤
//! │ klen key  vlen value    │        │ klen key  child 1       │
//! │ klen key  vlen value    │        │ klen key  child 2       │
//! │ ...                     │        │ ...                     │
//! └─────────────────────────┘        └─────────────────────────┘
//! ```
//!
//! Leaves hold the actual keys and values, sorted, and point to the next
//! leaf so a range scan can walk along the bottom of the tree. Internal
//! nodes hold only separator keys and child page numbers.

use crate::Error;

pub type PageId = u32;

pub const PAGE_SIZE: usize = 4096;
/// Largest key and value accepted. Small enough that any node that
/// overflows a page can be split into two halves that each fit.
pub const MAX_KEY: usize = 256;
pub const MAX_VALUE: usize = 1024;

const LEAF: u8 = 1;
const INTERNAL: u8 = 2;
const NODE_HEADER: usize = 1 + 2 + 4; // kind, count, next / child 0

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Node {
    Leaf(Leaf),
    Internal(Internal),
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Leaf {
    pub keys: Vec<Vec<u8>>,
    pub values: Vec<Vec<u8>>,
    /// The leaf to the right, for range scans (0 = this is the last leaf,
    /// since page 0 is the file header and never a node).
    pub next: PageId,
}

/// `children[i]` holds keys smaller than `keys[i]`; `children[i + 1]` holds
/// keys greater than or equal to it. So there is always one more child
/// than keys.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Internal {
    pub keys: Vec<Vec<u8>>,
    pub children: Vec<PageId>,
}

impl Leaf {
    pub fn encoded_len(&self) -> usize {
        NODE_HEADER
            + self
                .keys
                .iter()
                .zip(&self.values)
                .map(|(k, v)| 4 + k.len() + v.len())
                .sum::<usize>()
    }
}

impl Internal {
    pub fn encoded_len(&self) -> usize {
        NODE_HEADER + self.keys.iter().map(|k| 2 + k.len() + 4).sum::<usize>()
    }

    /// Which child to follow for `key`: the number of separators <= key.
    pub fn child_index(&self, key: &[u8]) -> usize {
        self.keys.partition_point(|k| k.as_slice() <= key)
    }
}

impl Node {
    pub fn encoded_len(&self) -> usize {
        match self {
            Node::Leaf(l) => l.encoded_len(),
            Node::Internal(n) => n.encoded_len(),
        }
    }

    pub fn fits(&self) -> bool {
        self.encoded_len() <= PAGE_SIZE
    }

    /// Writes the node into a page buffer.
    pub fn encode(&self) -> Vec<u8> {
        let mut page = Vec::with_capacity(PAGE_SIZE);
        match self {
            Node::Leaf(l) => {
                page.push(LEAF);
                page.extend_from_slice(&(l.keys.len() as u16).to_le_bytes());
                page.extend_from_slice(&l.next.to_le_bytes());
                for (k, v) in l.keys.iter().zip(&l.values) {
                    page.extend_from_slice(&(k.len() as u16).to_le_bytes());
                    page.extend_from_slice(k);
                    page.extend_from_slice(&(v.len() as u16).to_le_bytes());
                    page.extend_from_slice(v);
                }
            }
            Node::Internal(n) => {
                page.push(INTERNAL);
                page.extend_from_slice(&(n.keys.len() as u16).to_le_bytes());
                page.extend_from_slice(&n.children[0].to_le_bytes());
                for (k, child) in n.keys.iter().zip(&n.children[1..]) {
                    page.extend_from_slice(&(k.len() as u16).to_le_bytes());
                    page.extend_from_slice(k);
                    page.extend_from_slice(&child.to_le_bytes());
                }
            }
        }
        assert!(page.len() <= PAGE_SIZE, "node does not fit in a page");
        page.resize(PAGE_SIZE, 0);
        page
    }

    /// Reads a node back. Every length is checked against the page, so a
    /// damaged file gives an error instead of a panic or garbage.
    pub fn decode(id: PageId, page: &[u8]) -> Result<Node, Error> {
        let corrupt = |what: &str| Error::Corrupt(format!("page {id}: {what}"));
        let mut r = Reader { buf: page, pos: 0 };
        let kind = r.u8().ok_or_else(|| corrupt("truncated"))?;
        let count = r.u16().ok_or_else(|| corrupt("truncated"))? as usize;
        let extra = r.u32().ok_or_else(|| corrupt("truncated"))?;
        match kind {
            LEAF => {
                let mut leaf = Leaf {
                    next: extra,
                    ..Leaf::default()
                };
                for _ in 0..count {
                    let k = r.bytes16().ok_or_else(|| corrupt("bad key length"))?;
                    let v = r.bytes16().ok_or_else(|| corrupt("bad value length"))?;
                    leaf.keys.push(k.to_vec());
                    leaf.values.push(v.to_vec());
                }
                Ok(Node::Leaf(leaf))
            }
            INTERNAL => {
                let mut node = Internal {
                    keys: Vec::with_capacity(count),
                    children: vec![extra],
                };
                for _ in 0..count {
                    let k = r.bytes16().ok_or_else(|| corrupt("bad key length"))?;
                    let child = r.u32().ok_or_else(|| corrupt("truncated"))?;
                    node.keys.push(k.to_vec());
                    node.children.push(child);
                }
                Ok(Node::Internal(node))
            }
            other => Err(corrupt(&format!("unknown node kind {other}"))),
        }
    }
}

struct Reader<'a> {
    buf: &'a [u8],
    pos: usize,
}

impl<'a> Reader<'a> {
    fn take(&mut self, n: usize) -> Option<&'a [u8]> {
        let s = self.buf.get(self.pos..self.pos.checked_add(n)?)?;
        self.pos += n;
        Some(s)
    }
    fn u8(&mut self) -> Option<u8> {
        Some(self.take(1)?[0])
    }
    fn u16(&mut self) -> Option<u16> {
        Some(u16::from_le_bytes(self.take(2)?.try_into().ok()?))
    }
    fn u32(&mut self) -> Option<u32> {
        Some(u32::from_le_bytes(self.take(4)?.try_into().ok()?))
    }
    fn bytes16(&mut self) -> Option<&'a [u8]> {
        let n = self.u16()? as usize;
        self.take(n)
    }
}

/// Splits an overflowing leaf in two by size, so both halves fit. Returns
/// the right half; `leaf` keeps the left half.
pub fn split_leaf(leaf: &mut Leaf) -> Leaf {
    let total = leaf.encoded_len() - NODE_HEADER;
    let mut acc = 0;
    let mut at = 0;
    for (i, (k, v)) in leaf.keys.iter().zip(&leaf.values).enumerate() {
        acc += 4 + k.len() + v.len();
        if acc * 2 >= total {
            at = i + 1;
            break;
        }
    }
    // Keep at least one entry on each side.
    let at = at.clamp(1, leaf.keys.len() - 1);
    Leaf {
        keys: leaf.keys.split_off(at),
        values: leaf.values.split_off(at),
        next: leaf.next,
    }
}

/// Splits an overflowing internal node around its middle key, which moves
/// up to the parent. Returns (separator, right half).
pub fn split_internal(node: &mut Internal) -> (Vec<u8>, Internal) {
    let mid = node.keys.len() / 2;
    let right_keys = node.keys.split_off(mid + 1);
    let separator = node.keys.pop().expect("mid key exists");
    let right_children = node.children.split_off(mid + 1);
    (
        separator,
        Internal {
            keys: right_keys,
            children: right_children,
        },
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nodes_round_trip_through_a_page() {
        let leaf = Node::Leaf(Leaf {
            keys: vec![b"a".to_vec(), b"bb".to_vec()],
            values: vec![vec![], b"xyz".to_vec()],
            next: 42,
        });
        let internal = Node::Internal(Internal {
            keys: vec![b"m".to_vec()],
            children: vec![3, 9],
        });
        for node in [leaf, internal] {
            let page = node.encode();
            assert_eq!(page.len(), PAGE_SIZE);
            assert_eq!(Node::decode(1, &page).unwrap(), node);
        }
    }

    #[test]
    fn truncated_lengths_are_errors() {
        let mut page = Node::Leaf(Leaf {
            keys: vec![b"key".to_vec()],
            values: vec![b"v".to_vec()],
            next: 0,
        })
        .encode();
        page[7] = 0xff; // key length 0xff03: runs past the page
        page[8] = 0xff;
        assert!(matches!(Node::decode(5, &page), Err(Error::Corrupt(m)) if m.contains("page 5")));
    }

    #[test]
    fn splits_keep_both_halves_within_a_page() {
        let mut leaf = Leaf::default();
        for i in 0..5u8 {
            leaf.keys.push(vec![i; MAX_KEY]);
            leaf.values.push(vec![i; MAX_VALUE]);
        }
        assert!(leaf.encoded_len() > PAGE_SIZE);
        let right = split_leaf(&mut leaf);
        assert!(leaf.encoded_len() <= PAGE_SIZE && right.encoded_len() <= PAGE_SIZE);
        assert_eq!(leaf.keys.len() + right.keys.len(), 5);
        assert!(leaf.keys.last() < right.keys.first());

        let mut node = Internal {
            keys: (0..5u8).map(|i| vec![i]).collect(),
            children: (10..16).collect(),
        };
        let (up, right) = split_internal(&mut node);
        assert_eq!(up, vec![2]);
        assert_eq!((node.keys.len(), node.children.len()), (2, 3));
        assert_eq!((right.keys.len(), right.children,), (2, vec![13, 14, 15]));
    }
}
