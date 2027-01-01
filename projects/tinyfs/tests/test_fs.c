/* Unit tests for tinyfs. Images are created in the current directory. */
#include "tinyfs.h"

#include <errno.h>
#include <stdlib.h>
#include <string.h>

static int checks, failures;

#define CHECK(cond)                                                             \
    do {                                                                        \
        checks++;                                                               \
        if (!(cond)) {                                                          \
            failures++;                                                         \
            fprintf(stderr, "%s:%d: CHECK failed: %s\n", __FILE__, __LINE__, #cond); \
        }                                                                       \
    } while (0)

#define EQ(a, b)                                                                \
    do {                                                                        \
        long long a_ = (long long)(a), b_ = (long long)(b);                     \
        checks++;                                                               \
        if (a_ != b_) {                                                         \
            failures++;                                                         \
            fprintf(stderr, "%s:%d: %s == %lld, expected %lld\n", __FILE__, __LINE__, #a, a_, b_); \
        }                                                                       \
    } while (0)

static const char *IMG = "test.img";

static fs_t *fresh(uint32_t blocks, uint32_t inodes) {
    EQ(fs_format(IMG, blocks, inodes), 0);
    int err = 1;
    fs_t *fs = fs_open(IMG, &err);
    CHECK(fs != NULL);
    EQ(err, 0);
    return fs;
}

static uint32_t free_blocks(fs_t *fs) {
    fs_info_t i;
    fs_info(fs, &i);
    return i.free_blocks;
}

static uint32_t free_inodes(fs_t *fs) {
    fs_info_t i;
    fs_info(fs, &i);
    return i.free_inodes;
}

/* Runs fsck on the (closed) image and expects it to be clean. */
static void expect_clean(void) {
    int problems = fs_check(IMG, stderr);
    EQ(problems, 0);
}

/* A deterministic random number generator (xorshift). */
static uint64_t rng = 88172645463325252ull;
static uint32_t rnd(uint32_t n) {
    rng ^= rng << 13;
    rng ^= rng >> 7;
    rng ^= rng << 17;
    return (uint32_t)(rng % n);
}

static void test_format_and_open(void) {
    EQ(fs_format(IMG, 8, 0), -EINVAL); /* too small */
    fs_t *fs = fresh(1024, 0);
    fs_info_t i;
    fs_info(fs, &i);
    EQ(i.total_blocks, 1024);
    EQ(i.total_inodes, 256);
    EQ(i.free_inodes, 255); /* the root directory uses one */
    EQ(i.free_blocks, 1024 - i.data_start - 1); /* and one block for its entries */
    EQ(fs_lookup(fs, "/"), FS_ROOT);
    fs_stat_t st;
    EQ(fs_stat(fs, FS_ROOT, &st), 0);
    EQ(st.type, FS_DIR);
    EQ(st.links, 2);
    EQ(st.size, 2 * FS_DIRENT_SIZE);
    fs_close(fs);
    expect_clean();

    /* Not an image at all. */
    FILE *f = fopen("junk.img", "wb");
    for (int k = 0; k < 4096; k++) fputc('x', f);
    fclose(f);
    int err = 0;
    CHECK(fs_open("junk.img", &err) == NULL);
    EQ(err, -EINVAL);
    CHECK(fs_open("does-not-exist.img", &err) == NULL);
    EQ(err, -ENOENT);
    EQ(fs_check("junk.img", NULL), 1);
    remove("junk.img");
}

static void test_read_write(void) {
    fs_t *fs = fresh(1024, 0);
    int ino = fs_create(fs, "/a.txt");
    CHECK(ino > 1);
    EQ(fs_write(fs, (uint32_t)ino, 0, "hello", 5), 5);
    char buf[64] = {0};
    EQ(fs_read(fs, (uint32_t)ino, 0, buf, sizeof buf), 5);
    CHECK(memcmp(buf, "hello", 5) == 0);
    /* Overwrite the middle and append. */
    EQ(fs_write(fs, (uint32_t)ino, 1, "ipp", 3), 3);
    EQ(fs_write(fs, (uint32_t)ino, 5, " world", 6), 6);
    memset(buf, 0, sizeof buf);
    EQ(fs_read(fs, (uint32_t)ino, 0, buf, sizeof buf), 11);
    CHECK(strcmp(buf, "hippo world") == 0);
    /* Reads stop at the end of the file. */
    EQ(fs_read(fs, (uint32_t)ino, 11, buf, 10), 0);
    EQ(fs_read(fs, (uint32_t)ino, 500, buf, 10), 0);
    EQ(fs_read(fs, (uint32_t)ino, 6, buf, 100), 5);

    /* A write that straddles a block boundary. */
    char big[3000];
    for (int k = 0; k < 3000; k++) big[k] = (char)('a' + k % 26);
    EQ(fs_write(fs, (uint32_t)ino, 1000, big, 3000), 3000);
    char back[3000];
    EQ(fs_read(fs, (uint32_t)ino, 1000, back, 3000), 3000);
    CHECK(memcmp(big, back, 3000) == 0);
    fs_stat_t st;
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.size, 4000);
    EQ(st.blocks, 4);

    /* Holes: writing far past the end leaves unwritten blocks as zeros,
     * and doesn't allocate them. */
    int sparse = fs_create(fs, "/sparse");
    EQ(fs_write(fs, (uint32_t)sparse, 5 * FS_BLOCK_SIZE + 7, "X", 1), 1);
    fs_stat(fs, (uint32_t)sparse, &st);
    EQ(st.size, 5 * FS_BLOCK_SIZE + 8);
    EQ(st.blocks, 1);
    char z[FS_BLOCK_SIZE];
    memset(z, 1, sizeof z);
    EQ(fs_read(fs, (uint32_t)sparse, 2 * FS_BLOCK_SIZE, z, sizeof z), FS_BLOCK_SIZE);
    int zeros = 1;
    for (int k = 0; k < FS_BLOCK_SIZE; k++) zeros &= z[k] == 0;
    CHECK(zeros);

    /* Data survives closing and reopening. */
    fs_close(fs);
    fs = fs_open(IMG, NULL);
    memset(buf, 0, sizeof buf);
    EQ(fs_read(fs, (uint32_t)fs_lookup(fs, "/a.txt"), 0, buf, 11), 11);
    CHECK(strcmp(buf, "hippo world") == 0);
    fs_close(fs);
    expect_clean();
}

/* Walks a file through direct blocks, the indirect block and the
 * double-indirect block, and checks the block counts at each step. */
static void test_big_files(void) {
    fs_t *fs = fresh(4096, 64);
    uint32_t start = free_blocks(fs);
    int ino = fs_create(fs, "/big");
    static char block[FS_BLOCK_SIZE];
    fs_stat_t st;
    struct { uint32_t fb; uint32_t blocks; } steps[] = {
        {0, 1},                     /* direct */
        {FS_NDIRECT - 1, 2},        /* last direct */
        {FS_NDIRECT, 4},            /* first indirect: + the indirect block */
        {FS_NDIRECT + FS_PTRS - 1, 5},
        {FS_NDIRECT + FS_PTRS, 8},  /* first double-indirect: + 2 pointer blocks */
        {FS_NDIRECT + FS_PTRS + FS_PTRS, 10}, /* a second indirect under it */
    };
    for (size_t k = 0; k < sizeof steps / sizeof steps[0]; k++) {
        memset(block, (int)k + 1, sizeof block);
        EQ(fs_write(fs, (uint32_t)ino, steps[k].fb * FS_BLOCK_SIZE, block, FS_BLOCK_SIZE), FS_BLOCK_SIZE);
        fs_stat(fs, (uint32_t)ino, &st);
        EQ(st.blocks, steps[k].blocks);
        EQ(free_blocks(fs), start - steps[k].blocks);
    }
    for (size_t k = 0; k < sizeof steps / sizeof steps[0]; k++) {
        EQ(fs_read(fs, (uint32_t)ino, steps[k].fb * FS_BLOCK_SIZE, block, FS_BLOCK_SIZE), FS_BLOCK_SIZE);
        CHECK(block[0] == (char)(k + 1) && block[FS_BLOCK_SIZE - 1] == (char)(k + 1));
    }
    uint32_t list[16];
    EQ(fs_blocks(fs, (uint32_t)ino, list, 16), 10);

    /* Shrinking gives back data and pointer blocks in stages. */
    EQ(fs_truncate(fs, (uint32_t)ino, (FS_NDIRECT + FS_PTRS + 1) * FS_BLOCK_SIZE), 0);
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.blocks, 8);
    EQ(fs_truncate(fs, (uint32_t)ino, (FS_NDIRECT + 1) * FS_BLOCK_SIZE), 0);
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.blocks, 4);
    EQ(fs_truncate(fs, (uint32_t)ino, FS_NDIRECT * FS_BLOCK_SIZE), 0);
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.blocks, 2); /* exactly the direct blocks: the indirect block goes */
    EQ(fs_truncate(fs, (uint32_t)ino, 100), 0);
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.blocks, 1);
    EQ(st.size, 100);
    /* Growing again shows zeros, not the old bytes. */
    EQ(fs_truncate(fs, (uint32_t)ino, 200), 0);
    char tail[100];
    EQ(fs_read(fs, (uint32_t)ino, 100, tail, 100), 100);
    int zeros = 1;
    for (int k = 0; k < 100; k++) zeros &= tail[k] == 0;
    CHECK(zeros);
    EQ(fs_truncate(fs, (uint32_t)ino, 0), 0);
    EQ(free_blocks(fs), start);

    /* The largest offset a file can reach. */
    uint32_t max = FS_MAX_FILE_BLOCKS * FS_BLOCK_SIZE;
    EQ(fs_write(fs, (uint32_t)ino, max - 1, "z", 1), 1);
    EQ(fs_write(fs, (uint32_t)ino, max, "z", 1), -EFBIG);
    EQ(fs_truncate(fs, (uint32_t)ino, max + 1), -EFBIG);
    EQ(fs_unlink(fs, "/big"), 0);
    EQ(free_blocks(fs), start);
    fs_close(fs);
    expect_clean();
}

