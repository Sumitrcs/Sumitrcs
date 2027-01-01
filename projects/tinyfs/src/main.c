/* tinyfs: command-line tool for tinyfs disk images. */
#include "tinyfs.h"

#include <errno.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

static const char *prog = "tinyfs";

static void usage(void) {
    fprintf(stderr,
            "usage: %s <image> <command> [args]\n"
            "\n"
            "  mkfs <blocks> [inodes]   create an empty file system (1 KB blocks)\n"
            "  df                       space and inodes used\n"
            "  ls [path]                list a directory\n"
            "  tree [path]              show the whole tree\n"
            "  mkdir <path>             make a directory\n"
            "  put <host-file> <path>   copy a file in (- reads stdin)\n"
            "  write <path> <text>      write text to a file (replaces it)\n"
            "  cat <path>               print a file\n"
            "  ln <existing> <new>      make a hard link\n"
            "  rm <path>                remove a file\n"
            "  rmdir <path>             remove an empty directory\n"
            "  truncate <path> <size>   cut or extend a file\n"
            "  stat <path>              show an inode\n"
            "  blocks <path>            show which disk blocks hold a file\n"
            "  fsck                     check the file system for damage\n",
            prog);
    exit(2);
}

static int fail(const char *what, int err) {
    fprintf(stderr, "%s: %s: %s\n", prog, what, strerror(-err));
    return 1;
}

static fs_t *open_or_die(const char *img) {
    int err;
    fs_t *fs = fs_open(img, &err);
    if (!fs) {
        fprintf(stderr, "%s: %s: %s\n", prog, img, err == -EINVAL ? "not a tinyfs image" : strerror(-err));
        exit(1);
    }
    return fs;
}

static int resolve(fs_t *fs, const char *path) {
    int ino = fs_lookup(fs, path);
    if (ino < 0) {
        fail(path, ino);
        fs_close(fs);
        exit(1);
    }
    return ino;
}

/* ---- ls and tree ------------------------------------------------------ */

typedef struct {
    fs_t *fs;
    int depth;
    char path[4096];
} walk_t;

static int print_entry(void *ctx, const char *name, uint32_t ino) {
    walk_t *w = ctx;
    fs_stat_t st;
    if (fs_stat(w->fs, ino, &st)) return 0;
    printf("%c %5u %3u %10u  %s%s\n", st.type == FS_DIR ? 'd' : '-', ino, st.links, st.size, name,
           st.type == FS_DIR && strcmp(name, ".") && strcmp(name, "..") ? "/" : "");
    return 0;
}

static int tree_entry(void *ctx, const char *name, uint32_t ino) {
    walk_t *w = ctx;
    if (!strcmp(name, ".") || !strcmp(name, "..")) return 0;
    fs_stat_t st;
    if (fs_stat(w->fs, ino, &st)) return 0;
    printf("%*s%s%s", 2 * w->depth, "", name, st.type == FS_DIR ? "/" : "");
    if (st.type == FS_FILE) printf("  (%u bytes, inode %u)", st.size, ino);
    putchar('\n');
    if (st.type == FS_DIR) {
        w->depth++;
        fs_readdir(w->fs, ino, tree_entry, w);
        w->depth--;
    }
    return 0;
}

/* ---- main ------------------------------------------------------------- */

static int put(fs_t *fs, const char *host, const char *path) {
    FILE *in = strcmp(host, "-") ? fopen(host, "rb") : stdin;
    if (!in) return fail(host, -errno);
    int ino = fs_lookup(fs, path);
    if (ino == -ENOENT) ino = fs_create(fs, path);
    else if (ino >= 0) {
        int err = fs_truncate(fs, (uint32_t)ino, 0);
        if (err) ino = err;
    }
    if (ino < 0) {
        if (in != stdin) fclose(in);
        return fail(path, ino);
    }
    char buf[8192];
    uint32_t off = 0;
    size_t n;
    int rc = 0;
    while ((n = fread(buf, 1, sizeof buf, in)) > 0) {
        long w = fs_write(fs, (uint32_t)ino, off, buf, (uint32_t)n);
        if (w < 0) { rc = fail(path, (int)w); break; }
        off += (uint32_t)w;
        if ((size_t)w < n) { rc = fail(path, -ENOSPC); break; }
    }
    if (in != stdin) fclose(in);
    return rc;
}

