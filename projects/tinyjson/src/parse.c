/* The parser: a recursive-descent reader that follows RFC 8259 exactly.
 *
 * JSON's grammar is small enough that each kind of value gets one function,
 * and the first character decides which to call:
 *
 *   {  object     [  array     "  string     t f n  literal     - 0-9  number
 */
#include "tinyjson.h"

#include <errno.h>
#include <math.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
    const char *text;
    size_t len;
    size_t pos;
    int depth;
    json_error *err;
    int failed;
} parser;

static void fail(parser *p, size_t at, const char *fmt, ...) {
    if (p->failed) return; /* keep the first error: it's the real one */
    p->failed = 1;
    if (!p->err) return;
    p->err->offset = at;
    p->err->line = 1;
    p->err->column = 1;
    for (size_t i = 0; i < at && i < p->len; i++) {
        if (p->text[i] == '\n') {
            p->err->line++;
            p->err->column = 1;
        } else {
            p->err->column++;
        }
    }
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(p->err->message, sizeof p->err->message, fmt, ap);
    va_end(ap);
}

static int peek(const parser *p) { return p->pos < p->len ? (unsigned char)p->text[p->pos] : -1; }

/* JSON allows exactly four whitespace characters. */
static void skip_ws(parser *p) {
    while (p->pos < p->len) {
        char c = p->text[p->pos];
        if (c != ' ' && c != '\t' && c != '\n' && c != '\r') break;
        p->pos++;
    }
}

/* Describes the character at pos for an error message. */
static const char *describe(const parser *p, char *buf, size_t size) {
    int c = peek(p);
    if (c < 0) return "the end of the input";
    if (c >= 0x20 && c < 0x7f) snprintf(buf, size, "'%c'", c);
    else snprintf(buf, size, "byte 0x%02X", c);
    return buf;
}

static json_value *new_value(parser *p, json_type type) {
    json_value *v = calloc(1, sizeof *v);
    if (!v) fail(p, p->pos, "out of memory");
    else v->type = type;
    return v;
}

static json_value *parse_value(parser *p);

/* ---- literals and numbers ------------------------------------------------ */

static json_value *parse_literal(parser *p, const char *word, json_type type, int boolean) {
    size_t n = strlen(word);
    if (p->len - p->pos < n || memcmp(p->text + p->pos, word, n) != 0) {
        fail(p, p->pos, "invalid literal (expected '%s')", word);
        return NULL;
    }
    p->pos += n;
    json_value *v = new_value(p, type);
    if (v) v->as.boolean = boolean;
    return v;
}

static int is_digit(int c) { return c >= '0' && c <= '9'; }

/* number = [ "-" ] ( "0" / 1-9 *DIGIT ) [ "." 1*DIGIT ] [ ("e"/"E") ["+"/"-"] 1*DIGIT ]
 * The grammar is checked by hand first: strtod would happily accept
 * things JSON forbids, like "0x1F", "+1", ".5", "1." or "Infinity". */
static json_value *parse_number(parser *p) {
    size_t start = p->pos;
    if (peek(p) == '-') p->pos++;
    if (peek(p) == '0') {
        p->pos++;
        if (is_digit(peek(p))) {
            fail(p, p->pos, "numbers can't have leading zeros");
            return NULL;
        }
    } else if (is_digit(peek(p))) {
        while (is_digit(peek(p))) p->pos++;
    } else {
        fail(p, p->pos, "expected a digit");
        return NULL;
    }
    if (peek(p) == '.') {
        p->pos++;
        if (!is_digit(peek(p))) {
            fail(p, p->pos, "expected a digit after the decimal point");
            return NULL;
        }
        while (is_digit(peek(p))) p->pos++;
    }
    if (peek(p) == 'e' || peek(p) == 'E') {
        p->pos++;
        if (peek(p) == '+' || peek(p) == '-') p->pos++;
        if (!is_digit(peek(p))) {
            fail(p, p->pos, "expected a digit in the exponent");
            return NULL;
        }
        while (is_digit(peek(p))) p->pos++;
    }
    /* The input isn't NUL-terminated, so copy the number out for strtod. */
    size_t n = p->pos - start;
    char small[64];
    char *buf = n < sizeof small ? small : malloc(n + 1);
    if (!buf) {
        fail(p, start, "out of memory");
        return NULL;
    }
    memcpy(buf, p->text + start, n);
    buf[n] = '\0';
    errno = 0;
    double d = strtod(buf, NULL);
    if (buf != small) free(buf);
    if (errno == ERANGE && isinf(d)) {
        fail(p, start, "number is too large");
        return NULL;
    }
    /* A tiny number that underflows to 0 is fine: that's the nearest double. */
    json_value *v = new_value(p, JSON_NUMBER);
    if (v) v->as.number = d;
    return v;
}