static int count_cb(void *ctx, const char *name, uint32_t ino) {
    (void)name; (void)ino;
    (*(int *)ctx)++;
    return 0;
}

static void test_directories(void) {
    fs_t *fs = fresh(1024, 0);
    uint32_t blocks0 = free_blocks(fs), inodes0 = free_inodes(fs);
    int docs = fs_mkdir(fs, "/docs");
    CHECK(docs > 1);
    CHECK(fs_mkdir(fs, "/docs/2026") > 1);
    int f = fs_create(fs, "/docs/2026/notes.txt");
    CHECK(f > 1);
    EQ(fs_lookup(fs, "/docs/2026/notes.txt"), f);
    EQ(fs_lookup(fs, "//docs///2026/notes.txt"), f); /* extra slashes are fine */
    EQ(fs_lookup(fs, "/docs/2026/../2026/notes.txt"), f);
    EQ(fs_lookup(fs, "/docs/2026/./notes.txt"), f);
    EQ(fs_lookup(fs, "/docs/2026/.."), docs);
    EQ(fs_lookup(fs, "/../.."), FS_ROOT);

    /* Link counts: a directory has its entry in the parent, its own ".",
     * and one ".." from each subdirectory. */
    fs_stat_t st;
    fs_stat(fs, FS_ROOT, &st);
    EQ(st.links, 3);
    fs_stat(fs, (uint32_t)docs, &st);
    EQ(st.links, 3);

    /* Errors. */
    EQ(fs_mkdir(fs, "/docs"), -EEXIST);
    EQ(fs_create(fs, "/docs/2026/notes.txt"), -EEXIST);
    EQ(fs_lookup(fs, "/nope"), -ENOENT);
    EQ(fs_create(fs, "/nope/x"), -ENOENT);
    EQ(fs_lookup(fs, "/docs/2026/notes.txt/x"), -ENOTDIR);
    EQ(fs_create(fs, "/docs/2026/notes.txt/x"), -ENOTDIR);
    EQ(fs_lookup(fs, "relative"), -EINVAL);
    EQ(fs_create(fs, "/"), -EINVAL);
    EQ(fs_mkdir(fs, "/."), -EINVAL);
    EQ(fs_mkdir(fs, "/docs/.."), -EINVAL);
    char longname[64] = "/";
    memset(longname + 1, 'n', FS_NAME_MAX);
    CHECK(fs_create(fs, longname) > 1); /* exactly the maximum */
    EQ(fs_lookup(fs, longname) > 1, 1);
    strcat(longname, "n");
    EQ(fs_create(fs, longname), -ENAMETOOLONG);
    EQ(fs_lookup(fs, longname), -ENAMETOOLONG);
    EQ(fs_unlink(fs, longname), -ENAMETOOLONG);
    longname[FS_NAME_MAX + 1] = '\0';
    EQ(fs_unlink(fs, longname), 0);

    EQ(fs_rmdir(fs, "/docs"), -ENOTEMPTY);
    EQ(fs_unlink(fs, "/docs"), -EISDIR);
    EQ(fs_rmdir(fs, "/docs/2026/notes.txt"), -ENOTDIR);
    EQ(fs_rmdir(fs, "/"), -EINVAL);
    EQ(fs_rmdir(fs, "/docs/."), -EINVAL);

    /* Hard links. */
    EQ(fs_link(fs, "/docs/2026/notes.txt", "/notes"), 0);
    fs_stat(fs, (uint32_t)f, &st);
    EQ(st.links, 2);
    EQ(fs_link(fs, "/docs", "/docs2"), -EPERM);
    EQ(fs_link(fs, "/notes", "/docs"), -EEXIST);
    EQ(fs_write(fs, (uint32_t)f, 0, "shared", 6), 6);
    EQ(fs_unlink(fs, "/docs/2026/notes.txt"), 0);
    char buf[8] = {0};
    EQ(fs_read(fs, (uint32_t)fs_lookup(fs, "/notes"), 0, buf, 6), 6);
    CHECK(strcmp(buf, "shared") == 0); /* the other name still works */
    fs_stat(fs, (uint32_t)f, &st);
    EQ(st.links, 1);
    EQ(fs_unlink(fs, "/notes"), 0);
    EQ(fs_stat(fs, (uint32_t)f, &st), -ENOENT); /* freed with its last link */

    /* Deleted entries leave a slot that the next name reuses. */
    int n = 0;
    fs_readdir(fs, FS_ROOT, count_cb, &n);
    EQ(n, 3); /* ".", "..", "docs" */
    fs_stat(fs, FS_ROOT, &st);
    uint32_t root_size = st.size;
    CHECK(fs_create(fs, "/again") > 1);
    fs_stat(fs, FS_ROOT, &st);
    EQ(st.size, root_size);

    EQ(fs_rmdir(fs, "/docs/2026"), 0);
    EQ(fs_rmdir(fs, "/docs"), 0);
    EQ(fs_unlink(fs, "/again"), 0);
    fs_stat(fs, FS_ROOT, &st);
    EQ(st.links, 2);
    EQ(free_inodes(fs), inodes0);
    EQ(free_blocks(fs), blocks0);
    fs_close(fs);
    expect_clean();

    /* A directory that needs many blocks of entries. */
    fs = fresh(2048, 600);
    char name[32];
    for (int k = 0; k < 500; k++) {
        snprintf(name, sizeof name, "/file-%03d", k);
        if (fs_create(fs, name) < 0) { CHECK(0); break; }
    }
    n = 0;
    fs_readdir(fs, FS_ROOT, count_cb, &n);
    EQ(n, 502);
    fs_stat(fs, FS_ROOT, &st);
    EQ(st.size, 502 * FS_DIRENT_SIZE);
    EQ(st.blocks, 17); /* 16 blocks of entries + the indirect block */
    CHECK(fs_lookup(fs, "/file-499") > 1);
    fs_close(fs);
    expect_clean();
}

