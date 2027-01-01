# tinyfs

[![CI](https://github.com/Sumitrcs/tinyfs/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/tinyfs/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A small Unix-style file system in C that lives inside a single file.** It has the same parts as a real Unix file system (ext2, or the one in xv6), in about 900 lines you can read in an afternoon:

- a superblock;
- bitmaps for free inodes and free blocks;
- inodes with direct, indirect and double-indirect block pointers;
- directories, hard links, holes and truncation;
- an `fsck` that checks it all.

No dependencies beyond the C standard library.

```text
$ tinyfs disk.img mkfs 4096
disk.img: 4096 blocks of 1024 bytes, 1024 inodes, data starts at block 68

$ tinyfs disk.img mkdir /notes
$ tinyfs disk.img write /notes/todo.txt "learn how inodes work"
$ tinyfs disk.img put nums.txt /nums.txt          # copy a 108 KB file in
$ tinyfs disk.img ln /notes/todo.txt /todo        # a second name for the same file

$ tinyfs disk.img tree
/
  notes/
    todo.txt  (21 bytes, inode 3)
  nums.txt  (108894 bytes, inode 4)
  todo  (21 bytes, inode 3)

$ tinyfs disk.img ls /
d     1   3        160  .
d     1   3        160  ..
d     2   2         96  notes/
-     4   1     108894  nums.txt
-     3   2         21  todo

$ tinyfs disk.img stat /nums.txt
inode 4  file  links 1  size 108894  blocks 108  modified 2027-01-01 03:29:00 UTC

$ tinyfs disk.img df
blocks     111 used    3917 free    4028 data blocks in all (4028 KB)
inodes       4 used    1020 free    1024 in all

$ tinyfs disk.img fsck
disk.img: clean

$ tinyfs disk.img rmdir /notes
tinyfs: /notes: Directory not empty
```

In `ls` the columns are: type, inode number, link count, size. `todo` and `notes/todo.txt` are both inode 3, with 2 links. That is what a hard link is: two names, one file.

## Build and use

```bash
make            # builds build/tinyfs
make test       # unit tests + command-line tests
make sanitize   # the same under AddressSanitizer and UBSan
```

Commands: `mkfs`, `df`, `ls`, `tree`, `mkdir`, `put`, `write`, `cat`, `ln`, `rm`, `rmdir`, `truncate`, `stat`, `blocks`, `fsck`. Run `tinyfs` with no arguments for the list.

The library (`src/tinyfs.h`) has the same operations for your own programs: `fs_create`, `fs_write`, `fs_read`, `fs_readdir` and the rest. Each returns a negative `errno` on failure, so `strerror(-err)` gives a readable message.

## How it works

A disk is just a long row of numbered blocks. tinyfs uses an ordinary file as the disk, with 1024-byte blocks, and lays it out like this:

```text
 block 0      1..          ..           ..              data_start ...
+--------+-------------+-------------+---------------+-----------------------+
| super  | inode       | block       | inode table   | data blocks           |
| block  | bitmap      | bitmap      | 16 per block  | file contents,        |
|        | 1 bit/inode | 1 bit/block | 64 bytes each | directories, pointers |
+--------+-------------+-------------+---------------+-----------------------+
```

```text
src/tinyfs.h   the public API, with the on-disk layout explained
src/fs.c       the file system: blocks, bitmaps, inodes, block map, directories, fsck
src/main.c     the command-line tool
tests/         unit tests (C) and command-line tests (shell)
```

### 1. The superblock

Block 0 says where everything else is: the number of blocks and inodes, where each region starts, and how many blocks and inodes are free. It starts with the magic bytes `TINYFS01`, so `tinyfs` can refuse a file that isn't an image.

All numbers are stored **little-endian** at fixed byte offsets, not by writing C structs straight to disk. That way an image made on one computer reads correctly on any other, whatever its byte order or struct padding.

### 2. Bitmaps: what's free?

One bit per block: 1 means used, 0 means free. To allocate a block, find a 0 bit and set it; to free one, clear it. Inodes have a bitmap of their own.

4096 blocks need only 4096 bits, which is half a block. Skipping whole `0xff` bytes makes the search fast.

New blocks are **zero-filled** before they're handed out. Otherwise a new file could show bytes from a deleted one, which is a real security bug in careless file systems.

### 3. Inodes: what is a file?

A file is not its name. A file is an **inode**: a 64-byte record holding:

```text
type (file/dir) | link count | size | modified time | direct[10] | indirect | double-indirect
```

The inode does not contain the name. Names live in directories, which is why one file can have several names (hard links), and why it is only deleted when its **link count** reaches zero.

### 4. The block map: from byte offset to disk block

To read byte 100,000 of a file, tinyfs works out which block holds it (100,000 / 1024 = file block 97), then looks that block up through the inode:

```text
file blocks 0 .. 9          direct[0..9] in the inode                      10 KB
file blocks 10 .. 265       indirect -> a block of 256 block numbers       +256 KB
file blocks 266 .. 65,801   double-indirect -> 256 indirect blocks -> data +64 MB
```

Small files need no extra reads, and big files can still grow large. `tinyfs blocks` shows the result:

```text
$ tinyfs disk.img blocks /nums.txt
108 blocks: 71 72 73 ... 80 81 82 ... 178
```

Blocks 71–80 are the ten direct blocks. Block 81 is the **indirect block**, allocated when the file reached its 11th block. Blocks 82–178 are the 97 data blocks it points to. With the 10 direct ones that makes 107 data blocks, enough for 108,894 bytes.

**Holes.** A block that was never written has the number 0 in its slot. Reading it gives zeros, and it takes no space on disk. Write one byte at offset 1 MB and the file's size is 1 MB, but it uses a single block (plus pointer blocks).

**Partial writes.** To change 10 bytes in the middle of a block, tinyfs reads the whole block, changes the 10 bytes and writes the block back. Disks can only read and write whole blocks.

### 5. Directories are just files

A directory is a file whose contents are 32-byte entries:

```text
| inode number (4 bytes) | name (up to 27 bytes, zero-padded) |
```

Every directory starts with `.` (itself) and `..` (its parent). Path lookup walks one name at a time from the root: `/notes/todo.txt` means "find `notes` in inode 1, then `todo.txt` in that".

Deleting a name writes inode 0 over its entry. The next new name reuses the slot, so directories don't grow forever.

**Link counts for directories** count every entry that points to the directory: its name in the parent, its own `.`, and the `..` in each subdirectory. A new directory starts at 2, and the root in the example above has 3 because of `notes/..`.

### 6. Running out of space

When the disk fills up in the middle of a write, tinyfs keeps what it managed to write, updates the file size to match, and returns the byte count, just as `write(2)` does. If `mkdir` runs out of space halfway through, it gives back the inode and blocks it had already taken. Either way `fsck` still finds the file system clean.

### 7. fsck: checking everything

`fsck` rebuilds the truth from scratch and compares it with what the disk claims:

1. It walks the directory tree from the root, counting how many entries point at each inode.
2. It reads every inode. An inode in use must be:
   - marked in the inode bitmap;
   - reachable from the root (not an orphan);
   - at the link count it claims.

   Each of its blocks must be inside the data area and owned by no other inode.
3. It rebuilds the block bitmap from the inodes and compares it bit by bit with the one on disk.
4. It checks the free counts in the superblock.

Here is an image damaged on purpose: 8 extra bitmap bits set, and a link count changed to 5.

```text
$ tinyfs small.img fsck
inode 2: link count is 5 but 1 entries point to it
block 56 is marked used but nothing uses it (leaked)
...
block 63 is marked used but nothing uses it (leaked)
superblock says 57 free blocks, the bitmap says 49
small.img: 10 problems
```

## How it's tested

`make test` runs 3,606 unit checks and 27 command-line tests. CI builds with gcc and clang and runs everything again under AddressSanitizer and UBSan.

- **Model test:** 3,000 random writes, truncates, reads and deletes on six files that reach into double-indirect blocks. Every result is compared with a copy of each file kept in memory. Every 500 steps the image is closed, checked with `fsck` and reopened. At the end every block must be free again.
- **Block accounting:** a file is walked across the direct → indirect → double-indirect boundaries, then shrunk again in stages. The block count is checked at every step.
- **Directories:**
  - nested paths, `.`, `..` and repeated slashes;
  - every error code (`EEXIST`, `ENOENT`, `ENOTDIR`, `EISDIR`, `ENOTEMPTY`, `ENAMETOOLONG`, `EPERM`, `EFBIG`);
  - hard links and link counts;
  - slot reuse;
  - a 500-entry directory.
- **Full disk:** out of blocks and out of inodes, partial writes, and the image still clean afterwards.
- **fsck finds damage:** seven kinds of corruption are injected by editing image bytes directly, and each must be reported with the right message:
  - a leaked block;
  - a used block marked free;
  - a wrong link count;
  - an orphan inode;
  - a block shared by two files;
  - a wrong free count;
  - a pointer past the end of the disk.
- **Mutation-checked:** 19 deliberate bugs were put in the code one at a time, and the tests caught every one. Among them:
  - holes or new blocks not zeroed;
  - missing read-modify-write;
  - pointer blocks not freed;
  - off-by-one errors in truncation;
  - wrong link counts;
  - fsck checks switched off.

## What you'll learn

- How a disk is organized: superblock, bitmaps, inode table, data blocks
- What an inode is, why names live in directories, and what a hard link really is
- Direct, indirect and double-indirect blocks, and why small files stay fast
- Sparse files (holes), read-modify-write, and zero-filling for safety
- Writing binary formats that work on any machine (fixed offsets, little-endian)
- Error handling in C with `errno` values, and cleaning up when an operation fails halfway
- Consistency checking: how `fsck` can find damage by rebuilding state and comparing
- Testing storage code against an in-memory model, and by injecting corruption

## Try it yourself

1. **Rename.** Add `fs_rename(old, new)`. Moving a directory to a new parent must fix its `..` entry and both parents' link counts, and must refuse to move a directory inside itself.
2. **Symbolic links.** Add a third inode type that stores a path, and make lookup follow it, with a limit so that a loop of links can't go on forever.
3. **fsck --repair.** Fix what `fsck` finds: rebuild the bitmaps, correct link counts, and put orphans in a `/lost+found` directory.
4. **A block cache.** Keep the last 64 blocks in memory with LRU eviction, count hits and misses, and measure how many disk reads `put` saves.
5. **Journaling.** Write each change to a log area first and commit it, then apply it. On open, replay committed entries, so that a crash halfway through never leaves the disk inconsistent. This is how ext3 and ext4 do it.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)).
