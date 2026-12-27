# tinyjson

[![CI](https://github.com/Sumitrcs/tinyjson/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/tinyjson/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A small, strict JSON parser and writer in C11, plus a command-line tool to check, pretty-print, minify and query JSON.** It's about 900 lines with no dependencies. It follows RFC 8259 exactly and passes all 283 accept/reject cases of [JSONTestSuite](https://github.com/nst/JSONTestSuite). Errors say where the problem is, with the line, the column and a caret under it.

```text
$ tinyjson examples/broken.json
examples/broken.json:5:3: expected ',' or '}' in object, found '"'
    "license": "MIT"
    ^
```

```text
$ tinyjson -q '.orders[0].items[1]' examples/orders.json
{
  "name": "Toor dal 1kg",
  "qty": 1,
  "price": 172.5
}

$ tinyjson -r -q .shop examples/orders.json
Sharma Kirana

$ echo '[1, 2,, 3]' | tinyjson
<stdin>:1:7: expected a value, found ','
  [1, 2,, 3]
        ^
```

An 18 MB file of 200,000 records is checked in 0.2 seconds and re-written in 0.35.

## Use the tool

```bash
make                                   # → build/tinyjson
tinyjson data.json                     # pretty-print (2 spaces)
tinyjson -c data.json                  # compact: no whitespace
tinyjson -i 4 data.json                # 4-space indent
tinyjson -q '.users[0].name' data.json # just one value
tinyjson -r -q .title data.json        # a string without its quotes
tinyjson --check *.json                # validate many files (exit 1 if any is bad)
curl -s https://api.example.com/x | tinyjson -q .items[2]
```

A query path is a list of steps: `.name`, `[3]`, or `["key with spaces or dots"]`.

## Use the library

Copy `src/tinyjson.h`, `src/parse.c` and `src/value.c` into your project:

```c
#include "tinyjson.h"

json_error err;
json_value *doc = json_parse(text, len, &err);
if (!doc) {
    fprintf(stderr, "line %zu, column %zu: %s\n", err.line, err.column, err.message);
    return 1;
}
const json_value *name = json_query(doc, ".users[0].name");
if (name && name->type == JSON_STRING) printf("%s\n", name->as.string.chars);

char *pretty = json_write(doc, 2);   /* 0 for compact */
puts(pretty);
free(pretty);
json_free(doc);
```

A `json_value` is a tagged union: `type` says which member of `as` is valid. Strings are UTF-8 with an explicit length, because JSON allows `\u0000` inside them. Object members are kept in document order, and `json_get` returns the last value when a key repeats, as JavaScript does.

## How it works

```text
src/tinyjson.h   the API: types and functions
src/parse.c      text → tree: a recursive-descent parser
src/value.c      lookups, queries, and tree → text
src/main.c       the command-line tool
```

### 1. Recursive descent

JSON's grammar fits on an index card, and the first character of a value tells you what it is:

```text
value   = object | array | string | number | true | false | null
object  = "{" [ string ":" value *( "," string ":" value ) ] "}"
array   = "[" [ value *( "," value ) ] "]"
```

So the parser has one function per rule. `parse_value` looks at one character: `{` calls `parse_object`, `[` calls `parse_array`, `"` calls `parse_string`, and so on. `parse_array` reads values separated by commas, calling `parse_value` for each, so nested arrays come out of the recursion for free. That's **recursive descent**, the same technique real compilers use for much bigger grammars.

Recursion uses stack space, so nesting is limited to 1,000 levels. A file of a million `[` characters then gets an error instead of crashing the program.

### 2. Being strict

Many JSON parsers quietly accept things that aren't JSON, and those files then fail in other programs. tinyjson rejects:

| Not JSON | Why |
|---|---|
| `[1, 2,]` and `{"a":1,}` | no trailing commas |
| `{a: 1}` and `{'a': 1}` | keys are double-quoted strings |
| `01`, `+1`, `.5`, `1.`, `0x10` | the number grammar is exact |
| `NaN`, `Infinity` | JSON has no such numbers |
| `// comments` | JSON has no comments |
| a raw tab or newline inside a string | control characters must be escaped |
| `"\x41"` | only `\" \\ \/ \b \f \n \r \t \uXXXX` are escapes |
| invalid UTF-8, a lone `\uD800` | strings must be real Unicode text |
| a byte-order mark, a form feed | only space, tab, CR and LF are whitespace |

Numbers are a good example of why the grammar is checked by hand. `strtod`, C's number reader, would accept `0x10`, `inf` and `1.`. So the parser first walks the digits exactly as RFC 8259 describes, then hands only that text to `strtod` to get the value.

### 3. Strings, escapes and Unicode

Ordinary characters are copied a run at a time, and each multi-byte character is checked as valid UTF-8:

- no overlong forms (like `C0 AF` for `/`);
- no encoded UTF-16 surrogates;
- nothing above U+10FFFF.

Escapes are decoded. `\u00e9` becomes the two UTF-8 bytes of é. A character outside the Basic Multilingual Plane, such as an emoji, is written in JSON as a **surrogate pair**: `\uD83D\uDE00` is two halves that together make U+1F600. The parser joins them and writes the four UTF-8 bytes. A half on its own isn't a character, so it's an error.

### 4. Error messages people can use

Every error records the byte offset where it happened. Line and column are worked out from that only when there's an error, so the fast path pays nothing. The messages say what was expected and what was found, for example "expected ',' or '}' in object, found '"'". For an unclosed bracket, the error points back at the bracket that was never closed. The CLI prints the line with a caret under the column.

### 5. Writing JSON

`json_write` walks the tree and appends to a growing buffer. It escapes only what JSON requires (quote, backslash and control characters) and copies everything else, including Hindi or emoji, as UTF-8.

Numbers need care. Printing a double with `%g` (6 digits) loses information, and `%.17g` turns `0.1` into `0.10000000000000001`. So tinyjson tries 15 significant digits, checks whether that reads back as exactly the same double, and goes up to 16 or 17 digits only when needed. That's the shortest form that **round-trips**. JSON can't represent NaN or infinity, so they're written as `null`.

## How it's tested

- **4,199 unit checks** (`tests/test_json.c`):
  - every number rule, including round-trips like `0.30000000000000004`;
  - every escape, surrogate pairs and lone halves, invalid UTF-8 of each kind, and NUL inside strings;
  - each error message and its exact line:column;
  - the depth limit (1,000 levels pass, 1,001 fail);
  - queries, including malformed paths and index overflow;
  - pretty-printing.
- **Property tests:**
  - 2,000 random documents. Parse, write and parse again must give identical text, compact and pretty.
  - Every prefix of a valid document must fail cleanly.
- **CLI tests** (`tests/test_cli.sh`): output formats, queries, raw strings, error output with the caret, exit codes and multi-file `--check`.
- **JSONTestSuite** (`make conformance`): all 95 `y_` files are accepted and all 188 `n_` files rejected, with no crashes on the 35 "implementation-defined" `i_` files.
- Everything also runs under **AddressSanitizer and UBSan** with leak detection. CI builds with both gcc and clang, with `-Wall -Wextra -Wpedantic -Wconversion` and no warnings.

## What you'll learn

- Writing a recursive-descent parser from a grammar, and why it's the classic approach
- Reading a spec (RFC 8259) carefully, and testing against an independent conformance suite
- UTF-8 validation, `\u` escapes and UTF-16 surrogate pairs
- C techniques: tagged unions, growable buffers, careful cleanup on every error path, and `goto` for error handling
- Floating-point output that round-trips, and why `%g` isn't enough
- Making error messages helpful: positions, context, and pointing at the real cause

## Try it yourself

1. **Faster lookups.** `json_get` scans members one by one. Add a hash table for objects with many keys and measure when it starts to pay off.
2. **An arena allocator.** Allocate every node from one big block, so `json_free` is a single `free()`, and compare the speed.
3. **Builder API.** Add `json_new_object()`, `json_set()` and `json_push()` so programs can create documents, not just read them.
4. **Streaming.** Parse a file too big for memory by emitting events (`start_object`, `key`, `number`...) instead of building a tree.
5. **JSON Pointer.** Support RFC 6901 paths like `/users/0/name` alongside the `.users[0].name` syntax.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)). The JSONTestSuite files used by `make conformance` are by Nicolas Seriot (MIT) and are downloaded, not included.
