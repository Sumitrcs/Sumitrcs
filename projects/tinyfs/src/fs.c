/* The file system: blocks, bitmaps, inodes, files and directories. */
#define _POSIX_C_SOURCE 200809L /* for strnlen */
#include "tinyfs.h"

#include <errno.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#define MAGIC "TINYFS01"

/* The superblock, kept in memory and written back whenever it changes. */
typedef struct {
    uint32_t total_blocks, inode_count;
    uint32_t ibitmap_start, ibitmap_blocks;
    uint32_t bbitmap_start, bbitmap_blocks;
    uint32_t itable_start, itable_blocks;
    uint32_t data_start;
    uint32_t free_blocks, free_inodes;
} super_t;

/* An inode as it is in memory. On disk the same fields are stored
 * little-endian at fixed offsets, so an image made on one machine can be
 * read on any other. */
typedef struct {
    uint16_t type, links;
    uint32_t size, mtime;
    uint32_t direct[FS_NDIRECT];
    uint32_t indirect;  /* a block of 256 more block numbers */
    uint32_t dindirect; /* a block of 256 indirect blocks: 65,536 more */
} inode_t;

struct fs {
    FILE *f;
    super_t sb;
};

/* ---- little-endian encoding ------------------------------------------ */

static uint32_t get32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint16_t get16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static void put32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)v; p[1] = (uint8_t)(v >> 8); p[2] = (uint8_t)(v >> 16); p[3] = (uint8_t)(v >> 24);
}
static void put16(uint8_t *p, uint16_t v) { p[0] = (uint8_t)v; p[1] = (uint8_t)(v >> 8); }

/* ---- blocks ----------------------------------------------------------- */

static int read_block(FILE *f, uint32_t b, void *buf) {
    if (fseek(f, (long)b * FS_BLOCK_SIZE, SEEK_SET) != 0) return -EIO;
    return fread(buf, FS_BLOCK_SIZE, 1, f) == 1 ? 0 : -EIO;
}

static int write_block(FILE *f, uint32_t b, const void *buf) {
    if (fseek(f, (long)b * FS_BLOCK_SIZE, SEEK_SET) != 0) return -EIO;
    return fwrite(buf, FS_BLOCK_SIZE, 1, f) == 1 ? 0 : -EIO;
}

static const uint32_t SUPER_FIELDS = 11;

static int write_super(fs_t *fs) {
    uint8_t buf[FS_BLOCK_SIZE] = {0};
    memcpy(buf, MAGIC, 8);
    put32(buf + 8, FS_BLOCK_SIZE);
    const uint32_t *v = &fs->sb.total_blocks;
    for (uint32_t i = 0; i < SUPER_FIELDS; i++) put32(buf + 12 + 4 * i, v[i]);
    return write_block(fs->f, 0, buf);
}

/* ---- bitmaps ---------------------------------------------------------
 * One bit per inode or block: 1 = in use. Allocating means finding a 0
 * bit and setting it; freeing clears it. */

static int bitmap_alloc(fs_t *fs, uint32_t start, uint32_t nblocks, uint32_t limit, uint32_t *out) {
    uint8_t buf[FS_BLOCK_SIZE];
    for (uint32_t b = 0; b < nblocks; b++) {
        int err = read_block(fs->f, start + b, buf);
        if (err) return err;
        for (uint32_t i = 0; i < FS_BLOCK_SIZE; i++) {
            if (buf[i] == 0xff) continue; /* all 8 taken: skip the byte */
            for (int bit = 0; bit < 8; bit++) {
                uint32_t n = (b * FS_BLOCK_SIZE + i) * 8 + (uint32_t)bit;
                if (n >= limit) return -ENOSPC;
                if (!(buf[i] & (1u << bit))) {
                    buf[i] = (uint8_t)(buf[i] | (1u << bit));
                    if ((err = write_block(fs->f, start + b, buf))) return err;
                    *out = n;
                    return 0;
                }
            }
        }
    }
    return -ENOSPC;
}

static int bitmap_set(FILE *f, uint32_t start, uint32_t n, int value) {
    uint8_t buf[FS_BLOCK_SIZE];
    uint32_t b = start + n / (FS_BLOCK_SIZE * 8), byte = (n / 8) % FS_BLOCK_SIZE;
    int err = read_block(f, b, buf);
    if (err) return err;
    if (value) buf[byte] = (uint8_t)(buf[byte] | (1u << (n % 8)));
    else buf[byte] = (uint8_t)(buf[byte] & ~(1u << (n % 8)));
    return write_block(f, b, buf);
}

static int bitmap_get(FILE *f, uint32_t start, uint32_t n) {
    uint8_t buf[FS_BLOCK_SIZE];
    if (read_block(f, start + n / (FS_BLOCK_SIZE * 8), buf)) return -EIO;
    return (buf[(n / 8) % FS_BLOCK_SIZE] >> (n % 8)) & 1;
}