/* ---- strings --------------------------------------------------------------- */

typedef struct {
    char *data;
    size_t len, cap;
} strbuf;

static int sb_put(strbuf *sb, const char *s, size_t n) {
    if (sb->len + n + 1 > sb->cap) {
        size_t cap = sb->cap ? sb->cap * 2 : 32;
        while (cap < sb->len + n + 1) cap *= 2;
        char *bigger = realloc(sb->data, cap);
        if (!bigger) return 0;
        sb->data = bigger;
        sb->cap = cap;
    }
    memcpy(sb->data + sb->len, s, n);
    sb->len += n;
    sb->data[sb->len] = '\0';
    return 1;
}

/* Writes code point cp as UTF-8 into out; returns the number of bytes. */
static size_t utf8_encode(uint32_t cp, char *out) {
    if (cp < 0x80) {
        out[0] = (char)cp;
        return 1;
    }
    if (cp < 0x800) {
        out[0] = (char)(0xC0 | (cp >> 6));
        out[1] = (char)(0x80 | (cp & 0x3F));
        return 2;
    }
    if (cp < 0x10000) {
        out[0] = (char)(0xE0 | (cp >> 12));
        out[1] = (char)(0x80 | ((cp >> 6) & 0x3F));
        out[2] = (char)(0x80 | (cp & 0x3F));
        return 3;
    }
    out[0] = (char)(0xF0 | (cp >> 18));
    out[1] = (char)(0x80 | ((cp >> 12) & 0x3F));
    out[2] = (char)(0x80 | ((cp >> 6) & 0x3F));
    out[3] = (char)(0x80 | (cp & 0x3F));
    return 4;
}

/* The length of the valid UTF-8 sequence at s (at most n bytes), or 0.
 * Rejects overlong forms, UTF-16 surrogates and anything above U+10FFFF. */
static size_t utf8_valid(const unsigned char *s, size_t n) {
    unsigned char c = s[0];
    if (c < 0x80) return 1;
    size_t need;
    uint32_t cp, min;
    if (c >= 0xC2 && c <= 0xDF) { need = 2; cp = c & 0x1F; min = 0x80; }
    else if (c >= 0xE0 && c <= 0xEF) { need = 3; cp = c & 0x0F; min = 0x800; }
    else if (c >= 0xF0 && c <= 0xF4) { need = 4; cp = c & 0x07; min = 0x10000; }
    else return 0;
    if (n < need) return 0;
    for (size_t i = 1; i < need; i++) {
        if ((s[i] & 0xC0) != 0x80) return 0;
        cp = (cp << 6) | (s[i] & 0x3F);
    }
    if (cp < min || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF)) return 0;
    return need;
}

static int hex4(parser *p, uint32_t *out) {
    if (p->len - p->pos < 4) return 0;
    uint32_t v = 0;
    for (size_t i = 0; i < 4; i++) {
        char c = p->text[p->pos + i];
        v <<= 4;
        if (c >= '0' && c <= '9') v |= (uint32_t)(c - '0');
        else if (c >= 'a' && c <= 'f') v |= (uint32_t)(c - 'a' + 10);
        else if (c >= 'A' && c <= 'F') v |= (uint32_t)(c - 'A' + 10);
        else return 0;
    }
    p->pos += 4;
    *out = v;
    return 1;
}

/* Reads a string starting at the opening quote. On success the decoded
 * UTF-8 (NUL-terminated, malloc'd) is in *out and its length in *out_len. */