static void test_out_of_space(void) {
    fs_t *fs = fresh(64, 16);
    uint32_t blocks0 = free_blocks(fs), inodes0 = free_inodes(fs);
    int ino = fs_create(fs, "/fill");
    static char data[128 * FS_BLOCK_SIZE];
    memset(data, 'f', sizeof data);
    long w = fs_write(fs, (uint32_t)ino, 0, data, sizeof data);
    /* All free blocks but one (the indirect block) hold data. */
    EQ(w, (long)(blocks0 - 1) * FS_BLOCK_SIZE);
    EQ(free_blocks(fs), 0);
    EQ(fs_write(fs, (uint32_t)ino, (uint32_t)w, "x", 1), -ENOSPC);
    EQ(fs_mkdir(fs, "/d"), -ENOSPC); /* a directory needs a block */
    fs_stat_t st;
    fs_stat(fs, (uint32_t)ino, &st);
    EQ(st.size, w);
    EQ(free_inodes(fs), inodes0 - 1); /* the failed mkdir gave its inode back */
    fs_close(fs);
    expect_clean();

    fs = fs_open(IMG, NULL);
    EQ(fs_unlink(fs, "/fill"), 0);
    EQ(free_blocks(fs), blocks0);
    /* Running out of inodes. */
    char name[16];
    int made = 0;
    for (int k = 0; k < 40; k++) {
        snprintf(name, sizeof name, "/f%d", k);
        int r = fs_create(fs, name);
        if (r == -ENOSPC) break;
        CHECK(r > 1);
        made++;
    }
    EQ(made, inodes0);
    EQ(free_inodes(fs), 0);
    fs_close(fs);
    expect_clean();
}