/* A fresh data block, zero-filled (so old contents never leak into a file). */
static int alloc_block(fs_t *fs, uint32_t *out) {
    uint32_t b;
    int err = bitmap_alloc(fs, fs->sb.bbitmap_start, fs->sb.bbitmap_blocks, fs->sb.total_blocks, &b);
    if (err) return err;
    static const uint8_t zero[FS_BLOCK_SIZE];
    if ((err = write_block(fs->f, b, zero))) return err;
    fs->sb.free_blocks--;
    *out = b;
    return write_super(fs);
}

static int free_block(fs_t *fs, uint32_t b) {
    int err = bitmap_set(fs->f, fs->sb.bbitmap_start, b, 0);
    if (err) return err;
    fs->sb.free_blocks++;
    return write_super(fs);
}

/* ---- inodes ----------------------------------------------------------- */

static int read_inode(fs_t *fs, uint32_t ino, inode_t *in) {
    if (ino == 0 || ino >= fs->sb.inode_count) return -EINVAL;
    uint8_t buf[FS_BLOCK_SIZE];
    uint32_t per = FS_BLOCK_SIZE / FS_INODE_SIZE;
    int err = read_block(fs->f, fs->sb.itable_start + ino / per, buf);
    if (err) return err;
    const uint8_t *p = buf + (ino % per) * FS_INODE_SIZE;
    in->type = get16(p);
    in->links = get16(p + 2);
    in->size = get32(p + 4);
    in->mtime = get32(p + 8);
    for (int i = 0; i < FS_NDIRECT; i++) in->direct[i] = get32(p + 12 + 4 * i);
    in->indirect = get32(p + 52);
    in->dindirect = get32(p + 56);
    return 0;
}

static int write_inode(fs_t *fs, uint32_t ino, const inode_t *in) {
    uint8_t buf[FS_BLOCK_SIZE];
    uint32_t per = FS_BLOCK_SIZE / FS_INODE_SIZE;
    int err = read_block(fs->f, fs->sb.itable_start + ino / per, buf);
    if (err) return err;
    uint8_t *p = buf + (ino % per) * FS_INODE_SIZE;
    memset(p, 0, FS_INODE_SIZE);
    put16(p, in->type);
    put16(p + 2, in->links);
    put32(p + 4, in->size);
    put32(p + 8, in->mtime);
    for (int i = 0; i < FS_NDIRECT; i++) put32(p + 12 + 4 * i, in->direct[i]);
    put32(p + 52, in->indirect);
    put32(p + 56, in->dindirect);
    return write_block(fs->f, fs->sb.itable_start + ino / per, buf);
}

static int alloc_inode(fs_t *fs, uint16_t type, uint32_t *out) {
    uint32_t ino;
    int err = bitmap_alloc(fs, fs->sb.ibitmap_start, fs->sb.ibitmap_blocks, fs->sb.inode_count, &ino);
    if (err) return err;
    inode_t in = {.type = type, .links = 0, .mtime = (uint32_t)time(NULL)};
    if ((err = write_inode(fs, ino, &in))) return err;
    fs->sb.free_inodes--;
    *out = ino;
    return write_super(fs);
}

/* ---- block map: file block number -> disk block number ----------------
 *
 *   file blocks 0..9          the inode's direct[] list
 *   file blocks 10..265       through the indirect block
 *   file blocks 266..65,801   through the double-indirect block: it points
 *                             to indirect blocks, which point to data
 *
 * With alloc set, missing blocks (and indirect blocks) are created.
 * Returns 0 in *out for a hole when not allocating. */

static int slot(fs_t *fs, uint32_t *ptr, int alloc, int *dirty) {
    if (*ptr == 0 && alloc) {
        int err = alloc_block(fs, ptr);
        if (err) return err;
        *dirty = 1;
    }
    return 0;
}

/* Follows entry `i` of the pointer block `b` (creating it if asked). */
static int follow(fs_t *fs, uint32_t b, uint32_t i, int alloc, uint32_t *out) {
    uint8_t buf[FS_BLOCK_SIZE];
    int err = read_block(fs->f, b, buf);
    if (err) return err;
    uint32_t next = get32(buf + 4 * i);
    if (next == 0 && alloc) {
        if ((err = alloc_block(fs, &next))) return err;
        put32(buf + 4 * i, next);
        if ((err = write_block(fs->f, b, buf))) return err;
    }
    *out = next;
    return 0;
}

static int bmap(fs_t *fs, inode_t *in, uint32_t fb, int alloc, int *dirty, uint32_t *out) {
    int err;
    *out = 0;
    if (fb < FS_NDIRECT) {
        if ((err = slot(fs, &in->direct[fb], alloc, dirty))) return err;
        *out = in->direct[fb];
        return 0;
    }
    fb -= FS_NDIRECT;
    if (fb < FS_PTRS) {
        if ((err = slot(fs, &in->indirect, alloc, dirty))) return err;
        if (in->indirect == 0) return 0;
        return follow(fs, in->indirect, fb, alloc, out);
    }
    fb -= FS_PTRS;
    if (fb >= FS_PTRS * FS_PTRS) return -EFBIG;
    if ((err = slot(fs, &in->dindirect, alloc, dirty))) return err;
    if (in->dindirect == 0) return 0;
    uint32_t mid;
    if ((err = follow(fs, in->dindirect, fb / FS_PTRS, alloc, &mid))) return err;
    if (mid == 0) return 0;
    return follow(fs, mid, fb % FS_PTRS, alloc, out);
}