static int parse_string_raw(parser *p, char **out, size_t *out_len) {
    size_t start = p->pos++; /* the opening quote */
    strbuf sb = {0};
    if (!sb_put(&sb, "", 0)) goto oom;
    for (;;) {
        if (p->pos >= p->len) {
            fail(p, start, "unterminated string");
            goto error;
        }
        unsigned char c = (unsigned char)p->text[p->pos];
        if (c == '"') {
            p->pos++;
            *out = sb.data;
            *out_len = sb.len;
            return 1;
        }
        if (c < 0x20) {
            fail(p, p->pos, "control characters must be escaped in strings (byte 0x%02X)", c);
            goto error;
        }
        if (c != '\\') {
            /* Copy a run of ordinary characters at once, checking UTF-8. */
            size_t run = p->pos;
            while (run < p->len) {
                unsigned char d = (unsigned char)p->text[run];
                if (d == '"' || d == '\\' || d < 0x20) break;
                size_t n = utf8_valid((const unsigned char *)p->text + run, p->len - run);
                if (!n) {
                    fail(p, run, "invalid UTF-8 in string");
                    goto error;
                }
                run += n;
            }
            if (!sb_put(&sb, p->text + p->pos, run - p->pos)) goto oom;
            p->pos = run;
            continue;
        }
        p->pos++; /* the backslash */
        if (p->pos >= p->len) {
            fail(p, start, "unterminated string");
            goto error;
        }
        char e = p->text[p->pos++];
        const char *simple = NULL;
        switch (e) {
        case '"': simple = "\""; break;
        case '\\': simple = "\\"; break;
        case '/': simple = "/"; break;
        case 'b': simple = "\b"; break;
        case 'f': simple = "\f"; break;
        case 'n': simple = "\n"; break;
        case 'r': simple = "\r"; break;
        case 't': simple = "\t"; break;
        case 'u': break;
        default:
            fail(p, p->pos - 2, "invalid escape '\\%c'", e >= 0x20 && e < 0x7f ? e : '?');
            goto error;
        }
        if (simple) {
            if (!sb_put(&sb, simple, 1)) goto oom;
            continue;
        }
        /* \uXXXX. Characters above U+FFFF come as a surrogate pair:
         * \uD83D\uDE00 is one emoji. A lone half isn't a character. */
        uint32_t cp;
        size_t esc = p->pos - 2;
        if (!hex4(p, &cp)) {
            fail(p, esc, "\\u must be followed by four hex digits");
            goto error;
        }
        if (cp >= 0xDC00 && cp <= 0xDFFF) {
            fail(p, esc, "unpaired low surrogate \\u%04X", (unsigned)cp);
            goto error;
        }
        if (cp >= 0xD800 && cp <= 0xDBFF) {
            uint32_t low;
            if (p->len - p->pos < 2 || p->text[p->pos] != '\\' || p->text[p->pos + 1] != 'u') {
                fail(p, esc, "unpaired high surrogate \\u%04X", (unsigned)cp);
                goto error;
            }
            p->pos += 2;
            if (!hex4(p, &low)) {
                fail(p, p->pos - 2, "\\u must be followed by four hex digits");
                goto error;
            }
            if (low < 0xDC00 || low > 0xDFFF) {
                fail(p, esc, "high surrogate \\u%04X must be followed by a low surrogate", (unsigned)cp);
                goto error;
            }
            cp = 0x10000 + ((cp - 0xD800) << 10) + (low - 0xDC00);
        }
        char utf8[4];
        if (!sb_put(&sb, utf8, utf8_encode(cp, utf8))) goto oom;
    }
oom:
    fail(p, p->pos, "out of memory");
error:
    free(sb.data);
    return 0;
}

static json_value *parse_string(parser *p) {
    char *s;
    size_t n;
    if (!parse_string_raw(p, &s, &n)) return NULL;
    json_value *v = new_value(p, JSON_STRING);
    if (!v) {
        free(s);
        return NULL;
    }
    v->as.string.chars = s;
    v->as.string.len = n;
    return v;
}

/* ---- arrays and objects ---------------------------------------------------- */

static int enter(parser *p) {
    if (++p->depth > JSON_MAX_DEPTH) {
        fail(p, p->pos, "nested more than %d levels deep", JSON_MAX_DEPTH);
        return 0;
    }
    return 1;
}

static json_value *parse_array(parser *p) {
    size_t open = p->pos++;
    if (!enter(p)) return NULL;
    json_value *arr = new_value(p, JSON_ARRAY);
    if (!arr) return NULL;
    size_t cap = 0;
    skip_ws(p);
    if (peek(p) == ']') {
        p->pos++;
        p->depth--;
        return arr;
    }
    for (;;) {
        skip_ws(p);
        json_value *item = parse_value(p);
        if (!item) goto error;
        if (arr->as.array.len == cap) {
            cap = cap ? cap * 2 : 4;
            json_value **bigger = realloc(arr->as.array.items, cap * sizeof *bigger);
            if (!bigger) {
                json_free(item);
                fail(p, p->pos, "out of memory");
                goto error;
            }
            arr->as.array.items = bigger;
        }
        arr->as.array.items[arr->as.array.len++] = item;
        skip_ws(p);
        int c = peek(p);
        if (c == ',') {
            p->pos++;
            continue;
        }
        if (c == ']') {
            p->pos++;
            p->depth--;
            return arr;
        }
        char buf[16];
        if (c < 0) fail(p, open, "unclosed '[' (expected ',' or ']')");
        else fail(p, p->pos, "expected ',' or ']' in array, found %s", describe(p, buf, sizeof buf));
        goto error;
    }
error:
    json_free(arr);
    return NULL;
}

