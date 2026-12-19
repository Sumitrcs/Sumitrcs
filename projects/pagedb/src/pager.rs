//! The pager: reads and writes whole pages, and keeps recently used ones in
//! memory so the tree doesn't hit the disk for every step.
//!
//! Changes stay in memory ("dirty" pages) until `flush`, which writes them
//! out, then the header, then asks the operating system to really put them
//! on disk (fsync).

use std::collections::{HashMap, HashSet};
use std::fs::{File, OpenOptions};
use std::io::{Read, Seek, SeekFrom, Write};
use std::path::Path;

use crate::Error;
use crate::node::{Leaf, Node, PAGE_SIZE, PageId};

const MAGIC: &[u8; 8] = b"PAGEDB01";
/// How many decoded pages to keep in memory (4 MiB worth).
const CACHE_PAGES: usize = 1024;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Header {
    pub root: PageId,
    pub page_count: u32,
    pub key_count: u64,
}

impl Header {
    fn encode(&self) -> Vec<u8> {
        let mut page = Vec::with_capacity(PAGE_SIZE);
        page.extend_from_slice(MAGIC);
        page.extend_from_slice(&(PAGE_SIZE as u32).to_le_bytes());
        page.extend_from_slice(&self.root.to_le_bytes());
        page.extend_from_slice(&self.page_count.to_le_bytes());
        page.extend_from_slice(&self.key_count.to_le_bytes());
        page.resize(PAGE_SIZE, 0);
        page
    }

    fn decode(page: &[u8]) -> Result<Header, Error> {
        if &page[..8] != MAGIC {
            return Err(Error::Corrupt(
                "not a pagedb file (wrong magic number)".into(),
            ));
        }
        let u32_at = |at: usize| u32::from_le_bytes(page[at..at + 4].try_into().unwrap());
        if u32_at(8) as usize != PAGE_SIZE {
            return Err(Error::Corrupt(format!(
                "page size {} is not {PAGE_SIZE}",
                u32_at(8)
            )));
        }
        Ok(Header {
            root: u32_at(12),
            page_count: u32_at(16),
            key_count: u64::from_le_bytes(page[20..28].try_into().unwrap()),
        })
    }
}

pub struct Pager {
    file: File,
    pub header: Header,
    cache: HashMap<PageId, Node>,
    dirty: HashSet<PageId>,
    header_dirty: bool,
    /// Pages actually read from / written to the file, for `stats`.
    pub disk_reads: u64,
    pub disk_writes: u64,
}

impl Pager {
    /// Opens a database file, creating an empty one if it doesn't exist.
    pub fn open(path: &Path) -> Result<Pager, Error> {
        let file = OpenOptions::new()
            .read(true)
            .write(true)
            .create(true)
            .truncate(false)
            .open(path)?;
        let len = file.metadata()?.len();
        let mut pager = Pager {
            file,
            header: Header {
                root: 1,
                page_count: 2,
                key_count: 0,
            },
            cache: HashMap::new(),
            dirty: HashSet::new(),
            header_dirty: false,
            disk_reads: 0,
            disk_writes: 0,
        };
        if len == 0 {
            // A new database: the header page and one empty leaf as the root.
            pager.put(1, Node::Leaf(Leaf::default()));
            pager.header_dirty = true;
            pager.flush()?;
            return Ok(pager);
        }
        if len % PAGE_SIZE as u64 != 0 {
            return Err(Error::Corrupt(format!(
                "file size {len} is not a multiple of {PAGE_SIZE}"
            )));
        }
        let mut page = vec![0; PAGE_SIZE];
        pager.file.read_exact(&mut page)?;
        pager.header = Header::decode(&page)?;
        let h = pager.header;
        if h.page_count as u64 * PAGE_SIZE as u64 > len || h.root == 0 || h.root >= h.page_count {
            return Err(Error::Corrupt(format!(
                "header says {} pages, root {}, but the file has {}",
                h.page_count,
                h.root,
                len / PAGE_SIZE as u64
            )));
        }
        Ok(pager)
    }

    /// Returns a copy of a page's node, from the cache or the file.
    pub fn get(&mut self, id: PageId) -> Result<Node, Error> {
        if let Some(node) = self.cache.get(&id) {
            return Ok(node.clone());
        }
        if id == 0 || id >= self.header.page_count {
            return Err(Error::Corrupt(format!("page {id} is out of range")));
        }
        let mut page = vec![0; PAGE_SIZE];
        self.file
            .seek(SeekFrom::Start(id as u64 * PAGE_SIZE as u64))?;
        self.file.read_exact(&mut page)?;
        self.disk_reads += 1;
        let node = Node::decode(id, &page)?;
        self.make_room()?;
        self.cache.insert(id, node.clone());
        Ok(node)
    }

    /// Replaces a page's node in memory; it's written out at the next flush.
    pub fn put(&mut self, id: PageId, node: Node) {
        debug_assert!(node.fits());
        self.cache.insert(id, node);
        self.dirty.insert(id);
    }

    /// A fresh page number at the end of the file.
    pub fn allocate(&mut self) -> PageId {
        let id = self.header.page_count;
        self.header.page_count += 1;
        self.header_dirty = true;
        id
    }

    pub fn set_root(&mut self, root: PageId) {
        self.header.root = root;
        self.header_dirty = true;
    }

    pub fn add_keys(&mut self, delta: i64) {
        self.header.key_count = self.header.key_count.wrapping_add_signed(delta);
        self.header_dirty = true;
    }

    // When the cache is full, write out what's dirty and forget everything.
    // Crude compared to a real LRU cache, but always correct.
    fn make_room(&mut self) -> Result<(), Error> {
        if self.cache.len() >= CACHE_PAGES {
            self.write_dirty()?;
            self.cache.clear();
        }
        Ok(())
    }

    fn write_dirty(&mut self) -> Result<(), Error> {
        let mut ids: Vec<PageId> = self.dirty.drain().collect();
        ids.sort_unstable(); // write in file order
        for id in ids {
            let page = self.cache[&id].encode();
            self.file
                .seek(SeekFrom::Start(id as u64 * PAGE_SIZE as u64))?;
            self.file.write_all(&page)?;
            self.disk_writes += 1;
        }
        Ok(())
    }

    /// Writes all changes to the file and waits until they are on disk.
    pub fn flush(&mut self) -> Result<(), Error> {
        if self.dirty.is_empty() && !self.header_dirty {
            return Ok(());
        }
        self.write_dirty()?;
        // The header goes last: it's what makes new pages reachable.
        self.file.seek(SeekFrom::Start(0))?;
        self.file.write_all(&self.header.encode())?;
        self.disk_writes += 1;
        self.header_dirty = false;
        self.file.sync_data()?;
        Ok(())
    }
}