/* ---- file contents ---------------------------------------------------- */

long fs_read(fs_t *fs, uint32_t ino, uint32_t offset, void *buf, uint32_t n) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    if (in.type == FS_FREE) return -ENOENT;
    if (offset >= in.size) return 0;
    if (n > in.size - offset) n = in.size - offset;
    uint8_t block[FS_BLOCK_SIZE];
    uint32_t done = 0;
    while (done < n) {
        uint32_t pos = offset + done, within = pos % FS_BLOCK_SIZE;
        uint32_t chunk = FS_BLOCK_SIZE - within;
        if (chunk > n - done) chunk = n - done;
        uint32_t phys;
        int dirty = 0;
        if ((err = bmap(fs, &in, pos / FS_BLOCK_SIZE, 0, &dirty, &phys))) return err;
        if (phys == 0) memset(block, 0, sizeof block); /* a hole reads as zeros */
        else if ((err = read_block(fs->f, phys, block))) return err;
        memcpy((uint8_t *)buf + done, block + within, chunk);
        done += chunk;
    }
    return (long)done;
}

long fs_write(fs_t *fs, uint32_t ino, uint32_t offset, const void *buf, uint32_t n) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    if (in.type == FS_FREE) return -ENOENT;
    if ((uint64_t)offset + n > (uint64_t)FS_MAX_FILE_BLOCKS * FS_BLOCK_SIZE) return -EFBIG;
    uint8_t block[FS_BLOCK_SIZE];
    uint32_t done = 0;
    int dirty = 0;
    while (done < n) {
        uint32_t pos = offset + done, within = pos % FS_BLOCK_SIZE;
        uint32_t chunk = FS_BLOCK_SIZE - within;
        if (chunk > n - done) chunk = n - done;
        uint32_t phys;
        if ((err = bmap(fs, &in, pos / FS_BLOCK_SIZE, 1, &dirty, &phys))) break;
        /* Writing part of a block means reading the rest of it first. */
        if (chunk < FS_BLOCK_SIZE && (err = read_block(fs->f, phys, block))) break;
        memcpy(block + within, (const uint8_t *)buf + done, chunk);
        if ((err = write_block(fs->f, phys, block))) break;
        done += chunk;
    }
    /* Keep whatever was written even if the disk filled up part-way. */
    if (offset + done > in.size) in.size = offset + done;
    if (done > 0 || dirty) {
        in.mtime = (uint32_t)time(NULL);
        int werr = write_inode(fs, ino, &in);
        if (!err) err = werr;
    }
    if (err && done == 0) return err;
    return err == -ENOSPC || err == 0 ? (long)done : err;
}

/* Frees entry i of pointer block b (the data block it names) and clears it. */
static int unmap(fs_t *fs, uint32_t b, uint32_t i) {
    uint8_t buf[FS_BLOCK_SIZE];
    int err = read_block(fs->f, b, buf);
    if (err) return err;
    uint32_t target = get32(buf + 4 * i);
    if (target == 0) return 0;
    put32(buf + 4 * i, 0);
    if ((err = write_block(fs->f, b, buf))) return err;
    return free_block(fs, target);
}

int fs_truncate(fs_t *fs, uint32_t ino, uint32_t size) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    if ((uint64_t)size > (uint64_t)FS_MAX_FILE_BLOCKS * FS_BLOCK_SIZE) return -EFBIG;
    if (size > in.size) { /* growing: just a longer hole at the end */
        in.size = size;
        return write_inode(fs, ino, &in);
    }
    uint32_t keep = (size + FS_BLOCK_SIZE - 1) / FS_BLOCK_SIZE;
    uint32_t used = (in.size + FS_BLOCK_SIZE - 1) / FS_BLOCK_SIZE;
    /* 1. Free the data blocks past the new end. */
    for (uint32_t fb = keep; fb < used; fb++) {
        if (fb < FS_NDIRECT) {
            if (in.direct[fb] && (err = free_block(fs, in.direct[fb]))) return err;
            in.direct[fb] = 0;
        } else if (fb < FS_NDIRECT + FS_PTRS) {
            if (in.indirect && (err = unmap(fs, in.indirect, fb - FS_NDIRECT))) return err;
        } else if (in.dindirect) {
            uint32_t x = fb - FS_NDIRECT - FS_PTRS, mid;
            if ((err = follow(fs, in.dindirect, x / FS_PTRS, 0, &mid))) return err;
            if (mid && (err = unmap(fs, mid, x % FS_PTRS))) return err;
        }
    }
    /* 2. Free pointer blocks that no longer point at anything we keep. */
    if (keep <= FS_NDIRECT && in.indirect) {
        if ((err = free_block(fs, in.indirect))) return err;
        in.indirect = 0;
    }
    if (in.dindirect) {
        uint32_t base = FS_NDIRECT + FS_PTRS;
        for (uint32_t j = 0; j < FS_PTRS; j++) {
            if (keep <= base + j * FS_PTRS && (err = unmap(fs, in.dindirect, j))) return err;
        }
        if (keep <= base) {
            if ((err = free_block(fs, in.dindirect))) return err;
            in.dindirect = 0;
        }
    }
    /* 3. Zero the tail of the last kept block, so growing the file later
     *    shows zeros rather than the old bytes. */
    if (size % FS_BLOCK_SIZE && keep > 0) {
        uint32_t phys;
        int dirty = 0;
        if ((err = bmap(fs, &in, keep - 1, 0, &dirty, &phys))) return err;
        if (phys) {
            uint8_t block[FS_BLOCK_SIZE];
            if ((err = read_block(fs->f, phys, block))) return err;
            memset(block + size % FS_BLOCK_SIZE, 0, FS_BLOCK_SIZE - size % FS_BLOCK_SIZE);
            if ((err = write_block(fs->f, phys, block))) return err;
        }
    }
    in.size = size;
    in.mtime = (uint32_t)time(NULL);
    return write_inode(fs, ino, &in);
}