int main(int argc, char **argv) {
    if (argc < 3) usage();
    const char *img = argv[1], *cmd = argv[2];
    char **a = argv + 3;
    int na = argc - 3;

    if (!strcmp(cmd, "mkfs")) {
        if (na < 1) usage();
        int err = fs_format(img, (uint32_t)strtoul(a[0], NULL, 10), na > 1 ? (uint32_t)strtoul(a[1], NULL, 10) : 0);
        if (err) return fail(img, err);
        fs_t *fs = open_or_die(img);
        fs_info_t info;
        fs_info(fs, &info);
        printf("%s: %u blocks of %d bytes, %u inodes, data starts at block %u\n", img, info.total_blocks,
               FS_BLOCK_SIZE, info.total_inodes, info.data_start);
        return fs_close(fs) ? 1 : 0;
    }
    if (!strcmp(cmd, "fsck")) {
        int problems = fs_check(img, stdout);
        if (problems == 0) printf("%s: clean\n", img);
        else printf("%s: %d problem%s\n", img, problems, problems == 1 ? "" : "s");
        return problems ? 1 : 0;
    }

    fs_t *fs = open_or_die(img);
    int rc = 0, err = 0;
    if (!strcmp(cmd, "df") && na == 0) {
        fs_info_t i;
        fs_info(fs, &i);
        uint32_t data = i.total_blocks - i.data_start;
        printf("blocks  %6u used  %6u free  %6u data blocks in all (%u KB)\n", data - i.free_blocks, i.free_blocks, data, data);
        printf("inodes  %6u used  %6u free  %6u in all\n", i.total_inodes - i.free_inodes, i.free_inodes, i.total_inodes);
    } else if (!strcmp(cmd, "ls") && na <= 1) {
        walk_t w = {.fs = fs};
        err = fs_readdir(fs, (uint32_t)resolve(fs, na ? a[0] : "/"), print_entry, &w);
    } else if (!strcmp(cmd, "tree") && na <= 1) {
        walk_t w = {.fs = fs};
        printf("%s\n", na ? a[0] : "/");
        w.depth = 1;
        err = fs_readdir(fs, (uint32_t)resolve(fs, na ? a[0] : "/"), tree_entry, &w);
    } else if (!strcmp(cmd, "mkdir") && na == 1) {
        int r = fs_mkdir(fs, a[0]);
        if (r < 0) err = r;
    } else if (!strcmp(cmd, "put") && na == 2) {
        rc = put(fs, a[0], a[1]);
    } else if (!strcmp(cmd, "write") && na == 2) {
        int ino = fs_lookup(fs, a[0]);
        if (ino == -ENOENT) ino = fs_create(fs, a[0]);
        if (ino < 0) err = ino;
        else if (!(err = fs_truncate(fs, (uint32_t)ino, 0))) {
            long w = fs_write(fs, (uint32_t)ino, 0, a[1], (uint32_t)strlen(a[1]));
            if (w < 0) err = (int)w;
            else if ((size_t)w < strlen(a[1])) err = -ENOSPC;
        }
    } else if (!strcmp(cmd, "cat") && na == 1) {
        uint32_t ino = (uint32_t)resolve(fs, a[0]);
        char buf[8192];
        long n;
        uint32_t off = 0;
        while ((n = fs_read(fs, ino, off, buf, sizeof buf)) > 0) {
            fwrite(buf, 1, (size_t)n, stdout);
            off += (uint32_t)n;
        }
        if (n < 0) err = (int)n;
    } else if (!strcmp(cmd, "ln") && na == 2) {
        err = fs_link(fs, a[0], a[1]);
    } else if (!strcmp(cmd, "rm") && na == 1) {
        err = fs_unlink(fs, a[0]);
    } else if (!strcmp(cmd, "rmdir") && na == 1) {
        err = fs_rmdir(fs, a[0]);
    } else if (!strcmp(cmd, "truncate") && na == 2) {
        err = fs_truncate(fs, (uint32_t)resolve(fs, a[0]), (uint32_t)strtoul(a[1], NULL, 10));
    } else if (!strcmp(cmd, "stat") && na == 1) {
        fs_stat_t st;
        if (!(err = fs_stat(fs, (uint32_t)resolve(fs, a[0]), &st))) {
            time_t t = st.mtime;
            char when[32];
            strftime(when, sizeof when, "%Y-%m-%d %H:%M:%S", gmtime(&t));
            printf("inode %u  %s  links %u  size %u  blocks %u  modified %s UTC\n", st.ino,
                   st.type == FS_DIR ? "directory" : "file", st.links, st.size, st.blocks, when);
        }
    } else if (!strcmp(cmd, "blocks") && na == 1) {
        uint32_t ino = (uint32_t)resolve(fs, a[0]);
        int n = fs_blocks(fs, ino, NULL, 0);
        uint32_t *list = n > 0 ? malloc((size_t)n * sizeof *list) : NULL;
        if (n < 0) err = n;
        else if (n > 0 && !list) err = -ENOMEM;
        else {
            fs_blocks(fs, ino, list, n);
            printf("%d block%s:", n, n == 1 ? "" : "s");
            for (int i = 0; i < n; i++) printf(" %u", list[i]);
            putchar('\n');
        }
        free(list);
    } else {
        fs_close(fs);
        usage();
    }
    if (err) rc = fail(na ? a[0] : cmd, err);
    if (fs_close(fs)) rc = 1;
    return rc;
}