/* Random operations on a handful of files, checked against a copy of each
 * file kept in memory. */
#define NF 6
#define MAXSZ (300 * FS_BLOCK_SIZE) /* reaches into double-indirect blocks */
static void test_random_model(void) {
    fs_t *fs = fresh(8192, 64);
    uint32_t blocks0 = free_blocks(fs);
    static uint8_t model[NF][MAXSZ];
    static uint8_t buf[MAXSZ];
    uint32_t size[NF] = {0};
    int ino[NF];
    char name[NF][16];
    for (int k = 0; k < NF; k++) {
        snprintf(name[k], sizeof name[k], "/m%d", k);
        ino[k] = -1;
    }
    for (int step = 0; step < 3000; step++) {
        int k = (int)rnd(NF);
        uint32_t op = rnd(10);
        if (ino[k] < 0) {
            ino[k] = fs_create(fs, name[k]);
            CHECK(ino[k] > 1);
            size[k] = 0;
        } else if (op < 6) { /* write */
            uint32_t off = rnd(4) == 0 ? rnd(MAXSZ) : rnd(size[k] + 1 < MAXSZ ? size[k] + 1 : MAXSZ);
            uint32_t len = rnd(op < 3 ? 64 : 5000);
            if (off + len > MAXSZ) len = MAXSZ - off;
            for (uint32_t b = 0; b < len; b++) buf[b] = (uint8_t)rnd(256);
            EQ(fs_write(fs, (uint32_t)ino[k], off, buf, len), len);
            if (off > size[k]) memset(model[k] + size[k], 0, off - size[k]);
            memcpy(model[k] + off, buf, len);
            if (off + len > size[k]) size[k] = off + len;
        } else if (op < 8) { /* truncate */
            uint32_t to = rnd(MAXSZ);
            if (rnd(2)) to = size[k] ? rnd(size[k]) : 0;
            EQ(fs_truncate(fs, (uint32_t)ino[k], to), 0);
            if (to > size[k]) memset(model[k] + size[k], 0, to - size[k]);
            size[k] = to;
        } else if (op == 8) { /* delete */
            EQ(fs_unlink(fs, name[k]), 0);
            ino[k] = -1;
        } else { /* read back a random piece */
            uint32_t off = rnd(size[k] + 1), len = rnd(8000);
            long r = fs_read(fs, (uint32_t)ino[k], off, buf, len);
            uint32_t want = off + len > size[k] ? size[k] - off : len;
            EQ(r, want);
            CHECK(memcmp(buf, model[k] + off, want) == 0);
        }
        if (step % 500 == 499) { /* full comparison, then fsck */
            for (int j = 0; j < NF; j++) {
                if (ino[j] < 0) continue;
                fs_stat_t st;
                fs_stat(fs, (uint32_t)ino[j], &st);
                EQ(st.size, size[j]);
                EQ(fs_read(fs, (uint32_t)ino[j], 0, buf, MAXSZ), size[j]);
                CHECK(memcmp(buf, model[j], size[j]) == 0);
            }
            fs_close(fs);
            expect_clean();
            fs = fs_open(IMG, NULL);
        }
    }
    for (int k = 0; k < NF; k++)
        if (ino[k] >= 0) EQ(fs_unlink(fs, name[k]), 0);
    EQ(free_blocks(fs), blocks0); /* nothing leaked */
    fs_close(fs);
    expect_clean();
}