/* Drops one link; when none are left the inode and its blocks are freed. */
static int drop_link(fs_t *fs, uint32_t ino) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    if (in.links > 1) {
        in.links--;
        return write_inode(fs, ino, &in);
    }
    if ((err = fs_truncate(fs, ino, 0))) return err;
    if ((err = read_inode(fs, ino, &in))) return err;
    memset(&in, 0, sizeof in);
    if ((err = write_inode(fs, ino, &in))) return err;
    if ((err = bitmap_set(fs->f, fs->sb.ibitmap_start, ino, 0))) return err;
    fs->sb.free_inodes++;
    return write_super(fs);
}

/* ---- directories ------------------------------------------------------ */

static int valid_name(const char *name, size_t len) {
    if (len == 0) return -EINVAL;
    if (len > FS_NAME_MAX) return -ENAMETOOLONG;
    if ((len == 1 && name[0] == '.') || (len == 2 && name[0] == '.' && name[1] == '.')) return -EINVAL;
    return 0;
}

/* Finds `name` in a directory. Returns the inode, and the entry's byte
 * offset in *at if at is not NULL. */
static int dir_find(fs_t *fs, uint32_t dir, const char *name, size_t len, uint32_t *at) {
    inode_t in;
    int err = read_inode(fs, dir, &in);
    if (err) return err;
    if (in.type != FS_DIR) return -ENOTDIR;
    uint8_t e[FS_DIRENT_SIZE];
    for (uint32_t off = 0; off < in.size; off += FS_DIRENT_SIZE) {
        long r = fs_read(fs, dir, off, e, FS_DIRENT_SIZE);
        if (r != FS_DIRENT_SIZE) return r < 0 ? (int)r : -EIO;
        uint32_t ino = get32(e);
        if (ino && strnlen((char *)e + 4, FS_NAME_MAX + 1) == len && memcmp(e + 4, name, len) == 0) {
            if (at) *at = off;
            return (int)ino;
        }
    }
    return -ENOENT;
}

static int dir_add(fs_t *fs, uint32_t dir, const char *name, size_t len, uint32_t ino) {
    inode_t in;
    int err = read_inode(fs, dir, &in);
    if (err) return err;
    uint8_t e[FS_DIRENT_SIZE];
    uint32_t off;
    /* Reuse the first empty slot left by a deleted entry, or append. */
    for (off = 0; off < in.size; off += FS_DIRENT_SIZE) {
        if (fs_read(fs, dir, off, e, FS_DIRENT_SIZE) != FS_DIRENT_SIZE) return -EIO;
        if (get32(e) == 0) break;
    }
    memset(e, 0, sizeof e);
    put32(e, ino);
    memcpy(e + 4, name, len);
    long w = fs_write(fs, dir, off, e, FS_DIRENT_SIZE);
    return w == FS_DIRENT_SIZE ? 0 : (w < 0 ? (int)w : -ENOSPC);
}

static int dir_clear(fs_t *fs, uint32_t dir, uint32_t off) {
    static const uint8_t zero[FS_DIRENT_SIZE];
    long w = fs_write(fs, dir, off, zero, FS_DIRENT_SIZE);
    return w == FS_DIRENT_SIZE ? 0 : (w < 0 ? (int)w : -EIO);
}

int fs_readdir(fs_t *fs, uint32_t dir, fs_dir_fn fn, void *ctx) {
    inode_t in;
    int err = read_inode(fs, dir, &in);
    if (err) return err;
    if (in.type != FS_DIR) return -ENOTDIR;
    uint8_t e[FS_DIRENT_SIZE];
    for (uint32_t off = 0; off < in.size; off += FS_DIRENT_SIZE) {
        if (fs_read(fs, dir, off, e, FS_DIRENT_SIZE) != FS_DIRENT_SIZE) return -EIO;
        uint32_t ino = get32(e);
        if (!ino) continue;
        char name[FS_NAME_MAX + 1];
        memcpy(name, e + 4, FS_NAME_MAX);
        name[FS_NAME_MAX] = '\0';
        int r = fn(ctx, name, ino);
        if (r) return r;
    }
    return 0;
}

/* ---- paths ------------------------------------------------------------ */

