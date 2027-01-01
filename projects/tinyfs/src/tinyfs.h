/* tinyfs: a small Unix-style file system that lives inside one image file.
 *
 * On-disk layout, in 1024-byte blocks:
 *
 *   | super | inode bitmap | block bitmap | inode table | data blocks ... |
 *     block 0
 *
 * Every file and directory is an inode: a 64-byte record with its type,
 * link count, size, and the numbers of the blocks holding its bytes.
 * A directory is a file whose contents are 32-byte entries (name -> inode).
 *
 * Errors are returned as negative errno values (-ENOENT, -ENOSPC, ...), so
 * strerror(-err) gives a readable message.
 */
#ifndef TINYFS_H
#define TINYFS_H

#include <stdint.h>
#include <stdio.h>

#define FS_BLOCK_SIZE 1024
#define FS_INODE_SIZE 64
#define FS_NDIRECT 10                              /* block numbers stored in the inode itself */
#define FS_PTRS (FS_BLOCK_SIZE / 4)                /* block numbers in one indirect block: 256 */
#define FS_NAME_MAX 27                             /* longest file name, in bytes */
#define FS_DIRENT_SIZE 32
#define FS_ROOT 1                                  /* inode 0 means "no inode" */
#define FS_MAX_FILE_BLOCKS (FS_NDIRECT + FS_PTRS + FS_PTRS * FS_PTRS)

enum { FS_FREE = 0, FS_FILE = 1, FS_DIR = 2 };

typedef struct fs fs_t;

typedef struct {
    uint32_t ino;
    uint16_t type;   /* FS_FILE or FS_DIR */
    uint16_t links;  /* directory entries that point here */
    uint32_t size;   /* in bytes */
    uint32_t mtime;  /* seconds since 1970 */
    uint32_t blocks; /* data blocks in use, counting indirect blocks */
} fs_stat_t;

typedef struct {
    uint32_t total_blocks, free_blocks;
    uint32_t total_inodes, free_inodes;
    uint32_t data_start; /* first block that holds file data */
} fs_info_t;

/* Creates an empty file system in `path` with `blocks` blocks (at least 16)
 * and room for `inodes` files and directories (0 picks one per 4 blocks). */
int fs_format(const char *path, uint32_t blocks, uint32_t inodes);

/* Opens an image. On failure returns NULL and puts a negative errno in *err. */
fs_t *fs_open(const char *path, int *err);
int fs_close(fs_t *fs);
void fs_info(fs_t *fs, fs_info_t *info);

/* Paths are absolute: "/docs/notes.txt". */
int fs_lookup(fs_t *fs, const char *path);                 /* inode number, or -err */
int fs_mkdir(fs_t *fs, const char *path);
int fs_create(fs_t *fs, const char *path);                 /* new empty file: inode number */
int fs_unlink(fs_t *fs, const char *path);                 /* remove a file's name */
int fs_rmdir(fs_t *fs, const char *path);                  /* remove an empty directory */
int fs_link(fs_t *fs, const char *existing, const char *newpath); /* hard link */

/* Byte I/O on an inode. Reading a hole (never-written block) gives zeros.
 * Both return the number of bytes done, or -err. */
long fs_read(fs_t *fs, uint32_t ino, uint32_t offset, void *buf, uint32_t n);
long fs_write(fs_t *fs, uint32_t ino, uint32_t offset, const void *buf, uint32_t n);
int fs_truncate(fs_t *fs, uint32_t ino, uint32_t size);

int fs_stat(fs_t *fs, uint32_t ino, fs_stat_t *st);

/* Calls fn for each entry of a directory, "." and ".." included. Stops
 * early and returns fn's value if fn returns non-zero. */
typedef int (*fs_dir_fn)(void *ctx, const char *name, uint32_t ino);
int fs_readdir(fs_t *fs, uint32_t dir, fs_dir_fn fn, void *ctx);

/* Lists the physical blocks of an inode (data and indirect) into out[],
 * up to max. Returns how many there are. For teaching and for fsck. */
int fs_blocks(fs_t *fs, uint32_t ino, uint32_t *out, int max);

/* Checks the whole file system for consistency and prints each problem to
 * `report` (if not NULL). Returns the number of problems found. */
int fs_check(const char *path, FILE *report);

#endif