/* ---- fsck finds damage ---------------------------------------------- */

static uint32_t super_field(int i) {
    FILE *f = fopen(IMG, "rb");
    uint8_t b[4];
    fseek(f, 12 + 4 * i, SEEK_SET);
    size_t got = fread(b, 1, 4, f);
    fclose(f);
    return got == 4 ? (uint32_t)b[0] | (uint32_t)b[1] << 8 | (uint32_t)b[2] << 16 | (uint32_t)b[3] << 24 : 0;
}

static void poke(long offset, const void *bytes, size_t n) {
    FILE *f = fopen(IMG, "r+b");
    fseek(f, offset, SEEK_SET);
    fwrite(bytes, 1, n, f);
    fclose(f);
}

static uint8_t peek(long offset) {
    FILE *f = fopen(IMG, "rb");
    fseek(f, offset, SEEK_SET);
    int c = fgetc(f);
    fclose(f);
    return (uint8_t)c;
}

/* Builds a small tree and returns the inode of /dir/file. */
static int build_tree(void) {
    fs_t *fs = fresh(256, 32);
    fs_mkdir(fs, "/dir");
    int f = fs_create(fs, "/dir/file");
    fs_write(fs, (uint32_t)f, 0, "some data that fills a block", 28);
    fs_close(fs);
    return f;
}

