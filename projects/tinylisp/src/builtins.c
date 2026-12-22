/* Primitive procedures, written in C. Everything else (map, filter,
 * append ...) is written in Lisp itself: see the prelude in main.c. */
#include "lisp.h"

#include <string.h>

int list_length(Obj *list) {
    int n = 0;
    for (; list->type == T_PAIR; list = CDR(list)) n++;
    return list == NIL ? n : -1;
}

static long long int_arg(Obj *o, const char *who) {
    if (o->type != T_INT) {
        lisp_error("%s: expected a number", who);
    }
    return o->integer;
}

static Obj *pair_arg(Obj *o, const char *who) {
    if (o->type != T_PAIR) lisp_error("%s: expected a pair, got %s", who, o == NIL ? "()" : "something else");
    return o;
}

#define ARG1 CAR(args)
#define ARG2 CAR(CDR(args))

/* ---- arithmetic: checked, so overflow is an error rather than nonsense ---- */

static Obj *b_add(Obj *args) {
    long long sum = 0;
    for (; args != NIL; args = CDR(args)) {
        if (__builtin_add_overflow(sum, int_arg(ARG1, "+"), &sum)) lisp_error("+: integer overflow");
    }
    return make_int(sum);
}

static Obj *b_mul(Obj *args) {
    long long product = 1;
    for (; args != NIL; args = CDR(args)) {
        if (__builtin_mul_overflow(product, int_arg(ARG1, "*"), &product)) lisp_error("*: integer overflow");
    }
    return make_int(product);
}

static Obj *b_sub(Obj *args) {
    long long n = int_arg(ARG1, "-");
    if (CDR(args) == NIL) {
        if (__builtin_sub_overflow(0, n, &n)) lisp_error("-: integer overflow");
        return make_int(n);
    }
    for (args = CDR(args); args != NIL; args = CDR(args)) {
        if (__builtin_sub_overflow(n, int_arg(ARG1, "-"), &n)) lisp_error("-: integer overflow");
    }
    return make_int(n);
}

static Obj *divide(Obj *args, const char *who, int remainder) {
    long long a = int_arg(ARG1, who), b = int_arg(ARG2, who);
    if (b == 0) lisp_error("%s: division by zero", who);
    if (a == (-9223372036854775807LL - 1) && b == -1) lisp_error("%s: integer overflow", who);
    return make_int(remainder ? a % b : a / b);
}

static Obj *b_quotient(Obj *args) { return divide(args, "quotient", 0); }
static Obj *b_remainder(Obj *args) { return divide(args, "remainder", 1); }

static Obj *compare(Obj *args, const char *who, int op) {
    for (; CDR(args) != NIL; args = CDR(args)) {
        long long a = int_arg(ARG1, who), b = int_arg(ARG2, who);
        int ok = op == 0 ? a == b : op == 1 ? a < b : op == 2 ? a > b : op == 3 ? a <= b : a >= b;
        if (!ok) return FALSE;
    }
    int_arg(ARG1, who);
    return TRUE;
}

static Obj *b_eq_num(Obj *args) { return compare(args, "=", 0); }
static Obj *b_lt(Obj *args) { return compare(args, "<", 1); }
static Obj *b_gt(Obj *args) { return compare(args, ">", 2); }
static Obj *b_le(Obj *args) { return compare(args, "<=", 3); }
static Obj *b_ge(Obj *args) { return compare(args, ">=", 4); }

/* ---- pairs and lists ---- */

static Obj *b_cons(Obj *args) { return make_pair(ARG1, ARG2); }
static Obj *b_car(Obj *args) { return CAR(pair_arg(ARG1, "car")); }
static Obj *b_cdr(Obj *args) { return CDR(pair_arg(ARG1, "cdr")); }
static Obj *b_list(Obj *args) { return args; } /* the arguments are already a fresh list */

static Obj *b_length(Obj *args) {
    int n = list_length(ARG1);
    if (n < 0) lisp_error("length: not a proper list");
    return make_int(n);
}

static Obj *b_set_car(Obj *args) {
    CAR(pair_arg(ARG1, "set-car!")) = ARG2;
    return VOID;
}

static Obj *b_set_cdr(Obj *args) {
    CDR(pair_arg(ARG1, "set-cdr!")) = ARG2;
    return VOID;
}

/* ---- predicates ---- */

