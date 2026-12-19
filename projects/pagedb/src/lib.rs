//! pagedb: a small on-disk key-value database built on a B+tree.
//!
//! ```no_run
//! let mut db = pagedb::Db::open("shop.db")?;
//! db.put(b"item:1001", b"Basmati rice 5kg")?;
//! assert_eq!(db.get(b"item:1001")?, Some(b"Basmati rice 5kg".to_vec()));
//! for (key, value) in db.scan(Some(b"item:"), Some(b"item;"), 100)? {
//!     println!("{} = {}", pagedb::show(&key), pagedb::show(&value));
//! }
//! db.flush()?;
//! # Ok::<(), pagedb::Error>(())
//! ```

pub mod db;
pub mod node;
pub mod pager;

pub use db::{Db, Entry, Stats, show};
pub use node::{MAX_KEY, MAX_VALUE, PAGE_SIZE};

use std::fmt;

#[derive(Debug)]
pub enum Error {
    Io(std::io::Error),
    /// The file is damaged or isn't a pagedb file.
    Corrupt(String),
    KeyTooLarge(usize),
    ValueTooLarge(usize),
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Io(e) => write!(f, "{e}"),
            Error::Corrupt(why) => write!(f, "corrupt database: {why}"),
            Error::KeyTooLarge(n) => write!(f, "key is {n} bytes; the limit is {MAX_KEY}"),
            Error::ValueTooLarge(n) => write!(f, "value is {n} bytes; the limit is {MAX_VALUE}"),
        }
    }
}

impl std::error::Error for Error {}

impl From<std::io::Error> for Error {
    fn from(e: std::io::Error) -> Error {
        Error::Io(e)
    }
}