/* Walks a path one name at a time from the root. With want_parent set it
 * stops before the last name: *ino is the parent directory and *last points
 * at the final name (length *last_len). */
static int walk(fs_t *fs, const char *path, int want_parent, uint32_t *ino, const char **last, size_t *last_len) {
    if (!path || path[0] != '/') return -EINVAL;
    uint32_t cur = FS_ROOT;
    const char *p = path;
    for (;;) {
        while (*p == '/') p++;
        const char *end = strchr(p, '/');
        size_t len = end ? (size_t)(end - p) : strlen(p);
        const char *after = p + len;
        while (*after == '/') after++;
        if (want_parent && *after == '\0') {
            if (len == 0) return -EINVAL; /* the path was "/": it has no parent */
            *ino = cur;
            *last = p;
            *last_len = len;
            return len > FS_NAME_MAX ? -ENAMETOOLONG : 0;
        }
        if (len == 0) break;
        if (len > FS_NAME_MAX) return -ENAMETOOLONG;
        int next = dir_find(fs, cur, p, len, NULL);
        if (next < 0) return next;
        cur = (uint32_t)next;
        p = after;
    }
    *ino = cur;
    return 0;
}

int fs_lookup(fs_t *fs, const char *path) {
    uint32_t ino;
    int err = walk(fs, path, 0, &ino, NULL, NULL);
    return err ? err : (int)ino;
}

/* Shared by fs_create and fs_mkdir. */
static int make(fs_t *fs, const char *path, uint16_t type) {
    uint32_t parent, ino;
    const char *name;
    size_t len;
    int err = walk(fs, path, 1, &parent, &name, &len);
    if (err) return err;
    if ((err = valid_name(name, len))) return err;
    err = dir_find(fs, parent, name, len, NULL);
    if (err >= 0) return -EEXIST;
    if (err != -ENOENT) return err;
    if ((err = alloc_inode(fs, type, &ino))) return err;
    inode_t in;
    if ((err = read_inode(fs, ino, &in))) return err;
    in.links = 1; /* the entry in the parent */
    if ((err = write_inode(fs, ino, &in))) return err;
    if (type == FS_DIR) {
        /* "." is a link to itself and ".." a link to the parent. */
        if ((err = dir_add(fs, ino, ".", 1, ino)) || (err = dir_add(fs, ino, "..", 2, parent))) goto undo;
        if ((err = read_inode(fs, ino, &in))) goto undo;
        in.links = 2;
        if ((err = write_inode(fs, ino, &in))) goto undo;
    }
    if ((err = dir_add(fs, parent, name, len, ino))) goto undo;
    if (type == FS_DIR) {
        inode_t p;
        if ((err = read_inode(fs, parent, &p))) return err;
        p.links++; /* the new directory's ".." */
        if ((err = write_inode(fs, parent, &p))) return err;
    }
    return (int)ino;
undo: /* out of space part-way: give back the inode and its blocks */
    if ((read_inode(fs, ino, &in)) == 0) {
        in.links = 1;
        write_inode(fs, ino, &in);
        drop_link(fs, ino);
    }
    return err;
}

int fs_create(fs_t *fs, const char *path) { return make(fs, path, FS_FILE); }
int fs_mkdir(fs_t *fs, const char *path) { return make(fs, path, FS_DIR); }

int fs_link(fs_t *fs, const char *existing, const char *newpath) {
    int target = fs_lookup(fs, existing);
    if (target < 0) return target;
    inode_t in;
    int err = read_inode(fs, (uint32_t)target, &in);
    if (err) return err;
    if (in.type == FS_DIR) return -EPERM; /* hard links to directories could make loops */
    uint32_t parent;
    const char *name;
    size_t len;
    if ((err = walk(fs, newpath, 1, &parent, &name, &len))) return err;
    if ((err = valid_name(name, len))) return err;
    err = dir_find(fs, parent, name, len, NULL);
    if (err >= 0) return -EEXIST;
    if (err != -ENOENT) return err;
    if ((err = dir_add(fs, parent, name, len, (uint32_t)target))) return err;
    if ((err = read_inode(fs, (uint32_t)target, &in))) return err;
    in.links++;
    return write_inode(fs, (uint32_t)target, &in);
}

static int count_entries(void *ctx, const char *name, uint32_t ino) {
    (void)name; (void)ino;
    (*(int *)ctx)++;
    return 0;
}

/* Shared by unlink and rmdir. */
static int remove_entry(fs_t *fs, const char *path, uint16_t want) {
    uint32_t parent, off;
    const char *name;
    size_t len;
    int err = walk(fs, path, 1, &parent, &name, &len);
    if (err) return err;
    if ((len == 1 && name[0] == '.') || (len == 2 && !memcmp(name, "..", 2))) return -EINVAL;
    int ino = dir_find(fs, parent, name, len, &off);
    if (ino < 0) return ino;
    inode_t in;
    if ((err = read_inode(fs, (uint32_t)ino, &in))) return err;
    if (want == FS_FILE && in.type == FS_DIR) return -EISDIR;
    if (want == FS_DIR && in.type != FS_DIR) return -ENOTDIR;
    if (want == FS_DIR) {
        int n = 0;
        if ((err = fs_readdir(fs, (uint32_t)ino, count_entries, &n))) return err;
        if (n > 2) return -ENOTEMPTY; /* more than "." and ".." */
    }
    if ((err = dir_clear(fs, parent, off))) return err;
    if (want == FS_DIR) {
        inode_t p;
        if ((err = read_inode(fs, parent, &p))) return err;
        p.links--; /* its ".." is gone */
        if ((err = write_inode(fs, parent, &p))) return err;
        in.links = 1; /* only the parent's entry was left; its own "." goes with it */
        if ((err = write_inode(fs, (uint32_t)ino, &in))) return err;
    }
    return drop_link(fs, (uint32_t)ino);
}

