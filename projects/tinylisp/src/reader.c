/*
 * The reader turns text into objects. Lisp code is written as the data
 * structure it is: "(+ 1 (* 2 3))" reads as a list whose first element is
 * the symbol +, then the number 1, then another list. There's no separate
 * syntax tree: eval works on these lists directly.
 */
#include "lisp.h"

#include <ctype.h>
#include <errno.h>
#include <stdlib.h>
#include <string.h>

static void skip_space(Reader *r) {
    for (;;) {
        char c = r->text[r->pos];
        if (c == '\n') {
            r->line++;
            r->pos++;
        } else if (isspace((unsigned char)c)) {
            r->pos++;
        } else if (c == ';') { /* a comment runs to the end of the line */
            while (r->text[r->pos] && r->text[r->pos] != '\n') r->pos++;
        } else {
            return;
        }
    }
}

static int is_delimiter(char c) {
    return c == '\0' || isspace((unsigned char)c) || c == '(' || c == ')' || c == '"' || c == ';' || c == '\'';
}

static Obj *read_any(Reader *r);

static Obj *read_list(Reader *r) {
    int start_line = r->line;
    Obj *head = NIL, *tail = NIL, *item = NIL;
    ROOT(head);
    ROOT(tail);
    ROOT(item);
    for (;;) {
        skip_space(r);
        char c = r->text[r->pos];
        if (c == '\0') lisp_error("line %d: unclosed '(' (missing ')')", start_line);
        if (c == ')') {
            r->pos++;
            break;
        }
        if (c == '.' && is_delimiter(r->text[r->pos + 1])) { /* a dotted pair: (a . b) */
            if (head == NIL) lisp_error("line %d: nothing before '.'", r->line);
            r->pos++;
            item = read_any(r);
            CDR(tail) = item;
            skip_space(r);
            if (r->text[r->pos] != ')') lisp_error("line %d: expected ')' after the dotted pair", r->line);
            r->pos++;
            break;
        }
        item = read_any(r);
        Obj *cell = make_pair(item, NIL);
        if (head == NIL) head = cell;
        else CDR(tail) = cell;
        tail = cell;
    }
    UNROOT(3);
    return head;
}

static Obj *read_string(Reader *r) {
    int start_line = r->line;
    r->pos++; /* opening quote */
    size_t cap = 16, len = 0;
    char *buf = malloc(cap);
    if (!buf) exit(1);
    for (;;) {
        char c = r->text[r->pos++];
        if (c == '\0') {
            free(buf);
            lisp_error("line %d: unclosed string", start_line);
        }
        if (c == '"') break;
        if (c == '\\') {
            char e = r->text[r->pos++];
            c = e == 'n' ? '\n' : e == 't' ? '\t' : e;
            if (e == '\0') {
                free(buf);
                lisp_error("line %d: unclosed string", start_line);
            }
        }
        if (c == '\n') r->line++;
        if (len + 1 >= cap) {
            char *bigger = realloc(buf, cap *= 2);
            if (!bigger) exit(1);
            buf = bigger;
        }
        buf[len++] = c;
    }
    Obj *s = make_str(buf, len);
    free(buf);
    return s;
}

static Obj *read_atom(Reader *r) {
    size_t start = r->pos;
    while (!is_delimiter(r->text[r->pos])) r->pos++;
    size_t len = r->pos - start;
    char tok[256];
    if (len >= sizeof tok) lisp_error("line %d: token too long", r->line);
    memcpy(tok, r->text + start, len);
    tok[len] = '\0';

    if (strcmp(tok, "#t") == 0) return TRUE;
    if (strcmp(tok, "#f") == 0) return FALSE;
    /* A number: an optional sign, then digits only. */
    const char *digits = (tok[0] == '-' || tok[0] == '+') && tok[1] ? tok + 1 : tok;
    if (*digits && strspn(digits, "0123456789") == strlen(digits)) {
        errno = 0;
        long long n = strtoll(tok, NULL, 10);
        if (errno == ERANGE) lisp_error("line %d: number too big: %s", r->line, tok);
        return make_int(n);
    }
    if (tok[0] == '#') lisp_error("line %d: unknown syntax %s", r->line, tok);
    return intern(tok);
}

static Obj *read_any(Reader *r) {
    skip_space(r);
    char c = r->text[r->pos];
    if (c == '\0') lisp_error("line %d: unexpected end of input", r->line);
    if (c == ')') lisp_error("line %d: unexpected ')'", r->line);
    if (c == '(') {
        r->pos++;
        return read_list(r);
    }
    if (c == '"') return read_string(r);
    if (c == '\'') { /* 'x is short for (quote x) */
        r->pos++;
        Obj *quote = intern("quote"); /* symbols are never collected */
        Obj *quoted = read_any(r);
        Obj *rest = make_pair(quoted, NIL);
        return make_pair(quote, rest); /* make_pair keeps its arguments alive */
    }
    return read_atom(r);
}

int read_expr(Reader *r, Obj **out) {
    skip_space(r);
    if (r->text[r->pos] == '\0') return 0;
    *out = read_any(r);
    return 1;
}
