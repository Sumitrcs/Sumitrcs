/* tinyjson: check, pretty-print, minify or query JSON from the command line.
 *
 *   tinyjson data.json                    pretty-print (2-space indent)
 *   tinyjson -c data.json                 compact
 *   tinyjson -q '.users[0].name' data.json
 *   tinyjson --check *.json               validate only
 *   curl -s https://... | tinyjson -q .items[2]
 */
#include "tinyjson.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void usage(FILE *f) {
    fprintf(f,
            "usage: tinyjson [options] [FILE ...]   (no FILE, or -, reads standard input)\n"
            "  -c, --compact      print without whitespace\n"
            "  -i, --indent N     spaces per level (default 2)\n"
            "  -q, --query PATH   print only the value at PATH, e.g. .users[0].name\n"
            "  -r, --raw          with -q: print a string without quotes\n"
            "      --check        only check that each file is valid JSON\n");
}

static char *read_all(FILE *f, size_t *len) {
    size_t cap = 65536, n = 0;
    char *buf = malloc(cap);
    if (!buf) return NULL;
    size_t got;
    while ((got = fread(buf + n, 1, cap - n, f)) > 0) {
        n += got;
        if (n == cap) {
            char *bigger = realloc(buf, cap *= 2);
            if (!bigger) {
                free(buf);
                return NULL;
            }
            buf = bigger;
        }
    }
    if (ferror(f)) {
        free(buf);
        return NULL;
    }
    *len = n;
    return buf;
}

int main(int argc, char **argv) {
    int indent = 2, check = 0, raw = 0;
    const char *query = NULL;
    const char *files[256];
    int nfiles = 0;
    for (int i = 1; i < argc; i++) {
        const char *a = argv[i];
        if (!strcmp(a, "-h") || !strcmp(a, "--help")) {
            usage(stdout);
            return 0;
        } else if (!strcmp(a, "-c") || !strcmp(a, "--compact")) {
            indent = 0;
        } else if ((!strcmp(a, "-i") || !strcmp(a, "--indent")) && i + 1 < argc) {
            char *end;
            long n = strtol(argv[++i], &end, 10);
            if (*end || n < 0 || n > 16) {
                fprintf(stderr, "tinyjson: --indent needs a number from 0 to 16\n");
                return 2;
            }
            indent = (int)n;
        } else if ((!strcmp(a, "-q") || !strcmp(a, "--query")) && i + 1 < argc) {
            query = argv[++i];
        } else if (!strcmp(a, "-r") || !strcmp(a, "--raw")) {
            raw = 1;
        } else if (!strcmp(a, "--check")) {
            check = 1;
        } else if (a[0] == '-' && a[1]) {
            fprintf(stderr, "tinyjson: unknown option %s\n", a);
            usage(stderr);
            return 2;
        } else if (nfiles < (int)(sizeof files / sizeof files[0])) {
            files[nfiles++] = a;
        }
    }
    if (nfiles == 0) files[nfiles++] = "-";

    int status = 0;
    for (int f = 0; f < nfiles; f++) {
        const char *name = files[f];
        FILE *in = strcmp(name, "-") ? fopen(name, "rb") : stdin;
        if (!in) {
            perror(name);
            status = 1;
            continue;
        }
        size_t len;
        char *text = read_all(in, &len);
        if (in != stdin) fclose(in);
        if (!text) {
            fprintf(stderr, "tinyjson: %s: could not read\n", name);
            status = 1;
            continue;
        }
        json_error err;
        json_value *doc = json_parse(text, len, &err);
        const char *shown = strcmp(name, "-") ? name : "<stdin>";
        if (!doc) {
            fprintf(stderr, "%s:%zu:%zu: %s\n", shown, err.line, err.column, err.message);
            /* Show the line with a caret under the problem. */
            size_t line_start = err.offset - (err.column - 1);
            size_t line_end = line_start;
            while (line_end < len && text[line_end] != '\n' && text[line_end] != '\r' && line_end - line_start < 200) line_end++;
            fprintf(stderr, "  %.*s\n  %*s^\n", (int)(line_end - line_start), text + line_start, (int)(err.column - 1), "");
            free(text);
            status = 1;
            continue;
        }
        free(text);
        if (check) {
            if (nfiles > 1) printf("%s: ok\n", shown);
        } else {
            const json_value *v = query ? json_query(doc, query) : doc;
            if (!v) {
                fprintf(stderr, "tinyjson: %s: nothing at %s\n", shown, query);
                status = 1;
            } else if (raw && v->type == JSON_STRING) {
                fwrite(v->as.string.chars, 1, v->as.string.len, stdout);
                putchar('\n');
            } else {
                char *s = json_write(v, indent);
                if (!s) {
                    fprintf(stderr, "tinyjson: out of memory\n");
                    status = 1;
                } else {
                    puts(s);
                    free(s);
                }
            }
        }
        json_free(doc);
    }
    return status;
}