int fs_unlink(fs_t *fs, const char *path) { return remove_entry(fs, path, FS_FILE); }
int fs_rmdir(fs_t *fs, const char *path) { return remove_entry(fs, path, FS_DIR); }

/* ---- whole file system ------------------------------------------------ */

int fs_stat(fs_t *fs, uint32_t ino, fs_stat_t *st) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    if (in.type == FS_FREE) return -ENOENT;
    st->ino = ino;
    st->type = in.type;
    st->links = in.links;
    st->size = in.size;
    st->mtime = in.mtime;
    int n = fs_blocks(fs, ino, NULL, 0);
    st->blocks = n < 0 ? 0 : (uint32_t)n;
    return 0;
}

static void add_block(uint32_t b, uint32_t *out, int max, int *n) {
    if (out && *n < max) out[*n] = b;
    (*n)++;
}

int fs_blocks(fs_t *fs, uint32_t ino, uint32_t *out, int max) {
    inode_t in;
    int err = read_inode(fs, ino, &in);
    if (err) return err;
    int n = 0;
    uint8_t a[FS_BLOCK_SIZE], b[FS_BLOCK_SIZE];
    for (int i = 0; i < FS_NDIRECT; i++)
        if (in.direct[i]) add_block(in.direct[i], out, max, &n);
    if (in.indirect) {
        add_block(in.indirect, out, max, &n);
        if ((err = read_block(fs->f, in.indirect, a))) return err;
        for (int i = 0; i < FS_PTRS; i++)
            if (get32(a + 4 * i)) add_block(get32(a + 4 * i), out, max, &n);
    }
    if (in.dindirect) {
        add_block(in.dindirect, out, max, &n);
        if ((err = read_block(fs->f, in.dindirect, a))) return err;
        for (int i = 0; i < FS_PTRS; i++) {
            uint32_t mid = get32(a + 4 * i);
            if (!mid) continue;
            add_block(mid, out, max, &n);
            if ((err = read_block(fs->f, mid, b))) return err;
            for (int j = 0; j < FS_PTRS; j++)
                if (get32(b + 4 * j)) add_block(get32(b + 4 * j), out, max, &n);
        }
    }
    return n;
}

void fs_info(fs_t *fs, fs_info_t *info) {
    info->total_blocks = fs->sb.total_blocks;
    info->free_blocks = fs->sb.free_blocks;
    info->total_inodes = fs->sb.inode_count - 1; /* inode 0 is never used */
    info->free_inodes = fs->sb.free_inodes;
    info->data_start = fs->sb.data_start;
}

static uint32_t div_up(uint32_t a, uint32_t b) { return (a + b - 1) / b; }

int fs_format(const char *path, uint32_t blocks, uint32_t inodes) {
    if (blocks < 16 || blocks > (1u << 22)) return -EINVAL; /* 16 KB to 4 GB */
    if (inodes == 0) inodes = blocks / 4;
    if (inodes < 16) inodes = 16;
    inodes++; /* inode 0 is reserved */
    if (inodes > 65536) inodes = 65536;

    fs_t fs = {0};
    super_t *sb = &fs.sb;
    sb->total_blocks = blocks;
    sb->inode_count = inodes;
    sb->ibitmap_start = 1;
    sb->ibitmap_blocks = div_up(inodes, FS_BLOCK_SIZE * 8);
    sb->bbitmap_start = sb->ibitmap_start + sb->ibitmap_blocks;
    sb->bbitmap_blocks = div_up(blocks, FS_BLOCK_SIZE * 8);
    sb->itable_start = sb->bbitmap_start + sb->bbitmap_blocks;
    sb->itable_blocks = div_up(inodes, FS_BLOCK_SIZE / FS_INODE_SIZE);
    sb->data_start = sb->itable_start + sb->itable_blocks;
    if (sb->data_start + 4 > blocks) return -EINVAL;
    sb->free_blocks = blocks - sb->data_start;
    sb->free_inodes = inodes - 1;

    fs.f = fopen(path, "w+b");
    if (!fs.f) return -errno;
    static const uint8_t zero[FS_BLOCK_SIZE];
    int err = 0;
    for (uint32_t b = 0; b < blocks && !err; b++) err = write_block(fs.f, b, zero);
    /* Metadata blocks and inode 0 are marked used from the start. */
    for (uint32_t b = 0; b < sb->data_start && !err; b++) err = bitmap_set(fs.f, sb->bbitmap_start, b, 1);
    if (!err) err = bitmap_set(fs.f, sb->ibitmap_start, 0, 1);
    if (!err) err = write_super(&fs);
    /* The root directory: its ".." points to itself. */
    uint32_t root;
    if (!err) err = alloc_inode(&fs, FS_DIR, &root);
    if (!err && root != FS_ROOT) err = -EIO;
    if (!err) err = dir_add(&fs, FS_ROOT, ".", 1, FS_ROOT);
    if (!err) err = dir_add(&fs, FS_ROOT, "..", 2, FS_ROOT);
    if (!err) {
        inode_t in;
        err = read_inode(&fs, FS_ROOT, &in);
        in.links = 2;
        if (!err) err = write_inode(&fs, FS_ROOT, &in);
    }
    if (fclose(fs.f) != 0 && !err) err = -EIO;
    return err;
}

