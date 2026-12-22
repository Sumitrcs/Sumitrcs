/*
 * Memory: allocation, symbols, environments, and a mark-and-sweep
 * garbage collector.
 *
 * Every object is put on one linked list when it is allocated. To collect
 * garbage:
 *
 *   1. mark: starting from the roots (the global environment, the symbol
 *      table, and the C variables registered with ROOT), follow every
 *      pointer and mark each object reached;
 *   2. sweep: walk the list of all objects and free the unmarked ones.
 *      Nothing can reach them any more, so nobody will notice.
 */
#include "lisp.h"

#include <stdlib.h>
#include <string.h>

static Obj nil_obj = {.type = T_NIL};
static Obj true_obj = {.type = T_BOOL, .boolean = 1};
static Obj false_obj = {.type = T_BOOL, .boolean = 0};
static Obj void_obj = {.type = T_VOID};
Obj *const NIL = &nil_obj;
Obj *const TRUE = &true_obj;
Obj *const FALSE = &false_obj;
Obj *const VOID = &void_obj;

Obj **gc_roots[MAX_ROOTS];
int gc_nroots;
int gc_stress;
Obj *global_env;

static Obj *all_objects;
static Obj *symbols = NULL;  /* a list of every symbol, so "foo" is always the same object */
static size_t live, allocated_since_gc, threshold = 10000;

void gc_root_push(Obj **p) {
    if (gc_nroots == MAX_ROOTS) lisp_error("too many nested calls");
    gc_roots[gc_nroots++] = p;
}

static Obj *alloc(Type type) {
    if (gc_stress || allocated_since_gc >= threshold) gc_collect();
    Obj *o = calloc(1, sizeof *o);
    if (!o) {
        fprintf(stderr, "tinylisp: out of memory\n");
        exit(1);
    }
    o->type = type;
    o->next = all_objects;
    all_objects = o;
    live++;
    allocated_since_gc++;
    return o;
}

Obj *make_int(long long n) {
    Obj *o = alloc(T_INT);
    o->integer = n;
    return o;
}

Obj *make_str(const char *s, size_t len) {
    Obj *o = alloc(T_STR);
    o->str.chars = malloc(len + 1);
    if (!o->str.chars) exit(1);
    memcpy(o->str.chars, s, len);
    o->str.chars[len] = '\0';
    o->str.len = len;
    return o;
}

Obj *make_pair(Obj *car, Obj *cdr) {
    /* alloc() may collect garbage, so car and cdr must survive it. */
    ROOT(car);
    ROOT(cdr);
    Obj *o = alloc(T_PAIR);
    UNROOT(2);
    o->pair.car = car;
    o->pair.cdr = cdr;
    return o;
}

Obj *make_closure(Obj *params, Obj *body, Obj *env) {
    ROOT(params);
    ROOT(body);
    ROOT(env);
    Obj *o = alloc(T_CLOSURE);
    UNROOT(3);
    o->closure.params = params;
    o->closure.body = body;
    o->closure.env = env;
    return o;
}

Obj *make_builtin(const char *name, BuiltinFn fn, int min_args, int max_args) {
    Obj *o = alloc(T_BUILTIN);
    o->builtin.name = name;
    o->builtin.fn = fn;
    o->builtin.min_args = min_args;
    o->builtin.max_args = max_args;
    return o;
}

Obj *intern(const char *name) {
    for (Obj *s = symbols ? symbols : NIL; s != NIL; s = CDR(s)) {
        if (strcmp(CAR(s)->sym.name, name) == 0) return CAR(s);
    }
    Obj *sym = alloc(T_SYM);
    sym->sym.name = strdup(name);
    if (!sym->sym.name) exit(1);
    ROOT(sym);
    symbols = make_pair(sym, symbols ? symbols : NIL);
    UNROOT(1);
    return sym;
}

/* ---- environments --------------------------------------------------------
 * An environment is a list of frames, innermost first. A frame is a list
 * of (symbol . value) pairs. Looking a name up walks the frames outwards,
 * which is exactly how lexical scope works. */

Obj *env_extend(Obj *params, Obj *args, Obj *env) {
    Obj *frame = NIL;
    ROOT(params);
    ROOT(args);
    ROOT(env);
    ROOT(frame);
    while (params->type == T_PAIR) {
        if (args->type != T_PAIR) lisp_error("too few arguments");
        Obj *binding = make_pair(CAR(params), CAR(args));
        frame = make_pair(binding, frame);
        params = CDR(params);
        args = CDR(args);
    }
    if (params->type == T_SYM) {             /* (lambda (a . rest) ...) or (lambda args ...) */
        Obj *binding = make_pair(params, args);
        frame = make_pair(binding, frame);
    } else if (args != NIL) {
        lisp_error("too many arguments");
    }
    Obj *result = make_pair(frame, env);
    UNROOT(4);
    return result;
}

Obj **env_lookup(Obj *env, Obj *sym) {
    for (; env != NIL; env = CDR(env)) {
        for (Obj *b = CAR(env); b != NIL; b = CDR(b)) {
            if (CAR(CAR(b)) == sym) return &CDR(CAR(b));
        }
    }
    return NULL;
}

void env_define(Obj *env, Obj *sym, Obj *value) {
    for (Obj *b = CAR(env); b != NIL; b = CDR(b)) {
        if (CAR(CAR(b)) == sym) {
            CDR(CAR(b)) = value;
            return;
        }
    }
    ROOT(env);
    Obj *binding = make_pair(sym, value);
    CAR(env) = make_pair(binding, CAR(env));
    UNROOT(1);
}

/* ---- the collector ---------------------------------------------------------- */

static void mark(Obj *o) {
    /* Follow the last pointer of each object in a loop instead of
     * recursing, so long lists don't overflow the C stack. */
    while (o && !o->marked) {
        o->marked = 1;
        switch (o->type) {
        case T_PAIR:
            mark(o->pair.car);
            o = o->pair.cdr;
            break;
        case T_CLOSURE:
            mark(o->closure.params);
            mark(o->closure.body);
            o = o->closure.env;
            break;
        default:
            return;
        }
    }
}

size_t gc_collect(void) {
    mark(symbols);
    mark(global_env);
    for (int i = 0; i < gc_nroots; i++) mark(*gc_roots[i]);
    Obj **p = &all_objects;
    while (*p) {
        Obj *o = *p;
        if (o->marked) {
            o->marked = 0;
            p = &o->next;
        } else {
            *p = o->next;
            if (o->type == T_STR) free(o->str.chars);
            if (o->type == T_SYM) free(o->sym.name);
            free(o);
            live--;
        }
    }
    allocated_since_gc = 0;
    /* Collect again when the heap has doubled: the cost of a collection
     * is then spread over as many allocations as there are live objects. */
    threshold = live < 5000 ? 10000 : live * 2;
    return live;
}

size_t gc_live(void) { return live; }

void gc_free_all(void) {
    symbols = NULL;
    global_env = NULL;
    gc_nroots = 0;
    gc_collect();
}