static json_value *parse_object(parser *p) {
    size_t open = p->pos++;
    if (!enter(p)) return NULL;
    json_value *obj = new_value(p, JSON_OBJECT);
    if (!obj) return NULL;
    size_t cap = 0;
    char buf[16];
    skip_ws(p);
    if (peek(p) == '}') {
        p->pos++;
        p->depth--;
        return obj;
    }
    for (;;) {
        skip_ws(p);
        if (peek(p) != '"') {
            if (peek(p) < 0) fail(p, open, "unclosed '{'");
            else fail(p, p->pos, "expected a \"quoted\" key, found %s", describe(p, buf, sizeof buf));
            goto error;
        }
        json_member m = {0};
        if (!parse_string_raw(p, &m.key, &m.key_len)) goto error;
        skip_ws(p);
        if (peek(p) != ':') {
            free(m.key);
            fail(p, p->pos, "expected ':' after the key, found %s", describe(p, buf, sizeof buf));
            goto error;
        }
        p->pos++;
        skip_ws(p);
        m.value = parse_value(p);
        if (!m.value) {
            free(m.key);
            goto error;
        }
        if (obj->as.object.len == cap) {
            cap = cap ? cap * 2 : 4;
            json_member *bigger = realloc(obj->as.object.members, cap * sizeof *bigger);
            if (!bigger) {
                free(m.key);
                json_free(m.value);
                fail(p, p->pos, "out of memory");
                goto error;
            }
            obj->as.object.members = bigger;
        }
        obj->as.object.members[obj->as.object.len++] = m;
        skip_ws(p);
        int c = peek(p);
        if (c == ',') {
            p->pos++;
            continue;
        }
        if (c == '}') {
            p->pos++;
            p->depth--;
            return obj;
        }
        if (c < 0) fail(p, open, "unclosed '{' (expected ',' or '}')");
        else fail(p, p->pos, "expected ',' or '}' in object, found %s", describe(p, buf, sizeof buf));
        goto error;
    }
error:
    json_free(obj);
    return NULL;
}

static json_value *parse_value(parser *p) {
    char buf[16];
    switch (peek(p)) {
    case '{': return parse_object(p);
    case '[': return parse_array(p);
    case '"': return parse_string(p);
    case 't': return parse_literal(p, "true", JSON_BOOL, 1);
    case 'f': return parse_literal(p, "false", JSON_BOOL, 0);
    case 'n': return parse_literal(p, "null", JSON_NULL, 0);
    case '-':
    case '0': case '1': case '2': case '3': case '4':
    case '5': case '6': case '7': case '8': case '9':
        return parse_number(p);
    default:
        fail(p, p->pos, "expected a value, found %s", describe(p, buf, sizeof buf));
        return NULL;
    }
}

json_value *json_parse(const char *text, size_t len, json_error *err) {
    parser p = {text, len, 0, 0, err, 0};
    if (err) memset(err, 0, sizeof *err);
    skip_ws(&p);
    json_value *v = parse_value(&p);
    if (!v) return NULL;
    skip_ws(&p);
    if (p.pos != len) {
        char buf[16];
        fail(&p, p.pos, "unexpected %s after the value", describe(&p, buf, sizeof buf));
        json_free(v);
        return NULL;
    }
    return v;
}

void json_free(json_value *v) {
    if (!v) return;
    switch (v->type) {
    case JSON_STRING: free(v->as.string.chars); break;
    case JSON_ARRAY:
        for (size_t i = 0; i < v->as.array.len; i++) json_free(v->as.array.items[i]);
        free(v->as.array.items);
        break;
    case JSON_OBJECT:
        for (size_t i = 0; i < v->as.object.len; i++) {
            free(v->as.object.members[i].key);
            json_free(v->as.object.members[i].value);
        }
        free(v->as.object.members);
        break;
    default: break;
    }
    free(v);
}