fs_t *fs_open(const char *path, int *err) {
    int dummy;
    if (!err) err = &dummy;
    FILE *f = fopen(path, "r+b");
    if (!f) {
        *err = -errno;
        return NULL;
    }
    uint8_t buf[FS_BLOCK_SIZE];
    if (read_block(f, 0, buf) || memcmp(buf, MAGIC, 8) != 0 || get32(buf + 8) != FS_BLOCK_SIZE) {
        fclose(f);
        *err = -EINVAL; /* not a tinyfs image */
        return NULL;
    }
    fs_t *fs = calloc(1, sizeof *fs);
    if (!fs) {
        fclose(f);
        *err = -ENOMEM;
        return NULL;
    }
    fs->f = f;
    uint32_t *v = &fs->sb.total_blocks;
    for (uint32_t i = 0; i < SUPER_FIELDS; i++) v[i] = get32(buf + 12 + 4 * i);
    super_t *sb = &fs->sb;
    /* Check the geometry before trusting it. */
    if (sb->total_blocks > (1u << 22) || sb->inode_count > 65536 || sb->inode_count < 2 || sb->ibitmap_start != 1 || sb->bbitmap_start != 1 + sb->ibitmap_blocks ||
        sb->itable_start != sb->bbitmap_start + sb->bbitmap_blocks ||
        sb->data_start != sb->itable_start + sb->itable_blocks || sb->data_start >= sb->total_blocks ||
        sb->ibitmap_blocks * FS_BLOCK_SIZE * 8 < sb->inode_count || sb->bbitmap_blocks * FS_BLOCK_SIZE * 8 < sb->total_blocks ||
        sb->itable_blocks * (FS_BLOCK_SIZE / FS_INODE_SIZE) < sb->inode_count) {
        fs_close(fs);
        *err = -EINVAL;
        return NULL;
    }
    *err = 0;
    return fs;
}

int fs_close(fs_t *fs) {
    if (!fs) return 0;
    int err = fclose(fs->f) == 0 ? 0 : -EIO;
    free(fs);
    return err;
}

/* ---- fsck ------------------------------------------------------------- */

typedef struct {
    fs_t *fs;
    FILE *out;
    int problems;
    uint16_t *refs;    /* directory entries pointing at each inode */
    uint8_t *seen;     /* inode reached from the root */
    uint32_t *owner;   /* which inode owns each block (0 = none) */
    uint32_t *queue;
    uint32_t qlen;
    uint32_t cur, parent; /* directory being scanned, and its expected parent */
} check_t;

static void problem(check_t *c, const char *fmt, ...) {
    c->problems++;
    if (!c->out) return;
    va_list ap;
    va_start(ap, fmt);
    vfprintf(c->out, fmt, ap);
    va_end(ap);
    fputc('\n', c->out);
}

static int check_entry(void *ctx, const char *name, uint32_t ino) {
    check_t *c = ctx;
    if (ino >= c->fs->sb.inode_count) {
        problem(c, "directory %u: entry \"%s\" points to inode %u, which doesn't exist", c->cur, name, ino);
        return 0;
    }
    c->refs[ino]++;
    if (!strcmp(name, ".")) {
        if (ino != c->cur) problem(c, "directory %u: \".\" points to %u instead of itself", c->cur, ino);
        return 0;
    }
    if (!strcmp(name, "..")) {
        if (ino != c->parent) problem(c, "directory %u: \"..\" points to %u instead of its parent %u", c->cur, ino, c->parent);
        return 0;
    }
    inode_t in;
    if (read_inode(c->fs, ino, &in) || in.type == FS_FREE) {
        problem(c, "directory %u: entry \"%s\" points to free inode %u", c->cur, name, ino);
        return 0;
    }
    if (in.type == FS_DIR) {
        if (c->seen[ino]) {
            problem(c, "directory %u is linked from more than one place (\"%s\")", ino, name);
            return 0;
        }
        c->queue[c->qlen++] = ino;
        c->queue[c->qlen++] = c->cur; /* remember its parent */
    }
    c->seen[ino] = 1;
    return 0;
}

