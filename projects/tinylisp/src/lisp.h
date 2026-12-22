/*
 * tinylisp: a small Scheme-like Lisp interpreter.
 *
 *   reader.c    text → objects ("(+ 1 2)" becomes a list of three objects)
 *   eval.c      evaluates objects: special forms, closures, tail calls
 *   builtins.c  primitive procedures written in C (+, car, display ...)
 *   gc.c        allocation, symbols, environments and the garbage collector
 *   printer.c   objects → text
 *   main.c      the REPL, files, and the standard library written in Lisp
 */
#ifndef TINYLISP_H
#define TINYLISP_H

#include <setjmp.h>
#include <stdio.h>

typedef enum { T_NIL, T_BOOL, T_INT, T_SYM, T_STR, T_PAIR, T_CLOSURE, T_BUILTIN, T_VOID } Type;

typedef struct Obj Obj;
typedef Obj *(*BuiltinFn)(Obj *args);

struct Obj {
    Type type;
    unsigned char marked;  /* used by the garbage collector */
    Obj *next;             /* every allocated object, in one list */
    union {
        int boolean;
        long long integer;
        struct { char *name; } sym;
        struct { char *chars; size_t len; } str;
        struct { Obj *car, *cdr; } pair;
        struct { Obj *params, *body, *env; } closure;
        struct { const char *name; BuiltinFn fn; int min_args, max_args; } builtin;
    };
};

/* Objects that exist once and are never collected. */
extern Obj *const NIL, *const TRUE, *const FALSE, *const VOID;

/* ---- gc.c ------------------------------------------------------------
 * Any C variable holding an object across a call that may allocate must
 * be registered as a root, or the collector may free the object while
 * it is still in use. ROOT stores the variable's address, so the root
 * follows the variable when it is reassigned. */
#define MAX_ROOTS 262144 /* about 20 per nested call, and calls nest 10,000 deep */
extern Obj **gc_roots[MAX_ROOTS];
extern int gc_nroots;
#define ROOT(v) (gc_root_push(&(v)))
#define UNROOT(n) (gc_nroots -= (n))
void gc_root_push(Obj **p);

Obj *make_int(long long n);
Obj *make_str(const char *s, size_t len);
Obj *make_pair(Obj *car, Obj *cdr);
Obj *make_closure(Obj *params, Obj *body, Obj *env);
Obj *make_builtin(const char *name, BuiltinFn fn, int min_args, int max_args);
Obj *intern(const char *name);
size_t gc_collect(void);           /* returns the number of live objects */
size_t gc_live(void);
void gc_free_all(void);
extern int gc_stress;              /* collect on every allocation (for testing) */

extern Obj *global_env;
Obj *env_extend(Obj *params, Obj *args, Obj *env);
Obj **env_lookup(Obj *env, Obj *sym);
void env_define(Obj *env, Obj *sym, Obj *value);

/* ---- errors: unwind to the REPL with a message ----------------------- */
extern jmp_buf *error_handler;
_Noreturn void lisp_error(const char *fmt, ...);

/* ---- reader.c ---------------------------------------------------------- */
typedef struct {
    const char *text;
    size_t pos;
    int line;
} Reader;
/* Reads one expression; returns 0 at the end of the input. */
int read_expr(Reader *r, Obj **out);

/* ---- printer.c --------------------------------------------------------- */
void print_obj(FILE *f, Obj *o, int write_mode); /* write_mode: strings in quotes */

/* ---- eval.c ------------------------------------------------------------ */
Obj *eval(Obj *expr, Obj *env);
Obj *apply(Obj *fn, Obj *args);
int is_true(Obj *o);
void eval_reset(void); /* after an error unwinds the evaluator */

/* ---- builtins.c -------------------------------------------------------- */
void define_builtins(void);
int list_length(Obj *list);  /* -1 if not a proper list */

#define CAR(o) ((o)->pair.car)
#define CDR(o) ((o)->pair.cdr)

#endif
