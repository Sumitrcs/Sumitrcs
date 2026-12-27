/* tinyjson: a small, strict JSON parser and writer in C11.
 *
 *   json_error err;
 *   json_value *doc = json_parse(text, strlen(text), &err);
 *   if (!doc) { fprintf(stderr, "%zu:%zu: %s\n", err.line, err.column, err.message); ... }
 *   const json_value *name = json_query(doc, ".users[0].name");
 *   char *out = json_write(doc, 2);   // pretty-printed, malloc'd
 *   free(out);
 *   json_free(doc);
 */
#ifndef TINYJSON_H
#define TINYJSON_H

#include <stddef.h>

typedef enum { JSON_NULL, JSON_BOOL, JSON_NUMBER, JSON_STRING, JSON_ARRAY, JSON_OBJECT } json_type;

typedef struct json_value json_value;

typedef struct {
    char *key;  /* UTF-8, NUL-terminated (but may also contain \u0000: use key_len) */
    size_t key_len;
    json_value *value;
} json_member;

struct json_value {
    json_type type;
    union {
        int boolean;
        double number;
        struct { char *chars; size_t len; } string; /* UTF-8, NUL-terminated */
        struct { json_value **items; size_t len; } array;
        struct { json_member *members; size_t len; } object; /* in document order */
    } as;
};

typedef struct {
    size_t offset; /* byte offset of the problem */
    size_t line;   /* 1-based */
    size_t column; /* 1-based, counted in bytes */
    char message[96];
} json_error;

/* The deepest nesting of arrays and objects accepted. */
#define JSON_MAX_DEPTH 1000

/* Parses exactly one JSON value (surrounded by optional whitespace).
 * Returns NULL on error and fills *err (which may be NULL). */
json_value *json_parse(const char *text, size_t len, json_error *err);
void json_free(json_value *v);

/* The member named key (the last one, if a key repeats), or NULL. */
const json_value *json_get(const json_value *object, const char *key);
/* The i-th item of an array, or NULL. */
const json_value *json_at(const json_value *array, size_t i);
/* Follows a path like .users[0].name or ["odd key"][2]. "" or "." is the
 * value itself. NULL if any step is missing or the path is malformed. */
const json_value *json_query(const json_value *root, const char *path);

/* Serialises v. indent 0 gives compact output; otherwise each level is
 * indented by that many spaces. Returns a malloc'd string, or NULL if
 * out of memory. */
char *json_write(const json_value *v, int indent);

const char *json_type_name(json_type t);

#endif