int fs_check(const char *path, FILE *report) {
    int err;
    fs_t *fs = fs_open(path, &err);
    if (!fs) {
        if (report) fprintf(report, "cannot open %s: %s\n", path, err == -EINVAL ? "not a tinyfs image" : strerror(-err));
        return 1;
    }
    super_t *sb = &fs->sb;
    check_t c = {.fs = fs, .out = report};
    c.refs = calloc(sb->inode_count, sizeof *c.refs);
    c.seen = calloc(sb->inode_count, 1);
    c.owner = calloc(sb->total_blocks, sizeof *c.owner);
    c.queue = calloc(2 * (size_t)sb->inode_count + 2, sizeof *c.queue);
    if (!c.refs || !c.seen || !c.owner || !c.queue) {
        problem(&c, "out of memory");
        goto done;
    }

    /* 1. Walk the directory tree from the root (breadth first). */
    c.seen[FS_ROOT] = 1;
    c.queue[c.qlen++] = FS_ROOT;
    c.queue[c.qlen++] = FS_ROOT;
    for (uint32_t qi = 0; qi < c.qlen; qi += 2) {
        c.cur = c.queue[qi];
        c.parent = c.queue[qi + 1];
        inode_t in;
        if (read_inode(fs, c.cur, &in) || in.type != FS_DIR) {
            problem(&c, "inode %u should be a directory", c.cur);
            continue;
        }
        if (in.size % FS_DIRENT_SIZE) problem(&c, "directory %u: size %u isn't a whole number of entries", c.cur, in.size);
        fs_readdir(fs, c.cur, check_entry, &c);
    }

    /* 2. Every inode: bitmap, reachability, link count, blocks. */
    uint32_t used_inodes = 0;
    for (uint32_t ino = 1; ino < sb->inode_count; ino++) {
        inode_t in;
        if (read_inode(fs, ino, &in)) { problem(&c, "inode %u: unreadable", ino); continue; }
        int marked = bitmap_get(fs->f, sb->ibitmap_start, ino);
        if (in.type == FS_FREE) {
            if (marked == 1) problem(&c, "inode %u is free but marked used in the inode bitmap", ino);
            if (c.refs[ino]) problem(&c, "inode %u is free but %u directory entries point to it", ino, c.refs[ino]);
            continue;
        }
        used_inodes++;
        if (in.type != FS_FILE && in.type != FS_DIR) { problem(&c, "inode %u: unknown type %u", ino, in.type); continue; }
        if (marked != 1) problem(&c, "inode %u is in use but not marked in the inode bitmap", ino);
        if (!c.seen[ino]) problem(&c, "inode %u is in use but no directory leads to it (orphan)", ino);
        if (in.links != c.refs[ino]) problem(&c, "inode %u: link count is %u but %u entries point to it", ino, in.links, c.refs[ino]);

        int n = fs_blocks(fs, ino, NULL, 0);
        if (n < 0) {
            problem(&c, "inode %u: its block list can't be read (a pointer is past the end of the disk?)", ino);
            continue;
        }
        uint32_t *list = n > 0 ? malloc((size_t)n * sizeof *list) : NULL;
        if (n > 0 && !list) { problem(&c, "out of memory"); continue; }
        if (n > 0) fs_blocks(fs, ino, list, n);
        for (int i = 0; i < n; i++) {
            uint32_t b = list[i];
            if (b < sb->data_start || b >= sb->total_blocks) {
                problem(&c, "inode %u: block %u is outside the data area", ino, b);
                continue;
            }
            if (c.owner[b]) problem(&c, "block %u is used by both inode %u and inode %u", b, c.owner[b], ino);
            c.owner[b] = ino;
        }
        /* No data block should lie beyond the end of the file. */
        inode_t copy = in;
        uint32_t last = div_up(in.size, FS_BLOCK_SIZE);
        for (uint32_t fb = last; fb < last + 1 && fb < FS_MAX_FILE_BLOCKS; fb++) {
            uint32_t phys;
            int dirty = 0;
            if (bmap(fs, &copy, fb, 0, &dirty, &phys) == 0 && phys) problem(&c, "inode %u: has a block past its size (%u bytes)", ino, in.size);
        }
        free(list);
    }

    /* 3. The block bitmap must match exactly the blocks in use. */
    uint32_t used_blocks = 0;
    for (uint32_t b = 0; b < sb->total_blocks; b++) {
        int marked = bitmap_get(fs->f, sb->bbitmap_start, b);
        int in_use = b < sb->data_start || c.owner[b];
        if (marked == 1) used_blocks++;
        if (in_use && marked != 1) problem(&c, "block %u is in use but marked free (it could be handed out twice)", b);
        if (!in_use && marked == 1) problem(&c, "block %u is marked used but nothing uses it (leaked)", b);
    }
    if (sb->free_blocks != sb->total_blocks - used_blocks)
        problem(&c, "superblock says %u free blocks, the bitmap says %u", sb->free_blocks, sb->total_blocks - used_blocks);
    if (sb->free_inodes != sb->inode_count - 1 - used_inodes)
        problem(&c, "superblock says %u free inodes, there are %u", sb->free_inodes, sb->inode_count - 1 - used_inodes);

done:
    free(c.refs);
    free(c.seen);
    free(c.owner);
    free(c.queue);
    fs_close(fs);
    return c.problems;
}
