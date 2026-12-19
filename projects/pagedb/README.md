# pagedb

[![CI](https://github.com/Sumitrcs/pagedb/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/pagedb/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A small on-disk key-value database in Rust, built on a B+tree of 4 KiB pages.** That's the same structure that stores tables and indexes inside SQLite, PostgreSQL, MySQL and most other databases.
It supports get, put, delete and sorted range scans, survives restarts, and comes with a REPL. The storage engine is under 1,000 commented lines, with no dependencies.

```text
$ pagedb shop.db
> set item:1001 "Basmati rice 5kg"
ok
> set item:1002 "Toor dal 1kg"
ok
> set item:1003 "Mustard oil 1L"
ok
> set customer:asha "Asha Verma, Pune"
ok
> get item:1002
Toor dal 1kg
> set item:1002 "Toor dal 2kg"
updated (was Toor dal 1kg)
> scan item: item;
item:1001 = Basmati rice 5kg
item:1002 = Toor dal 2kg
item:1003 = Mustard oil 1L
(3 keys)
> del item:1003
deleted
> check
ok: 3 keys, all B+tree rules hold
```

`scan item: item;` lists every key starting with `item:`, because `;` is the byte right after `:`.

And here's what the tree looks like inside, after 12 keys with 900-byte values have filled a few pages (`pagedb split.db dump`):

```text
internal p3: fruit:04 | fruit:07 | fruit:10
    leaf p1: fruit:01 fruit:02 fruit:03 → p2
    leaf p2: fruit:04 fruit:05 fruit:06 → p4
    leaf p4: fruit:07 fruit:08 fruit:09 → p5
    leaf p5: fruit:10 fruit:11 fruit:12
```

## Run it

```bash
cargo run --release -- shop.db                      # interactive prompt
cargo run --release -- shop.db set city:Pune "Maharashtra"
cargo run --release -- shop.db scan city: "city;"   # one command at a time (quote the ; for the shell)
cargo run --release -- bench.db bench 200000        # benchmark
cargo test --release                                # 14 tests
```

Commands: `set KEY VALUE`, `get KEY`, `del KEY`, `scan [FROM [TO]]`, `count`, `stats`, `check`, `dump`, `bench [N]`. Keys can be up to 256 bytes and values up to 1,024.

As a library:

```rust
let mut db = pagedb::Db::open("shop.db")?;
db.put(b"item:1001", b"Basmati rice 5kg")?;
let rice = db.get(b"item:1001")?;                     // Some(b"Basmati rice 5kg")
let items = db.scan(Some(b"item:"), Some(b"item;"), 100)?;
db.flush()?;                                          // write everything to disk
```

## How it works

### 1. A file is an array of pages

The database file is cut into 4 KiB **pages**, numbered from 0. Disks and operating systems move data in blocks of about that size, so reading 10 bytes costs about as much as reading 4,096. A database therefore works in whole pages.

```text
shop.db:  [ page 0: header ][ page 1 ][ page 2 ][ page 3 ] ...
            magic, root page,  ← each holds one node of the tree
            page count, keys
```

Page 0 is the header. It says which page is the root of the tree, how many pages there are and how many keys. Every other page holds one tree node, encoded as bytes: a kind byte, a count, then length-prefixed keys and values (see `node.rs`). Reading a page checks every length against the page size, so a damaged file gives a clear error rather than a crash.

### 2. Why a B+tree?

A binary search tree with a million keys is about 20 levels deep, and each level could be a separate disk read. A B+tree node fills a whole page, so it can hold dozens or hundreds of keys and branch that many ways. A million keys then fit in 3 levels:

```text
                       [internal: a… | m… | t…]                ← 1 page read
          ┌──────────────┬──────────┴──────┬──────────────┐
   [leaf: a b c]→[leaf: m n o p]→[leaf: t u v]→ ...             ← 1 more
```

- **Internal nodes** hold only separator keys and child page numbers. To find a key, binary-search the separators and follow the right child.
- **Leaves** hold the real keys and values, sorted, and each points to the next leaf. A range scan finds its first key once, then just walks along the leaves.

The tests check this: a lookup among 50,000 keys, with nothing cached, reads exactly 3 pages, one per level.

### 3. Inserting: split when full

A new key goes into its leaf in sorted position. If the leaf no longer fits in 4 KiB, it **splits**:

```text
before:  [leaf: a b c d e f]  (too big)
after:   [leaf: a b c] → [leaf: d e f]      and "d" is added to the parent
```

The upper half moves to a new page, the leaves are re-linked, and the first key of the new page goes up to the parent as a separator. If that makes the parent too big, it splits too, and so on upwards. When the **root** splits, a new root is made above it, and that's the only way the tree gets taller. So every leaf is always at exactly the same depth, and the tree stays balanced without any rotations.

Splits happen by size (not by count), so both halves fit even with mixed small and large values. That's why leaves stay at least about half full (70% in the benchmark below).

### 4. Deleting: the lazy way

Deleting removes the key from its leaf, and that's all. Pages aren't merged as they empty, so an all-deleted stretch leaves empty leaves in the chain, which scans skip over. Some real databases work similarly and leave space reclaiming to a later "vacuum" or compaction step. Merging and borrowing between siblings is a classic exercise (below).

### 5. The pager: a cache and a flush

`pager.rs` keeps recently used pages in memory, decoded, so walking the top of the tree costs nothing after the first time. Changes are made in memory and marked **dirty**. `flush()` writes the dirty pages in file order, then the header, then calls `fsync` so the data is really on the disk, not just in the operating system's buffers. Dropping a `Db` flushes too. When the cache passes 1,024 pages (4 MiB), it writes out what's dirty and starts empty, which is crude but always correct.

### 6. Checking the rules

`check()` verifies everything a B+tree promises: keys sorted in every node, every key inside the range its parent's separators allow, every node fits its page, all leaves at the same depth, the leaf chain visiting leaves in exactly tree order, and the header's key count matching the tree. The tests run it after thousands of random operations.

## How it's tested

- **Differential testing:** 60,000 random puts, deletes and gets are run against both pagedb and Rust's in-memory `BTreeMap`, and every answer must match. A full scan at the end must equal the map, and the structure is checked along the way.
- **Restarts:** five rounds of inserts and deletes, reopening the file between rounds (some rounds flushing explicitly, some relying on the flush when the database is dropped).
- **Bigger than the cache:** 7 MiB of 1 KiB values, so pages are written out and read back mid-insert.
- **Edge cases:** sequential and reverse-order inserts, the largest allowed keys and values, empty keys, range scans across empty leaves, and size limits.
- **Damaged files:** wrong magic number, odd file size, a missing last page, and a scribbled-over node byte are all reported as errors.
- **Mutation testing:** small bugs were planted on purpose: a `<` instead of `<=` when choosing a child, a missing leaf link, a child inserted in the wrong slot, and a miscounted key total. The tests caught every one.

## Performance

```text
$ pagedb bench.db bench 200000
inserted 200000 random keys in 2.10 s (95125 per second, including the final fsync)
read them back in 1.46 s (137173 per second); found 200000
tree height 3, 2587 pages (10.1 MiB), leaves 70% full
```

That's random keys, single-threaded, on the machine the tests ran on. Reads are slower than they could be because the simple cache throws everything away when it fills. A proper LRU cache is exercise 3.

## Limits

This is a learning database. A crash in the middle of `flush()` can leave the file half old and half new, because there is no journal or write-ahead log (exercise 1). There's one writer at a time and no transactions, deleted space isn't reused, and keys and values are limited to 256 and 1,024 bytes (real databases move bigger values to overflow pages).

## What you'll learn

- How databases store data on disk: pages, a header, and encoding nodes as bytes
- B+trees: why they're shallow, how searches go root to leaf, how splits keep them balanced, and how leaf links make range scans fast
- Caching and durability: dirty pages, write ordering, and `fsync`
- Defensive parsing of binary formats, and treating your own files as untrusted
- Testing data structures: invariant checkers, differential tests against a known-good model, and mutation testing
- Rust: enums with data, slices and `partition_point`, `std::fs` and `Seek`, custom error types, integration tests

## Try it yourself

1. **Crash safety.** Add a rollback journal. Before overwriting a page, copy its old contents to `shop.db-journal`; delete the journal after `fsync`. On open, if a journal exists, copy those pages back.
2. **Merging on delete.** When a leaf drops below a quarter full, borrow keys from a sibling or merge with it, and remove the separator from the parent.
3. **An LRU cache.** Replace the all-or-nothing cache with least-recently-used eviction, and compare `bench` before and after.
4. **A free list.** Keep a list of pages emptied by merges in the header, and reuse them before growing the file.
5. **Overflow pages.** Allow values bigger than 1 KiB by storing the rest in a chain of overflow pages, as SQLite does.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
