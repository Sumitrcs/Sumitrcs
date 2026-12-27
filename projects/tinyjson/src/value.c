/* Looking things up in a parsed document, and writing JSON back out. */
#include "tinyjson.h"

#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

const char *json_type_name(json_type t) {
    static const char *names[] = {"null", "boolean", "number", "string", "array", "object"};
    return (unsigned)t < sizeof names / sizeof names[0] ? names[t] : "?";
}

static const json_value *get_n(const json_value *obj, const char *key, size_t key_len) {
    if (!obj || obj->type != JSON_OBJECT) return NULL;
    /* Search from the end, so a repeated key gives its last value, as
     * JavaScript's JSON.parse does. A linear scan is fine for the small
     * objects JSON usually holds; see the README for making it faster. */
    for (size_t i = obj->as.object.len; i-- > 0;) {
        const json_member *m = &obj->as.object.members[i];
        if (m->key_len == key_len && memcmp(m->key, key, key_len) == 0) return m->value;
    }
    return NULL;
}

const json_value *json_get(const json_value *obj, const char *key) { return get_n(obj, key, strlen(key)); }

const json_value *json_at(const json_value *arr, size_t i) {
    if (!arr || arr->type != JSON_ARRAY || i >= arr->as.array.len) return NULL;
    return arr->as.array.items[i];
}

/* .name   [3]   ["any key"]   (a leading name may omit the dot) */
const json_value *json_query(const json_value *v, const char *path) {
    const char *s = path;
    char key[256];
    while (v && *s) {
        if (*s == '.' && (s[1] == '\0' || s[1] == '.' || s[1] == '[')) {
            s++; /* "." alone means "this value" */
            continue;
        }
        if (*s == '[' && s[1] == '"') {
            size_t n = 0;
            s += 2;
            while (*s && *s != '"') {
                if (*s == '\\' && (s[1] == '"' || s[1] == '\\')) s++;
                if (n + 1 >= sizeof key) return NULL;
                key[n++] = *s++;
            }
            if (s[0] != '"' || s[1] != ']') return NULL;
            s += 2;
            v = get_n(v, key, n);
        } else if (*s == '[') {
            s++;
            if (*s < '0' || *s > '9') return NULL;
            size_t i = 0;
            while (*s >= '0' && *s <= '9') {
                if (i > ((size_t)-1 - 9) / 10) return NULL; /* would overflow */
                i = i * 10 + (size_t)(*s++ - '0');
            }
            if (*s++ != ']') return NULL;
            v = json_at(v, i);
        } else {
            if (*s == '.') s++;
            const char *start = s;
            while (*s && *s != '.' && *s != '[') s++;
            if (s == start) return NULL;
            v = get_n(v, start, (size_t)(s - start));
        }
    }
    return v;
}

/* ---- writing ----------------------------------------------------------- */

typedef struct {
    char *data;
    size_t len, cap;
    int ok;
} out;

static void put(out *o, const char *s, size_t n) {
    if (!o->ok) return;
    if (o->len + n + 1 > o->cap) {
        size_t cap = o->cap ? o->cap * 2 : 256;
        while (cap < o->len + n + 1) cap *= 2;
        char *bigger = realloc(o->data, cap);
        if (!bigger) {
            o->ok = 0;
            return;
        }
        o->data = bigger;
        o->cap = cap;
    }
    memcpy(o->data + o->len, s, n);
    o->len += n;
    o->data[o->len] = '\0';
}

static void puts_(out *o, const char *s) { put(o, s, strlen(s)); }

static void newline(out *o, int indent, int level) {
    if (!indent) return;
    put(o, "\n", 1);
    for (int i = 0; i < indent * level; i++) put(o, " ", 1);
}

/* Escapes what JSON requires (quote, backslash, control characters) and
 * nothing else: other characters, including non-ASCII, are copied as UTF-8. */
static void write_string(out *o, const char *s, size_t n) {
    put(o, "\"", 1);
    size_t run = 0;
    for (size_t i = 0; i < n; i++) {
        unsigned char c = (unsigned char)s[i];
        const char *esc = NULL;
        char buf[8];
        switch (c) {
        case '"': esc = "\\\""; break;
        case '\\': esc = "\\\\"; break;
        case '\b': esc = "\\b"; break;
        case '\f': esc = "\\f"; break;
        case '\n': esc = "\\n"; break;
        case '\r': esc = "\\r"; break;
        case '\t': esc = "\\t"; break;
        default:
            if (c < 0x20) {
                snprintf(buf, sizeof buf, "\\u%04x", c);
                esc = buf;
            }
        }
        if (esc) {
            put(o, s + run, i - run);
            puts_(o, esc);
            run = i + 1;
        }
    }
    put(o, s + run, n - run);
    put(o, "\"", 1);
}

/* The shortest decimal form that reads back as exactly the same double:
 * try 15 significant digits (enough for most numbers), then 16, then 17,
 * which always round-trips. */
static void write_number(out *o, double d) {
    if (!isfinite(d)) {
        puts_(o, "null"); /* JSON has no NaN or Infinity */
        return;
    }
    char buf[32];
    for (int digits = 15; digits <= 17; digits++) {
        snprintf(buf, sizeof buf, "%.*g", digits, d);
        if (strtod(buf, NULL) == d) break;
    }
    puts_(o, buf);
}

static void write_value(out *o, const json_value *v, int indent, int level) {
    switch (v->type) {
    case JSON_NULL: puts_(o, "null"); break;
    case JSON_BOOL: puts_(o, v->as.boolean ? "true" : "false"); break;
    case JSON_NUMBER: write_number(o, v->as.number); break;
    case JSON_STRING: write_string(o, v->as.string.chars, v->as.string.len); break;
    case JSON_ARRAY:
        if (v->as.array.len == 0) {
            puts_(o, "[]");
            break;
        }
        put(o, "[", 1);
        for (size_t i = 0; i < v->as.array.len; i++) {
            if (i) put(o, ",", 1);
            newline(o, indent, level + 1);
            write_value(o, v->as.array.items[i], indent, level + 1);
        }
        newline(o, indent, level);
        put(o, "]", 1);
        break;
    case JSON_OBJECT:
        if (v->as.object.len == 0) {
            puts_(o, "{}");
            break;
        }
        put(o, "{", 1);
        for (size_t i = 0; i < v->as.object.len; i++) {
            const json_member *m = &v->as.object.members[i];
            if (i) put(o, ",", 1);
            newline(o, indent, level + 1);
            write_string(o, m->key, m->key_len);
            puts_(o, indent ? ": " : ":");
            write_value(o, m->value, indent, level + 1);
        }
        newline(o, indent, level);
        put(o, "}", 1);
        break;
    }
}

char *json_write(const json_value *v, int indent) {
    out o = {NULL, 0, 0, 1};
    put(&o, "", 0);
    if (v) write_value(&o, v, indent < 0 ? 0 : indent, 0);
    if (!o.ok) {
        free(o.data);
        return NULL;
    }
    return o.data;
}
