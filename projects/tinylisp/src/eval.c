/*
 * The evaluator.
 *
 * eval(expr, env) looks at what kind of object expr is:
 *   - a number, string or boolean evaluates to itself;
 *   - a symbol evaluates to the value it is bound to in env;
 *   - a list is either a special form (if, define, lambda ...), whose
 *     arguments are handled specially, or a procedure call: evaluate every
 *     element, then apply the first to the rest.
 *
 * Tail calls: when the last thing a procedure does is call another (or
 * itself), eval doesn't call itself recursively. It replaces expr and env
 * and goes round its loop again. That way a loop written as recursion,
 * like (define (loop n) (if (= n 0) 'done (loop (- n 1)))), runs in
 * constant stack space, a million iterations or a billion.
 */
#include "lisp.h"

#include <string.h>

#define MAX_DEPTH 10000

static int depth;

int is_true(Obj *o) { return o != FALSE; } /* in Scheme, only #f is false */

void eval_reset(void) { depth = 0; }

static Obj *sym(const char *name) { return intern(name); }

static Obj *nth(Obj *list, int n) {
    while (n-- > 0 && list->type == T_PAIR) list = CDR(list);
    if (list->type != T_PAIR) lisp_error("missing part of a special form");
    return CAR(list);
}

// Evaluates each argument expression, building a new list.
static Obj *eval_args(Obj *exprs, Obj *env) {
    Obj *head = NIL, *tail = NIL, *value = NIL;
    ROOT(exprs);
    ROOT(env);
    ROOT(head);
    ROOT(tail);
    ROOT(value);
    for (; exprs->type == T_PAIR; exprs = CDR(exprs)) {
        value = eval(CAR(exprs), env);
        Obj *cell = make_pair(value, NIL);
        if (head == NIL) head = cell;
        else CDR(tail) = cell;
        tail = cell;
    }
    if (exprs != NIL) lisp_error("arguments are not a proper list");
    UNROOT(5);
    return head;
}

static Obj *call_builtin(Obj *fn, Obj *args) {
    int n = list_length(args);
    if (n < fn->builtin.min_args || (fn->builtin.max_args >= 0 && n > fn->builtin.max_args)) {
        if (fn->builtin.min_args == fn->builtin.max_args)
            lisp_error("%s: expected %d argument%s, got %d", fn->builtin.name, fn->builtin.min_args,
                       fn->builtin.min_args == 1 ? "" : "s", n);
        lisp_error("%s: wrong number of arguments (%d)", fn->builtin.name, n);
    }
    return fn->builtin.fn(args);
}

Obj *apply(Obj *fn, Obj *args) {
    if (fn->type == T_BUILTIN) return call_builtin(fn, args);
    if (fn->type != T_CLOSURE) lisp_error("not a procedure");
    /* (fn arg ...) with the arguments already evaluated: quote them. */
    Obj *call = NIL, *quoted = NIL;
    ROOT(fn);
    ROOT(args);
    ROOT(call);
    ROOT(quoted);
    for (Obj *a = args; a != NIL; a = CDR(a)) {
        quoted = make_pair(CAR(a), NIL);
        quoted = make_pair(sym("quote"), quoted);
        call = make_pair(quoted, call);
    }
    /* reverse into the original order, then put fn in front */
    Obj *reversed = NIL;
    ROOT(reversed);
    for (Obj *c = call; c != NIL; c = CDR(c)) reversed = make_pair(CAR(c), reversed);
    reversed = make_pair(fn, reversed);
    Obj *result = eval(reversed, global_env);
    UNROOT(5);
    return result;
}