static Obj *boolean(int b) { return b ? TRUE : FALSE; }
static Obj *b_nullp(Obj *args) { return boolean(ARG1 == NIL); }
static Obj *b_pairp(Obj *args) { return boolean(ARG1->type == T_PAIR); }
static Obj *b_numberp(Obj *args) { return boolean(ARG1->type == T_INT); }
static Obj *b_symbolp(Obj *args) { return boolean(ARG1->type == T_SYM); }
static Obj *b_stringp(Obj *args) { return boolean(ARG1->type == T_STR); }
static Obj *b_procedurep(Obj *args) { return boolean(ARG1->type == T_CLOSURE || ARG1->type == T_BUILTIN); }
static Obj *b_not(Obj *args) { return boolean(ARG1 == FALSE); }

static int eqv(Obj *a, Obj *b) {
    if (a == b) return 1;
    return a->type == T_INT && b->type == T_INT && a->integer == b->integer;
}

static Obj *b_eq(Obj *args) { return boolean(eqv(ARG1, ARG2)); }

static int equal(Obj *a, Obj *b) {
    while (a->type == T_PAIR && b->type == T_PAIR) {
        if (!equal(CAR(a), CAR(b))) return 0;
        a = CDR(a);
        b = CDR(b);
    }
    if (a->type == T_STR && b->type == T_STR) return a->str.len == b->str.len && memcmp(a->str.chars, b->str.chars, a->str.len) == 0;
    return eqv(a, b);
}

static Obj *b_equal(Obj *args) { return boolean(equal(ARG1, ARG2)); }

/* ---- output, errors and the rest ---- */

static Obj *b_display(Obj *args) {
    print_obj(stdout, ARG1, 0);
    return VOID;
}

static Obj *b_write(Obj *args) {
    print_obj(stdout, ARG1, 1);
    return VOID;
}

static Obj *b_newline(Obj *args) {
    (void)args;
    putchar('\n');
    return VOID;
}

static Obj *b_error(Obj *args) {
    if (ARG1->type == T_STR) lisp_error("%s", ARG1->str.chars);
    lisp_error("error");
}

static Obj *b_apply(Obj *args) {
    if (list_length(ARG2) < 0) lisp_error("apply: the last argument must be a list");
    return apply(ARG1, ARG2);
}

static Obj *b_gc(Obj *args) {
    (void)args;
    return make_int((long long)gc_collect());
}

void define_builtins(void) {
    static const struct {
        const char *name;
        BuiltinFn fn;
        int min, max; /* max -1: any number */
    } table[] = {
        {"+", b_add, 0, -1}, {"-", b_sub, 1, -1}, {"*", b_mul, 0, -1},
        {"quotient", b_quotient, 2, 2}, {"remainder", b_remainder, 2, 2},
        {"=", b_eq_num, 1, -1}, {"<", b_lt, 1, -1}, {">", b_gt, 1, -1}, {"<=", b_le, 1, -1}, {">=", b_ge, 1, -1},
        {"cons", b_cons, 2, 2}, {"car", b_car, 1, 1}, {"cdr", b_cdr, 1, 1}, {"list", b_list, 0, -1},
        {"length", b_length, 1, 1}, {"set-car!", b_set_car, 2, 2}, {"set-cdr!", b_set_cdr, 2, 2},
        {"null?", b_nullp, 1, 1}, {"pair?", b_pairp, 1, 1}, {"number?", b_numberp, 1, 1},
        {"symbol?", b_symbolp, 1, 1}, {"string?", b_stringp, 1, 1}, {"procedure?", b_procedurep, 1, 1},
        {"not", b_not, 1, 1}, {"eq?", b_eq, 2, 2}, {"equal?", b_equal, 2, 2},
        {"display", b_display, 1, 1}, {"write", b_write, 1, 1}, {"newline", b_newline, 0, 0},
        {"error", b_error, 1, 1}, {"apply", b_apply, 2, 2}, {"gc", b_gc, 0, 0},
    };
    for (size_t i = 0; i < sizeof table / sizeof table[0]; i++) {
        Obj *name = intern(table[i].name);
        ROOT(name);
        Obj *fn = make_builtin(table[i].name, table[i].fn, table[i].min, table[i].max);
        env_define(global_env, name, fn);
        UNROOT(1);
    }
}
