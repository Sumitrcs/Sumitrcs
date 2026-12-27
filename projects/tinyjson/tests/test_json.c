/* Unit tests for the tinyjson library. */
#include "tinyjson.h"

#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failures, checks;

#define CHECK(cond) do { checks++; if (!(cond)) { failures++; fprintf(stderr, "%s:%d: CHECK(%s) failed\n", __FILE__, __LINE__, #cond); } } while (0)

static json_value *parse(const char *s) { return json_parse(s, strlen(s), NULL); }

/* Parses s, writes it compactly, and compares with want. */
static void roundtrip(const char *s, const char *want) {
    json_value *v = parse(s);
    CHECK(v != NULL);
    if (!v) { fprintf(stderr, "  could not parse %s\n", s); return; }
    char *out = json_write(v, 0);
    CHECK(out && strcmp(out, want) == 0);
    if (out && strcmp(out, want)) fprintf(stderr, "  %s -> %s, wanted %s\n", s, out, want);
    free(out);
    json_free(v);
}

/* Expects a parse error at line:column whose message contains `msg`. */
static void error_at(const char *s, size_t line, size_t col, const char *msg) {
    json_error e;
    json_value *v = json_parse(s, strlen(s), &e);
    CHECK(v == NULL);
    json_free(v);
    int ok = e.line == line && e.column == col && strstr(e.message, msg) != NULL;
    CHECK(ok);
    if (!ok) fprintf(stderr, "  %s: got %zu:%zu '%s', wanted %zu:%zu '%s'\n", s, e.line, e.column, e.message, line, col, msg);
}

static void test_scalars(void) {
    json_value *v = parse(" true ");
    CHECK(v && v->type == JSON_BOOL && v->as.boolean == 1);
    json_free(v);
    v = parse("null");
    CHECK(v && v->type == JSON_NULL);
    json_free(v);
    v = parse("-12.5e2");
    CHECK(v && v->type == JSON_NUMBER && v->as.number == -1250.0);
    json_free(v);
    v = parse("\"h\\u00e9llo\"");
    CHECK(v && v->type == JSON_STRING && strcmp(v->as.string.chars, "h\xc3\xa9llo") == 0 && v->as.string.len == 6);
    json_free(v);
}

static void test_numbers(void) {
    roundtrip("0", "0");
    roundtrip("-0", "-0");
    roundtrip("3.0", "3");
    roundtrip("0.1", "0.1");
    roundtrip("1e2", "100");
    roundtrip("1E+2", "100");
    roundtrip("123456789012345678", "1.2345678901234568e+17");
    roundtrip("9007199254740993", "9007199254740992"); /* beyond 2^53: nearest double */
    roundtrip("0.30000000000000004", "0.30000000000000004");
    roundtrip("1e-400", "0"); /* underflows to zero, which is fine */
    roundtrip("[1.5,-2,3e-7]", "[1.5,-2,3e-07]");
    json_value *v = parse("2.2250738585072014e-308");
    CHECK(v && v->as.number == 2.2250738585072014e-308);
    json_free(v);
    error_at("01", 1, 2, "leading zeros");
    error_at("-", 1, 2, "expected a digit");
    error_at("1.", 1, 3, "after the decimal point");
    error_at(".5", 1, 1, "expected a value");
    error_at("1e", 1, 3, "exponent");
    error_at("+1", 1, 1, "expected a value");
    error_at("1e999", 1, 1, "too large");
    error_at("0x10", 1, 2, "unexpected 'x'");
    error_at("Infinity", 1, 1, "expected a value");
    error_at("NaN", 1, 1, "expected a value");
}

static void test_strings(void) {
    roundtrip("\"a\\\"b\\\\c\\/d\"", "\"a\\\"b\\\\c/d\"");
    roundtrip("\"\\b\\f\\n\\r\\t\"", "\"\\b\\f\\n\\r\\t\"");
    roundtrip("\"\\u0001\"", "\"\\u0001\"");
    roundtrip("\"\\uD83D\\uDE00\"", "\"\xf0\x9f\x98\x80\""); /* a surrogate pair becomes one emoji */
    roundtrip("\"\xe0\xa4\xa8\xe0\xa4\xae\xe0\xa4\xb8\xe0\xa5\x8d\xe0\xa4\xa4\xe0\xa5\x87\"", "\"\xe0\xa4\xa8\xe0\xa4\xae\xe0\xa4\xb8\xe0\xa5\x8d\xe0\xa4\xa4\xe0\xa5\x87\""); /* Hindi stays UTF-8 */
    json_value *v = parse("\"a\\u0000b\"");
    CHECK(v && v->as.string.len == 3 && v->as.string.chars[1] == '\0'); /* NUL inside a string keeps its length */
    char *out = json_write(v, 0);
    CHECK(out && strcmp(out, "\"a\\u0000b\"") == 0);
    free(out);
    json_free(v);
    error_at("\"abc", 1, 1, "unterminated string");
    error_at("\"a\nb\"", 1, 3, "control characters");
    error_at("\"\\x\"", 1, 2, "invalid escape");
    error_at("\"\\u12\"", 1, 2, "four hex digits");
    error_at("\"\\uD800\"", 1, 2, "unpaired high surrogate");
    error_at("\"\\uDC00\"", 1, 2, "unpaired low surrogate");
    error_at("\"\\uD800\\u0041\"", 1, 2, "must be followed by a low surrogate");
    error_at("\"\xc0\xaf\"", 1, 2, "invalid UTF-8");     /* overlong "/" */
    error_at("\"\xed\xa0\x80\"", 1, 2, "invalid UTF-8");  /* an encoded surrogate */
    error_at("\"\xf4\x90\x80\x80\"", 1, 2, "invalid UTF-8"); /* above U+10FFFF */
    error_at("\"ab\xe2\x82\"", 1, 4, "invalid UTF-8");   /* truncated */
}

