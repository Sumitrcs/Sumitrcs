# tinylisp

[![CI](https://github.com/Sumitrcs/tinylisp/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/tinylisp/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A Scheme-like Lisp interpreter in about 1,100 lines of C, with its own garbage collector.** It has closures, proper tail calls (a million-iteration loop runs in constant stack space), variadic functions, a REPL, and a standard library written in Lisp itself.

Writing a Lisp is the classic way to understand how programming languages work. Lisp's syntax is so simple that the reader is about 150 lines, which leaves the interesting parts: evaluation, environments, closures and memory management.

```text
$ tinylisp
tinylisp. Type an expression, or Ctrl-D to quit.
> (define (square x) (* x x))
> (map square (iota 6))
(0 1 4 9 16 25)
> (define (make-counter)
...   (let ((n 0)) (lambda () (set! n (+ n 1)) n)))
> (define tick (make-counter))
> (tick)
1
> (tick)
2
> (define (loop n) (if (= n 0) 'done (loop (- n 1))))
> (loop 1000000)
done
> (car '())
error: car: expected a pair, got ()
> (foldl + 0 (filter odd? (iota 100)))
2500
```

```text
$ tinylisp examples/primes.scm
Primes below 50: (2 3 5 7 11 13 17 19 23 29 31 37 41 43 47)
(150 120 insufficient funds)
```

## Build and run

```bash
make                         # → build/tinylisp
./build/tinylisp             # REPL
./build/tinylisp prog.scm    # run a file
./build/tinylisp -e '(+ 1 2)'
make test                    # every test script, checked against expected output
make sanitize                # the same under AddressSanitizer, then with the GC running on every allocation
```

**What's in the language:** integers (64-bit, with overflow checks), booleans `#t` `#f`, strings, symbols, lists and dotted pairs; `define`, `lambda` (including `(lambda (a . rest) ...)`), `if`, `cond`, `let`, `begin`, `and`, `or`, `set!`, `quote` / `'x`.
**Built in (C):** `+ - * quotient remainder = < > <= >= cons car cdr list length set-car! set-cdr! null? pair? number? symbol? string? procedure? not eq? equal? display write newline error apply gc`.
**Standard library (Lisp, in `main.c`):** `map filter foldl foldr reverse append for-each list-ref iota assoc abs max min modulo even? odd? zero? cadr cddr caar`.

## How it works

```text
"(+ 1 (* 2 3))"  ──reader──►  (+ 1 (* 2 3))  ──eval──►  7  ──printer──►  "7"
   text                    a list of objects        an object        text
```

### 1. Everything is an object

There's one C struct, `Obj`, with a type tag and a union. It can be a number, symbol, string, pair, closure or builtin. A **pair** holds two pointers, `car` and `cdr`, and lists are chains of pairs ending in the empty list `()`:

```text
(1 2 3)  =  [1|•]→[2|•]→[3|•]→()
```

Code is made of the same objects. `(+ 1 2)` is a list of a symbol and two numbers, so there's no separate syntax tree. That's what "code is data" means in Lisp.

Symbols are **interned**: the reader returns the same object every time it sees `foo`, so comparing two symbols is a pointer comparison.

### 2. The reader

The reader looks at one character at a time. `(` starts a list (read items until `)`), `"` starts a string, `'x` becomes `(quote x)`, digits are a number, and anything else is a symbol. That's the whole grammar.

### 3. eval: special forms and calls

`eval(expr, env)` follows three rules:

- a number or string evaluates to itself;
- a symbol is looked up in the environment;
- a list is either a **special form**, whose arguments aren't all evaluated (`if` evaluates only one branch, `lambda` evaluates none and just remembers its body), or a **procedure call**: evaluate every element, then apply the first to the rest.

### 4. Environments and closures

An environment is a chain of **frames**, each a list of `(name . value)` pairs, innermost first. Looking a name up walks outwards until it finds it, and that's lexical scope.

`(lambda (x) ...)` creates a **closure**: the parameter list, the body, and *the environment it was created in*. When it's called later, its body runs in a new frame on top of that saved environment. That's why `make-counter` above works: each counter's `n` lives in its own frame, which the closure keeps alive.

### 5. Tail calls

In `(define (loop n) (if (= n 0) 'done (loop (- n 1))))`, the recursive call is the last thing `loop` does. A naive interpreter would call `eval` recursively for it, using C stack for every iteration until it crashed.

Instead, `eval` is a loop. For an expression in **tail position** (the branch of an `if`, the last expression of a body, `begin`, `cond`, `and` or `or`), it replaces `expr` and `env` and goes round again rather than calling itself. A million iterations then use no extra stack. That's not just an optimisation: Scheme has no loop statement, so loops are written this way. Calls that aren't in tail position do nest, and are limited to 10,000 deep, so runaway recursion gives an error rather than a crash.

### 6. The garbage collector

Every object is allocated with `malloc` and put on a linked list. Nothing is freed by hand. Instead, every so often:

1. **Mark**: start from the **roots** (the global environment, the symbol table, and C variables registered with `ROOT()`), follow every pointer, and mark each object reached.
2. **Sweep**: walk the list of all objects and `free` every unmarked one. Nothing can reach it, so nothing will miss it.

The next collection happens when the heap has doubled. That way the cost is spread evenly over allocations, whatever the program does.

The hard part is the **roots in C code**. Suppose `eval` has just built a list of arguments and then calls `cons`, which allocates. If the collector runs right then, it doesn't know about the C variable holding the list, so it frees the list while it's still in use. Every C variable that holds an object across a call that might allocate must be registered:

```c
Obj *head = NIL;
ROOT(head);          // stores &head, so it follows reassignment
...                  // allocate freely
UNROOT(1);
```

### 7. Finding missing roots: GC stress testing

A forgotten `ROOT()` is the classic garbage-collector bug, and it's nasty because it only crashes when a collection happens at exactly the wrong moment. So `make sanitize` runs the tests twice under AddressSanitizer. The second time sets `TINYLISP_GC_STRESS=1`, which **collects on every allocation**. A missing root then frees a live object straight away, and ASan reports the use-after-free with the exact line.

This was checked by deliberately removing a `ROOT()` from `make_pair`. The normal run still printed the right answer, but the stress run failed immediately with `heap-use-after-free`.

## How it's tested

`tests/*.scm` are run as piped input (so every value is printed) and compared with `tests/*.out`. They cover:

- arithmetic and comparisons;
- truthiness (only `#f` is false);
- lists, quoting, dotted pairs and strings;
- closures and counters, higher-order functions, variadic functions, `let` scoping and internal defines;
- mutation;
- the error messages, including recursion that goes too deep;
- syntax errors;
- a million-iteration tail-recursive loop, mutual recursion, and a check that `(gc)` returns the heap to a small size afterwards.

Plus running a file and `-e` error handling. All of it runs with gcc and clang, under ASan and UBSan with leak detection, and again in GC-stress mode.

## Limits

Numbers are integers only (no floats or bignums), and there's no `call/cc`, macros, vectors or named `let`. Strings can be displayed and compared but there are no string procedures. Errors unwind with `longjmp`, so a C program embedding this would need care. These all make good exercises.

## What you'll learn

- How an interpreter works: reader, evaluator, printer
- Environments, lexical scope and closures, concretely
- Tail-call elimination, and why Scheme needs it
- Memory management: mark-and-sweep garbage collection, roots, and the GC-pacing heuristic
- C techniques: tagged unions, interning, `setjmp`/`longjmp` for errors, avoiding deep recursion when marking
- Testing a garbage collector with stress mode plus AddressSanitizer

## Try it yourself

1. **Floating point.** Add a `T_FLOAT` type and make arithmetic work across ints and floats.
2. **Macros.** Implement `define-macro`: a procedure that receives the unevaluated arguments and returns code to evaluate instead. Then write `when` and `unless` with it.
3. **Named let.** Support `(let loop ((i 0)) ...)`, the usual Scheme loop.
4. **String procedures.** Add `string-length`, `string-append`, `substring` and `number->string`.
5. **A faster lookup.** Variables are found by walking lists. Resolve each variable to a (depth, index) pair once, before running, as real compilers do.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