static long inode_offset(uint32_t ino) {
    uint32_t itable = super_field(6);
    return (long)itable * FS_BLOCK_SIZE + (long)ino * FS_INODE_SIZE;
}

/* Runs fsck and returns 1 if its report contains `text`. */
static int fsck_says(const char *text) {
    FILE *out = tmpfile();
    fs_check(IMG, out);
    long n = ftell(out);
    char *report = calloc(1, (size_t)n + 1);
    rewind(out);
    size_t got = fread(report, 1, (size_t)n, out);
    report[got] = '\0';
    fclose(out);
    int found = strstr(report, text) != NULL;
    if (!found) fprintf(stderr, "fsck report lacks \"%s\":\n%s", text, report);
    free(report);
    return found;
}

static void test_fsck_finds_damage(void) {
    enum { BBITMAP = 4 }; /* superblock field: first block of the block bitmap */

    /* 1. A block marked used that nothing owns: a leak. */
    build_tree();
    expect_clean();
    uint32_t bb = super_field(BBITMAP);
    long last_byte = (long)bb * FS_BLOCK_SIZE + 255 / 8;
    uint8_t v = (uint8_t)(peek(last_byte) | 0x80); /* block 255 */
    poke(last_byte, &v, 1);
    CHECK(fsck_says("block 255 is marked used but nothing uses it (leaked)"));

    /* 2. A block in use but marked free: it could be handed out twice. */
    int f = build_tree();
    fs_t *fs = fs_open(IMG, NULL);
    uint32_t blk;
    EQ(fs_blocks(fs, (uint32_t)f, &blk, 1), 1);
    fs_close(fs);
    long byte = (long)bb * FS_BLOCK_SIZE + blk / 8;
    v = (uint8_t)(peek(byte) & ~(1u << (blk % 8)));
    poke(byte, &v, 1);
    CHECK(fsck_says("is in use but marked free"));

    /* 3. A wrong link count. */
    f = build_tree();
    v = 5;
    poke(inode_offset((uint32_t)f) + 2, &v, 1);
    EQ(fs_check(IMG, NULL), 1);
    CHECK(fsck_says("link count is 5 but 1 entries point to it"));

    /* 4. An inode in use that no directory leads to (an orphan). */
    build_tree();
    fs = fs_open(IMG, NULL);
    int g = fs_create(fs, "/orphan");
    fs_close(fs);
    /* Wipe the directory entry but leave the inode. */
    fs = fs_open(IMG, NULL);
    fs_blocks(fs, FS_ROOT, &blk, 1);
    fs_close(fs);
    static const uint8_t zero[FS_DIRENT_SIZE];
    poke((long)blk * FS_BLOCK_SIZE + 3 * FS_DIRENT_SIZE, zero, sizeof zero); /* ".", "..", "dir", "orphan" */
    int problems = fs_check(IMG, NULL);
    CHECK(problems >= 2); /* orphan, and its link count no longer matches */
    CHECK(fsck_says("no directory leads to it (orphan)"));
    (void)g;

    /* 5. Two files claiming the same block. */
    f = build_tree();
    fs = fs_open(IMG, NULL);
    int h = fs_create(fs, "/other");
    fs_write(fs, (uint32_t)h, 0, "x", 1);
    fs_blocks(fs, (uint32_t)f, &blk, 1);
    fs_close(fs);
    uint8_t p[4] = {(uint8_t)blk, (uint8_t)(blk >> 8), 0, 0};
    poke(inode_offset((uint32_t)h) + 12, p, 4); /* direct[0] of /other */
    CHECK(fs_check(IMG, NULL) >= 2); /* shared block, and /other's old block leaks */
    CHECK(fsck_says("is used by both inode"));

    /* 6. A wrong free count in the superblock. */
    build_tree();
    uint8_t q[4] = {1, 0, 0, 0};
    poke(12 + 4 * 9, q, 4);
    EQ(fs_check(IMG, NULL), 1);
    CHECK(fsck_says("superblock says 1 free blocks"));

    /* 7. A block pointer past the end of the disk. */
    f = build_tree();
    uint8_t far[4] = {0xff, 0xff, 0, 0};
    poke(inode_offset((uint32_t)f) + 52, far, 4); /* indirect */
    CHECK(fs_check(IMG, NULL) >= 1);
    CHECK(fsck_says("block list can't be read"));
}

int main(void) {
    test_format_and_open();
    test_read_write();
    test_big_files();
    test_directories();
    test_out_of_space();
    test_random_model();
    test_fsck_finds_damage();
    remove(IMG);
    printf("%d checks, %d failed\n", checks, failures);
    return failures ? 1 : 0;
}