static void test_structures(void) {
    roundtrip(" { \"a\" : [ 1 , 2 , { } , [ ] ] , \"b\" : null } ", "{\"a\":[1,2,{},[]],\"b\":null}");
    roundtrip("[]", "[]");
    roundtrip("{\"k\":1,\"k\":2}", "{\"k\":1,\"k\":2}"); /* duplicates are kept, in order */
    json_value *v = parse("{\"k\":1,\"k\":2}");
    CHECK(json_get(v, "k")->as.number == 2); /* ...and lookup gives the last */
    json_free(v);

    error_at("[1,2", 1, 1, "unclosed '['");
    error_at("[1 2]", 1, 4, "expected ',' or ']'");
    error_at("[1,]", 1, 4, "expected a value");
    error_at("{\"a\":1,}", 1, 8, "quoted\" key");
    error_at("{a:1}", 1, 2, "quoted\" key");
    error_at("{\"a\" 1}", 1, 6, "expected ':'");
    error_at("{\"a\":1", 1, 1, "unclosed '{'");
    error_at("{\n  \"a\": 1\n  \"b\": 2\n}", 3, 3, "expected ',' or '}'");
    error_at("[1] [2]", 1, 5, "unexpected '['");
    error_at("", 1, 1, "found the end of the input");
    error_at("   ", 1, 4, "found the end of the input");
    error_at("\xef\xbb\xbf{}", 1, 1, "byte 0xEF"); /* a byte-order mark isn't JSON */
    error_at("[tru]", 1, 2, "expected 'true'");
    error_at("// c\n1", 1, 1, "expected a value");
    error_at("[\f1]", 1, 2, "byte 0x0C"); /* form feed isn't JSON whitespace */
}

static void test_depth(void) {
    char deep[2 * JSON_MAX_DEPTH + 3];
    memset(deep, '[', JSON_MAX_DEPTH);
    memset(deep + JSON_MAX_DEPTH, ']', JSON_MAX_DEPTH);
    deep[2 * JSON_MAX_DEPTH] = '\0';
    json_value *v = parse(deep);
    CHECK(v != NULL); /* exactly the limit is fine */
    json_free(v);
    char deeper[2 * JSON_MAX_DEPTH + 3];
    memset(deeper, '[', JSON_MAX_DEPTH + 1);
    memset(deeper + JSON_MAX_DEPTH + 1, ']', JSON_MAX_DEPTH + 1);
    deeper[2 * JSON_MAX_DEPTH + 2] = '\0';
    json_error e;
    v = json_parse(deeper, strlen(deeper), &e);
    CHECK(v == NULL && strstr(e.message, "nested more than 1000"));
}

static void test_lookup(void) {
    json_value *doc = parse("{\"users\":[{\"name\":\"Asha\",\"tags\":[\"admin\"]},{\"name\":\"Ravi\"}],"
                            "\"odd key\":{\"a.b\":7},\"n\":0}");
    CHECK(doc != NULL);
    CHECK(strcmp(json_query(doc, ".users[0].name")->as.string.chars, "Asha") == 0);
    CHECK(strcmp(json_query(doc, "users[1].name")->as.string.chars, "Ravi") == 0);
    CHECK(strcmp(json_query(doc, ".users[0].tags[0]")->as.string.chars, "admin") == 0);
    CHECK(json_query(doc, "[\"odd key\"][\"a.b\"]")->as.number == 7);
    CHECK(json_query(doc, ".") == doc && json_query(doc, "") == doc);
    CHECK(json_query(doc, ".users[2]") == NULL);
    CHECK(json_query(doc, ".users.name") == NULL);
    CHECK(json_query(doc, ".n.x") == NULL);
    CHECK(json_query(doc, ".users[x]") == NULL);
    CHECK(json_query(doc, ".users[0") == NULL);
    CHECK(json_query(doc, ".users[99999999999999999999999]") == NULL);
    CHECK(json_query(doc, "[\"unclosed") == NULL);
    CHECK(json_get(doc, "missing") == NULL && json_at(doc, 0) == NULL);
    CHECK(json_get(json_query(doc, ".users"), "x") == NULL);
    CHECK(strcmp(json_type_name(json_query(doc, ".users")->type), "array") == 0);
    json_free(doc);
}

