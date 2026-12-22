/* The REPL, running files, error handling, and the standard library. */
#include "lisp.h"

#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

jmp_buf *error_handler;
static char error_message[512];

_Noreturn void lisp_error(const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(error_message, sizeof error_message, fmt, ap);
    va_end(ap);
    if (!error_handler) {
        fprintf(stderr, "tinylisp: %s\n", error_message);
        exit(1);
    }
    longjmp(*error_handler, 1);
}

/* The standard library, written in Lisp itself. Loops are written as tail
 * calls with an accumulator, so they work on lists of any length. */
static const char *PRELUDE =
    "(define (cadr x) (car (cdr x)))\n"
    "(define (cddr x) (cdr (cdr x)))\n"
    "(define (caar x) (car (car x)))\n"
    "(define (zero? n) (= n 0))\n"
    "(define (even? n) (= (remainder n 2) 0))\n"
    "(define (odd? n) (not (even? n)))\n"
    "(define (abs n) (if (< n 0) (- n) n))\n"
    "(define (modulo a b) (let ((r (remainder a b))) (if (and (not (= r 0)) (not (eq? (< r 0) (< b 0)))) (+ r b) r)))\n"
    "(define (reverse lst)\n"
    "  (define (loop l acc) (if (null? l) acc (loop (cdr l) (cons (car l) acc))))\n"
    "  (loop lst '()))\n"
    "(define (append a b)\n"
    "  (define (loop l acc) (if (null? l) acc (loop (cdr l) (cons (car l) acc))))\n"
    "  (loop (reverse a) b))\n"
    "(define (map f lst)\n"
    "  (define (loop l acc) (if (null? l) (reverse acc) (loop (cdr l) (cons (f (car l)) acc))))\n"
    "  (loop lst '()))\n"
    "(define (filter keep? lst)\n"
    "  (define (loop l acc) (cond ((null? l) (reverse acc)) ((keep? (car l)) (loop (cdr l) (cons (car l) acc))) (else (loop (cdr l) acc))))\n"
    "  (loop lst '()))\n"
    "(define (foldl f acc lst) (if (null? lst) acc (foldl f (f acc (car lst)) (cdr lst))))\n"
    "(define (foldr f acc lst) (foldl (lambda (a x) (f x a)) acc (reverse lst)))\n"
    "(define (for-each f lst) (if (null? lst) #t (begin (f (car lst)) (for-each f (cdr lst)))))\n"
    "(define (list-ref lst n) (if (= n 0) (car lst) (list-ref (cdr lst) (- n 1))))\n"
    "(define (iota n)\n"
    "  (define (loop i acc) (if (< i 0) acc (loop (- i 1) (cons i acc))))\n"
    "  (loop (- n 1) '()))\n"
    "(define (assoc key alist) (cond ((null? alist) #f) ((equal? key (caar alist)) (car alist)) (else (assoc key (cdr alist)))))\n"
    "(define (max x . rest) (foldl (lambda (a b) (if (> b a) b a)) x rest))\n"
    "(define (min x . rest) (foldl (lambda (a b) (if (< b a) b a)) x rest))\n";

/* Evaluates every expression in text. With print_results, values are
 * printed like a REPL would; on an error the message is printed and,
 * if keep_going, evaluation continues with the next expression.
 * Returns the number of errors. */
static int run(const char *text, int print_results, int keep_going) {
    /* static, not local: these change after setjmp() and must keep their
     * values when longjmp() comes back (run() is never called recursively). */
    static Reader r;
    static int errors;
    r = (Reader){text, 0, 1};
    errors = 0;
    int saved_roots = gc_nroots;
    jmp_buf here;
    jmp_buf *outer = error_handler;
    for (;;) {
        size_t before = r.pos;
        if (setjmp(here)) {
            gc_nroots = saved_roots;
            eval_reset();
            errors++;
            fflush(stdout);
            fprintf(print_results ? stdout : stderr, "error: %s\n", error_message);
            /* A syntax error leaves the reader in the middle of an
             * expression; there is no safe place to continue from. */
            if (!keep_going || r.pos == before || strstr(error_message, "line ")) break;
            continue;
        }
        error_handler = &here;
        Obj *expr = NIL;
        ROOT(expr);
        if (!read_expr(&r, &expr)) {
            UNROOT(1);
            break;
        }
        Obj *value = eval(expr, global_env);
        UNROOT(1);
        if (print_results && value != VOID) {
            print_obj(stdout, value, 1);
            putchar('\n');
        }
    }
    error_handler = outer;
    return errors;
}

static char *read_all(FILE *f) {
    size_t cap = 4096, len = 0;
    char *buf = malloc(cap);
    if (!buf) exit(1);
    size_t n;
    while ((n = fread(buf + len, 1, cap - len - 1, f)) > 0) {
        len += n;
        if (len + 1 == cap) {
            char *bigger = realloc(buf, cap *= 2);
            if (!bigger) exit(1);
            buf = bigger;
        }
    }
    buf[len] = '\0';
    return buf;
}

/* Interactive: read lines until the parentheses balance, then evaluate. */
static void repl(void) {
    printf("tinylisp. Type an expression, or Ctrl-D to quit.\n");
    char line[4096];
    char *input = NULL;
    size_t len = 0;
    int depth = 0, in_string = 0;
    for (;;) {
        fputs(len ? "... " : "> ", stdout);
        fflush(stdout);
        if (!fgets(line, sizeof line, stdin)) break;
        for (char *p = line; *p; p++) {
            if (in_string) {
                if (*p == '\\' && p[1]) p++;
                else if (*p == '"') in_string = 0;
            } else if (*p == '"') in_string = 1;
            else if (*p == ';') break;
            else if (*p == '(') depth++;
            else if (*p == ')') depth--;
        }
        size_t n = strlen(line);
        char *bigger = realloc(input, len + n + 1);
        if (!bigger) exit(1);
        input = bigger;
        memcpy(input + len, line, n + 1);
        len += n;
        if (depth > 0 || in_string) continue;
        run(input, 1, 1);
        len = 0;
        depth = 0;
    }
    putchar('\n');
    free(input);
}

int main(int argc, char **argv) {
    gc_stress = getenv("TINYLISP_GC_STRESS") != NULL;
    global_env = make_pair(NIL, NIL);
    define_builtins();
    if (run(PRELUDE, 0, 0)) return 1;

    int status = 0;
    if (argc == 3 && strcmp(argv[1], "-e") == 0) {
        status = run(argv[2], 1, 0) ? 1 : 0;
    } else if (argc == 2 && (strcmp(argv[1], "-h") == 0 || strcmp(argv[1], "--help") == 0)) {
        printf("usage: tinylisp              interactive prompt (or evaluate standard input)\n"
               "       tinylisp FILE         run a program\n"
               "       tinylisp -e EXPR      evaluate and print\n");
    } else if (argc == 2) {
        FILE *f = fopen(argv[1], "r");
        if (!f) {
            perror(argv[1]);
            return 1;
        }
        char *text = read_all(f);
        fclose(f);
        status = run(text, 0, 0) ? 1 : 0;
        free(text);
    } else if (argc == 1 && isatty(STDIN_FILENO)) {
        repl();
    } else if (argc == 1) {
        char *text = read_all(stdin); /* piped input: like the REPL, without prompts */
        status = run(text, 1, 1) ? 1 : 0;
        free(text);
    } else {
        fprintf(stderr, "usage: tinylisp [FILE | -e EXPR]\n");
        return 2;
    }
    fflush(stdout);
    gc_free_all();
    return status;
}
