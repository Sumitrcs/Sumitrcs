/* Turning objects back into text: the opposite of the reader. */
#include "lisp.h"

#include <string.h>

static void print_string(FILE *f, Obj *s, int write_mode) {
    if (!write_mode) {
        fwrite(s->str.chars, 1, s->str.len, f);
        return;
    }
    fputc('"', f);
    for (size_t i = 0; i < s->str.len; i++) {
        char c = s->str.chars[i];
        if (c == '"' || c == '\\') fprintf(f, "\\%c", c);
        else if (c == '\n') fputs("\\n", f);
        else if (c == '\t') fputs("\\t", f);
        else fputc(c, f);
    }
    fputc('"', f);
}

void print_obj(FILE *f, Obj *o, int write_mode) {
    switch (o->type) {
    case T_NIL: fputs("()", f); break;
    case T_BOOL: fputs(o->boolean ? "#t" : "#f", f); break;
    case T_INT: fprintf(f, "%lld", o->integer); break;
    case T_SYM: fputs(o->sym.name, f); break;
    case T_STR: print_string(f, o, write_mode); break;
    case T_CLOSURE: fputs("#<procedure>", f); break;
    case T_BUILTIN: fprintf(f, "#<builtin %s>", o->builtin.name); break;
    case T_VOID: break;
    case T_PAIR:
        /* (quote x) prints back as 'x */
        if (CAR(o)->type == T_SYM && strcmp(CAR(o)->sym.name, "quote") == 0 && CDR(o)->type == T_PAIR &&
            CDR(CDR(o)) == NIL) {
            fputc('\'', f);
            print_obj(f, CAR(CDR(o)), write_mode);
            break;
        }
        fputc('(', f);
        for (;;) {
            print_obj(f, CAR(o), write_mode);
            o = CDR(o);
            if (o->type != T_PAIR) break;
            fputc(' ', f);
        }
        if (o != NIL) { /* an improper list: (1 2 . 3) */
            fputs(" . ", f);
            print_obj(f, o, write_mode);
        }
        fputc(')', f);
        break;
    }
}