static void test_pretty(void) {
    json_value *v = parse("{\"a\":[1,{\"b\":true}],\"c\":{},\"d\":[]}");
    char *out = json_write(v, 2);
    const char *want =
        "{\n"
        "  \"a\": [\n"
        "    1,\n"
        "    {\n"
        "      \"b\": true\n"
        "    }\n"
        "  ],\n"
        "  \"c\": {},\n"
        "  \"d\": []\n"
        "}";
    CHECK(out && strcmp(out, want) == 0);
    free(out);
    json_free(v);
    json_value nan = {.type = JSON_NUMBER, .as.number = NAN};
    out = json_write(&nan, 0);
    CHECK(out && strcmp(out, "null") == 0);
    free(out);
}

/* Random documents: writing then re-parsing must give the same text. */
static unsigned long long seed = 12345;
static unsigned rnd(unsigned n) {
    seed = seed * 6364136223846793005ULL + 1442695040888963407ULL;
    return (unsigned)(seed >> 33) % n;
}

static void random_json(char *buf, size_t *len, size_t cap, int depth) {
    const char *atoms[] = {"0", "-1.25e-3", "1e300", "true", "false", "null", "\"\"", "\"a\\nb\"", "\"\\ud83d\\ude00\"", "\"\\u0000\"", "12345678901234567890"};
#define PUT(text) do { const char *t_ = (text); size_t n_ = strlen(t_); if (*len + n_ < cap) { memcpy(buf + *len, t_, n_); *len += n_; } } while (0)
    unsigned kind = depth > 6 ? 0 : rnd(4);
    if (kind == 0 || kind == 1) {
        PUT(atoms[rnd(sizeof atoms / sizeof atoms[0])]);
    } else if (kind == 2) {
        PUT("[");
        unsigned n = rnd(4);
        for (unsigned i = 0; i < n; i++) {
            if (i) PUT(",");
            random_json(buf, len, cap, depth + 1);
        }
        PUT("]");
    } else {
        PUT("{");
        unsigned n = rnd(4);
        for (unsigned i = 0; i < n; i++) {
            if (i) PUT(",");
            PUT(i % 2 ? "\"k\":" : "\"key \\\"q\\\"\":");
            random_json(buf, len, cap, depth + 1);
        }
        PUT("}");
    }
#undef PUT
}

static void test_random_roundtrips(void) {
    static char buf[1 << 16];
    for (int i = 0; i < 2000; i++) {
        size_t len = 0;
        random_json(buf, &len, sizeof buf, 0);
        json_value *a = json_parse(buf, len, NULL);
        CHECK(a != NULL);
        if (!a) { fprintf(stderr, "  %.*s\n", (int)len, buf); continue; }
        char *s1 = json_write(a, 0), *pretty = json_write(a, 3);
        json_value *b = json_parse(s1, strlen(s1), NULL), *c = json_parse(pretty, strlen(pretty), NULL);
        char *s2 = json_write(b, 0), *s3 = json_write(c, 0);
        CHECK(s2 && s3 && strcmp(s1, s2) == 0 && strcmp(s1, s3) == 0);
        free(s1); free(s2); free(s3); free(pretty);
        json_free(a); json_free(b); json_free(c);
    }
}

/* Every prefix of a valid document must fail cleanly (no crash, no leak). */
static void test_truncation(void) {
    const char *doc = "{\"a\":[1,-2.5e3,\"x\\u00e9\\ud83d\\ude00\",true,null,{\"b\":false}]}";
    size_t n = strlen(doc);
    for (size_t i = 0; i < n; i++) {
        json_error e;
        json_value *v = json_parse(doc, i, &e);
        CHECK(v == NULL && e.message[0] != '\0' && e.offset <= i);
    }
    json_value *v = json_parse(doc, n, NULL);
    CHECK(v != NULL);
    json_free(v);
}

int main(void) {
    test_scalars();
    test_numbers();
    test_strings();
    test_structures();
    test_depth();
    test_lookup();
    test_pretty();
    test_random_roundtrips();
    test_truncation();
    printf("%d checks, %d failed\n", checks, failures);
    return failures != 0;
}