Obj *eval(Obj *expr, Obj *env) {
    if (++depth > MAX_DEPTH) {
        lisp_error("recursion too deep (more than %d nested calls)", MAX_DEPTH);
    }
    Obj *fn = NIL, *args = NIL;
    ROOT(expr);
    ROOT(env);
    ROOT(fn);
    ROOT(args);
    Obj *result;

    for (;;) {
        switch (expr->type) {
        case T_SYM: {
            Obj **slot = env_lookup(env, expr);
            if (!slot) lisp_error("unbound variable: %s", expr->sym.name);
            result = *slot;
            goto done;
        }
        case T_PAIR: break;
        default:
            result = expr; /* numbers, strings, booleans evaluate to themselves */
            goto done;
        }

        Obj *op = CAR(expr);
        if (op->type == T_SYM) {
            const char *name = op->sym.name;
            if (strcmp(name, "quote") == 0) {
                result = nth(expr, 1);
                goto done;
            }
            if (strcmp(name, "if") == 0) {
                Obj *test = eval(nth(expr, 1), env);
                if (is_true(test)) {
                    expr = nth(expr, 2);
                } else if (CDR(CDR(CDR(expr))) != NIL) {
                    expr = nth(expr, 3);
                } else {
                    result = VOID;
                    goto done;
                }
                continue; /* tail position */
            }
            if (strcmp(name, "define") == 0) {
                Obj *target = nth(expr, 1);
                if (target->type == T_PAIR) {
                    /* (define (f x) body...) is short for (define f (lambda (x) body...)) */
                    fn = make_closure(CDR(target), CDR(CDR(expr)), env);
                    env_define(env, CAR(target), fn);
                } else if (target->type == T_SYM) {
                    args = eval(nth(expr, 2), env);
                    env_define(env, target, args);
                } else {
                    lisp_error("define: expected a name");
                }
                result = VOID;
                goto done;
            }
            if (strcmp(name, "set!") == 0) {
                Obj *target = nth(expr, 1);
                if (target->type != T_SYM) lisp_error("set!: expected a name");
                args = eval(nth(expr, 2), env);
                Obj **slot = env_lookup(env, target);
                if (!slot) lisp_error("set!: unbound variable: %s", target->sym.name);
                *slot = args;
                result = VOID;
                goto done;
            }
            if (strcmp(name, "lambda") == 0) {
                nth(expr, 2); /* there must be a body */
                result = make_closure(nth(expr, 1), CDR(CDR(expr)), env);
                goto done;
            }
            if (strcmp(name, "begin") == 0) {
                expr = CDR(expr);
                if (expr == NIL) {
                    result = VOID;
                    goto done;
                }
                for (; CDR(expr) != NIL; expr = CDR(expr)) eval(CAR(expr), env);
                expr = CAR(expr);
                continue;
            }
            if (strcmp(name, "let") == 0) {
                /* (let ((x 1) (y 2)) body...) is ((lambda (x y) body...) 1 2) */
                Obj *names = NIL, *values = NIL, *tail = NIL;
                ROOT(names);
                ROOT(values);
                ROOT(tail);
                for (Obj *b = nth(expr, 1); b != NIL; b = CDR(b)) {
                    if (b->type != T_PAIR || CAR(b)->type != T_PAIR) lisp_error("let: bad binding");
                    names = make_pair(CAR(CAR(b)), names);
                    tail = eval(nth(CAR(b), 1), env);
                    values = make_pair(tail, values);
                }
                env = env_extend(names, values, env);
                UNROOT(3);
                expr = make_pair(sym("begin"), CDR(CDR(expr)));
                continue;
            }
            if (strcmp(name, "cond") == 0) {
                Obj *clause = CDR(expr);
                for (; clause != NIL; clause = CDR(clause)) {
                    Obj *c = CAR(clause);
                    if (c->type != T_PAIR) lisp_error("cond: bad clause");
                    if (CAR(c)->type == T_SYM && strcmp(CAR(c)->sym.name, "else") == 0) break;
                    if (is_true(eval(CAR(c), env))) break;
                }
                if (clause == NIL) {
                    result = VOID;
                    goto done;
                }
                expr = make_pair(sym("begin"), CDR(CAR(clause)));
                continue;
            }
            if (strcmp(name, "and") == 0 || strcmp(name, "or") == 0) {
                int is_and = name[0] == 'a';
                Obj *e = CDR(expr);
                if (e == NIL) {
                    result = is_and ? TRUE : FALSE;
                    goto done;
                }
                for (; CDR(e) != NIL; e = CDR(e)) {
                    result = eval(CAR(e), env);
                    if (is_true(result) != is_and) goto done; /* short-circuit */
                }
                expr = CAR(e);
                continue;
            }
        }

        /* A procedure call. */
        fn = eval(op, env);
        args = eval_args(CDR(expr), env);
        if (fn->type == T_BUILTIN) {
            result = call_builtin(fn, args);
            goto done;
        }
        if (fn->type != T_CLOSURE) lisp_error("not a procedure: the first element of a call must be a procedure");
        env = env_extend(fn->closure.params, args, fn->closure.env);
        Obj *body = fn->closure.body;
        for (; CDR(body) != NIL; body = CDR(body)) eval(CAR(body), env);
        expr = CAR(body); /* the last expression of the body is a tail call */
    }

done:
    UNROOT(4);
    depth--;
    return result;
}
