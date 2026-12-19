use std::collections::BTreeMap;
use std::path::PathBuf;

use pagedb::{Db, Error, MAX_KEY, MAX_VALUE, PAGE_SIZE};

/// A fresh file path under the system temp folder, removed on drop.
struct TempFile(PathBuf);

impl TempFile {
    fn new(name: &str) -> TempFile {
        let path = std::env::temp_dir().join(format!("pagedb-test-{}-{name}", std::process::id()));
        let _ = std::fs::remove_file(&path);
        TempFile(path)
    }
}

impl Drop for TempFile {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

struct Rng(u64);

impl Rng {
    fn next(&mut self) -> u64 {
        self.0 ^= self.0 << 13;
        self.0 ^= self.0 >> 7;
        self.0 ^= self.0 << 17;
        self.0
    }
    fn below(&mut self, n: u64) -> u64 {
        self.next() % n
    }
}

#[test]
fn put_get_replace_delete() {
    let f = TempFile::new("basic");
    let mut db = Db::open(&f.0).unwrap();
    assert!(db.is_empty());
    assert_eq!(db.put(b"apple", b"red").unwrap(), None);
    assert_eq!(db.put(b"banana", b"yellow").unwrap(), None);
    assert_eq!(db.get(b"apple").unwrap(), Some(b"red".to_vec()));
    assert_eq!(db.get(b"cherry").unwrap(), None);
    assert_eq!(db.put(b"apple", b"green").unwrap(), Some(b"red".to_vec()));
    assert_eq!(db.len(), 2);
    assert_eq!(db.delete(b"apple").unwrap(), Some(b"green".to_vec()));
    assert_eq!(db.delete(b"apple").unwrap(), None);
    assert_eq!(db.get(b"apple").unwrap(), None);
    assert_eq!(db.len(), 1);
    // Empty keys and values are allowed.
    db.put(b"", b"").unwrap();
    assert_eq!(db.get(b"").unwrap(), Some(Vec::new()));
    db.check().unwrap();
}

#[test]
fn matches_a_btreemap_over_random_operations() {
    let f = TempFile::new("random");
    let mut db = Db::open(&f.0).unwrap();
    let mut model = BTreeMap::new();
    let mut rng = Rng(42);
    for step in 0..60_000 {
        let key = format!("k{:05}", rng.below(20_000)).into_bytes();
        match rng.below(10) {
            0..=5 => {
                let len = rng.below(60) as usize;
                let value = vec![b'a' + (step % 26) as u8; len];
                assert_eq!(db.put(&key, &value).unwrap(), model.insert(key, value));
            }
            6..=7 => assert_eq!(db.delete(&key).unwrap(), model.remove(&key)),
            _ => assert_eq!(db.get(&key).unwrap(), model.get(&key).cloned()),
        }
        if step % 10_000 == 0 {
            db.check().unwrap();
        }
    }
    assert_eq!(db.len(), model.len() as u64);
    db.check().unwrap();
    let all = db.scan(None, None, usize::MAX).unwrap();
    assert_eq!(all, model.into_iter().collect::<Vec<_>>());
    assert!(
        db.stats().unwrap().height >= 2,
        "the tree should have grown"
    );
}

#[test]
fn survives_close_and_reopen() {
    let f = TempFile::new("reopen");
    let mut model = BTreeMap::new();
    let mut rng = Rng(7);
    for round in 0..5 {
        let mut db = Db::open(&f.0).unwrap();
        assert_eq!(db.len(), model.len() as u64, "round {round}");
        for _ in 0..3_000 {
            let key = rng.below(1_000_000).to_be_bytes().to_vec(); // binary keys sort numerically
            let value = rng.next().to_le_bytes().repeat(1 + rng.below(8) as usize);
            db.put(&key, &value).unwrap();
            model.insert(key, value);
        }
        for _ in 0..500 {
            let key = rng.below(1_000_000).to_be_bytes().to_vec();
            assert_eq!(db.delete(&key).unwrap(), model.remove(&key));
        }
        if round % 2 == 0 {
            db.flush().unwrap(); // odd rounds rely on the flush when db is dropped
        }
    }
    let mut db = Db::open(&f.0).unwrap();
    db.check().unwrap();
    assert_eq!(
        db.scan(None, None, usize::MAX).unwrap(),
        model.into_iter().collect::<Vec<_>>()
    );
}

#[test]
fn range_scans() {
    let f = TempFile::new("scan");
    let mut db = Db::open(&f.0).unwrap();
    for i in 0..5_000u32 {
        db.put(
            format!("order:{i:05}").as_bytes(),
            format!("{}", i * 10).as_bytes(),
        )
        .unwrap();
        db.put(format!("user:{i:05}").as_bytes(), b"x").unwrap();
    }
    let keys = |rows: Vec<(Vec<u8>, Vec<u8>)>| {
        rows.into_iter()
            .map(|(k, _)| String::from_utf8(k).unwrap())
            .collect::<Vec<_>>()
    };
    // A prefix: everything from "order:" up to (not including) "order;", the next byte.
    let orders = db
        .scan(Some(b"order:"), Some(b"order;"), usize::MAX)
        .unwrap();
    assert_eq!(orders.len(), 5_000);
    assert_eq!(orders[1234], (b"order:01234".to_vec(), b"12340".to_vec()));
    assert_eq!(
        keys(
            db.scan(Some(b"order:04998"), Some(b"user:00002"), usize::MAX)
                .unwrap()
        ),
        ["order:04998", "order:04999", "user:00000", "user:00001"]
    );
    assert_eq!(
        keys(db.scan(Some(b"user:04999"), None, usize::MAX).unwrap()),
        ["user:04999"]
    );
    assert_eq!(db.scan(Some(b"zzz"), None, usize::MAX).unwrap(), []);
    assert_eq!(
        db.scan(Some(b"b"), Some(b"a"), usize::MAX).unwrap(),
        [],
        "an empty range"
    );
    assert_eq!(
        keys(db.scan(None, None, 3).unwrap()),
        ["order:00000", "order:00001", "order:00002"]
    );
    // Deleting a whole stretch leaves empty leaves in the chain; scans skip them.
    for i in 100..4_900u32 {
        db.delete(format!("order:{i:05}").as_bytes()).unwrap();
    }
    let rest = db
        .scan(Some(b"order:"), Some(b"order;"), usize::MAX)
        .unwrap();
    assert_eq!(rest.len(), 200);
    assert_eq!(rest[100].0, b"order:04900");
    db.check().unwrap();
}

#[test]
fn sequential_and_reverse_inserts_build_valid_trees() {
    for reverse in [false, true] {
        let f = TempFile::new(if reverse { "rev" } else { "seq" });
        let mut db = Db::open(&f.0).unwrap();
        let mut ids: Vec<u32> = (0..20_000).collect();
        if reverse {
            ids.reverse();
        }
        for i in ids {
            db.put(&i.to_be_bytes(), b"value").unwrap();
        }
        db.check().unwrap();
        let s = db.stats().unwrap();
        assert_eq!(s.keys, 20_000);
        assert!(
            s.leaf_fill > 45.0,
            "splits keep leaves at least about half full: {:.0}%",
            s.leaf_fill
        );
    }
}

#[test]
fn largest_keys_and_values_split_correctly() {
    let f = TempFile::new("large");
    let mut db = Db::open(&f.0).unwrap();
    let mut rng = Rng(99);
    for i in 0..400u32 {
        let mut key = vec![b'k'; MAX_KEY];
        key[..4].copy_from_slice(&(rng.next() as u32).to_be_bytes());
        let value = vec![(i % 251) as u8; MAX_VALUE];
        db.put(&key, &value).unwrap();
    }
    db.check().unwrap();
    // Every page, internal ones included, must have fit.
    let s = db.stats().unwrap();
    assert!(s.internal_pages > 1 && s.height >= 3, "{s:?}");
}

#[test]
fn too_large_keys_and_values_are_rejected() {
    let f = TempFile::new("limits");
    let mut db = Db::open(&f.0).unwrap();
    assert!(matches!(
        db.put(&vec![0; MAX_KEY + 1], b"v"),
        Err(Error::KeyTooLarge(257))
    ));
    assert!(matches!(
        db.put(b"k", &vec![0; MAX_VALUE + 1]),
        Err(Error::ValueTooLarge(1025))
    ));
    assert!(db.is_empty());
    assert_eq!(
        Error::KeyTooLarge(300).to_string(),
        "key is 300 bytes; the limit is 256"
    );
}

#[test]
fn damaged_files_are_reported_not_trusted() {
    let f = TempFile::new("corrupt");
    std::fs::write(&f.0, vec![0u8; PAGE_SIZE]).unwrap();
    assert!(matches!(Db::open(&f.0), Err(Error::Corrupt(m)) if m.contains("magic")));

    std::fs::write(&f.0, b"hello").unwrap();
    assert!(matches!(Db::open(&f.0), Err(Error::Corrupt(m)) if m.contains("multiple")));

    // A real database whose last page went missing.
    std::fs::remove_file(&f.0).unwrap();
    {
        let mut db = Db::open(&f.0).unwrap();
        for i in 0..2_000u32 {
            db.put(&i.to_be_bytes(), &[7; 100]).unwrap();
        }
    }
    let bytes = std::fs::read(&f.0).unwrap();
    std::fs::write(&f.0, &bytes[..bytes.len() - PAGE_SIZE]).unwrap();
    assert!(matches!(Db::open(&f.0), Err(Error::Corrupt(m)) if m.contains("header says")));

    // A scribbled-over node page.
    let mut damaged = bytes.clone();
    damaged[PAGE_SIZE] = 9; // the kind byte of page 1
    std::fs::write(&f.0, &damaged).unwrap();
    let mut db = Db::open(&f.0).unwrap();
    assert!(matches!(db.check(), Err(Error::Corrupt(m)) if m.contains("unknown node kind")));
}

#[test]
fn a_lookup_reads_one_page_per_level() {
    let f = TempFile::new("reads");
    let height = {
        let mut db = Db::open(&f.0).unwrap();
        for i in 0..50_000u32 {
            db.put(format!("{i:08}").as_bytes(), b"some value here")
                .unwrap();
        }
        db.stats().unwrap().height as u64
    };
    assert_eq!(height, 3);
    // With an empty cache, finding one key among 50,000 reads exactly one
    // page per level of the tree.
    let mut db = Db::open(&f.0).unwrap();
    assert_eq!(
        db.get(b"00031415").unwrap(),
        Some(b"some value here".to_vec())
    );
    assert_eq!(db.disk_reads(), height);
    // A second lookup nearby finds the upper levels in the cache.
    db.get(b"00031416").unwrap();
    assert_eq!(db.disk_reads(), height);
}

#[test]
fn databases_bigger_than_the_page_cache() {
    // 6,000 values of 1 KiB is about 7 MiB: more than the 1,024-page cache,
    // so pages get written out and read back in the middle of inserting.
    let f = TempFile::new("big");
    let mut rng = Rng(5);
    let mut model = BTreeMap::new();
    {
        let mut db = Db::open(&f.0).unwrap();
        for _ in 0..6_000 {
            let key = rng.next().to_be_bytes().to_vec();
            let value = vec![(rng.next() % 256) as u8; MAX_VALUE];
            db.put(&key, &value).unwrap();
            model.insert(key, value);
        }
        assert!(db.stats().unwrap().file_pages > 1_024);
        db.check().unwrap();
    }
    let mut db = Db::open(&f.0).unwrap();
    for (k, v) in model.iter().step_by(97) {
        assert_eq!(db.get(k).unwrap().as_ref(), Some(v));
    }
    db.check().unwrap();
}
