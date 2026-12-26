# slocount

[![CI](https://github.com/Sumitrcs/slocount/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/slocount/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**Count lines of code, comments and blank lines, by language, like `cloc` and `tokei`.** It's written in Rust with no dependencies, in about 880 lines. It reads every file with a small state machine that understands strings, block comments (including nested ones), raw strings and character literals. It respects `.gitignore` and counts files on all CPU cores.

```text
$ slocount tinylisp
Language       Files      Lines       Code   Comments     Blanks
----------------------------------------------------------------
C                  6      1,057        895         72         90
Markdown           1        157        110          0         47
C Header           1         97         60         22         15
Shell              1         32         27          5          0
Makefile           1         30         20          3          7
----------------------------------------------------------------
Total             10      1,373      1,112        102        159

10 files counted, 12 skipped (unknown type or binary), in 0.00s
```

Run on the whole [profile repository](https://github.com/Sumitrcs/Sumitrcs) (433 files, 58,834 lines in 14 languages), it takes about 0.1 seconds.

## Use it

```bash
cargo install --git https://github.com/Sumitrcs/slocount
slocount                         # the current folder
slocount src tests               # several paths
slocount --files src             # also one line per file
slocount --sort lines            # or comments, blanks, files, name
slocount --exclude 'tests/*' --exclude '*.min.js'
slocount --json > stats.json     # for scripts and dashboards
slocount --hidden --no-ignore    # count everything
slocount --languages             # what it recognises
```

```text
$ slocount --files rhttp/src
...
     12 code      9 comments      2 blanks  rhttp/src/lib.rs
     80 code      4 comments      8 blanks  rhttp/src/pool.rs
    300 code     11 comments     29 blanks  rhttp/src/request.rs
```

It knows 26 languages: Rust, C, C++, C#, Go, Java, Kotlin, Swift, JavaScript, TypeScript, Python, Ruby, PHP, Shell, SQL, HTML, XML, CSS, SCSS, Makefile, Dockerfile, TOML, YAML, JSON, Markdown and C headers. Extensionless scripts are recognised from their `#!` line.

## How it works

```text
src/lang.rs     each language's comment and string syntax, and detecting a file's language
src/count.rs    the state machine that sorts lines into code, comments and blanks
src/ignore.rs   .gitignore rules and glob matching
src/lib.rs      walking folders, counting in parallel, totals
src/main.rs     options and output
```

### 1. Why "starts with //" isn't enough

```c
char *url = "http://example.com";   // code: the // is inside a string
x = 1; /* note */                   // code: there's code before the comment
/* a comment
   over two lines */                // both lines are comments
```

A line counts as **code** if it has any code on it, as a **comment** if it has only comments, and as **blank** otherwise. To get that right, the counter has to know at every character whether it's in code, in a comment or in a string. That's a **state machine**.

### 2. The state machine

```text
          "//" ─────────► rest of line is a comment
         ┌──────────┐
         │   Code   │ ── "/*" ──► Block { depth: 1 } ── "*/" ──► back to Code
         └──────────┘                 │  ▲
              │  ▲                    "/*" (if nesting) depth + 1
             '"' '"'
              ▼  │
         ┌──────────┐
         │  String  │  a backslash skips the next character
         └──────────┘
```

`count()` walks each line byte by byte. The state is kept from one line to the next, so a comment or string that started earlier is still open:

- **Code**: whitespace is skipped. A line-comment marker ends the line as a comment. A block-comment opener switches to `Block`. A quote switches to `String`. Anything else marks the line as having code.
- **Block**: everything is comment until the closer. Rust, Swift and Kotlin allow `/* /* */ */`, so for them the state keeps a **depth** counter. In C the first `*/` ends the comment.
- **String**: everything is code until the closing quote, and a backslash skips the next character, so `"say \"hi\""` doesn't end early. A line that *starts* inside a string is code even if it's blank: it's part of a value the program uses.

Each language in `lang.rs` is just data: its comment markers, its string delimiters (longest first, so Python's `"""` is tried before `"`), and whether its strings can span lines.

### 3. The tricky cases

- **Strings that can't span lines.** In C, `"` strings end at the end of the line (unless it ends with `\`). Without that rule, one unclosed quote would turn the rest of a file into "code".
- **Character literals.** In C and Rust, `'"'` is a character, not the start of a string. The counter skips `'x'`, `'\n'` and `'é'` whole. A Rust lifetime (`&'a str`) has no closing quote, so it's left as plain code.
- **Raw strings.** Rust's `r#"..."#`, Go's `` `...` `` and C#'s `@"..."` have no escapes and can span lines.

The `'"'` case is a real difference from tokei, which reads it as the start of a string:

```c
int f(char c) {
    return c == '"';
}

// a comment

int g(void) { return 1; }
```

| | Code | Comments | Blanks |
|---|---|---|---|
| tokei 15 | 7 | 0 | 0 |
| slocount | 4 | 1 | 2 |

On files without that pattern, the two agree. For example, the code counts of [tinyui](https://github.com/Sumitrcs/tinyui) and rhttp match tokei exactly. tokei reports Rust's `///` doc comments under Markdown; slocount counts them as comments.

### 4. .gitignore

`ignore.rs` implements the parts of `.gitignore` that matter for counting:

- `*.log`: no slash, so it matches the name at any depth.
- `/target` or `docs/*.html`: contains a slash, so it's matched from the `.gitignore`'s own folder.
- `build/`: only matches folders.
- `!keep.log`: negation. The last matching rule wins.
- Wildcards: `*` and `?` stop at `/`, `[a-c]` and `[!a-c]` match sets, and `**` crosses folders, so `a/**/b` matches `a/b` and `a/x/y/b`.

The glob matcher is a short recursive function: each pattern character either matches the next text character, or, for `*`, tries every split point. Each folder's `.gitignore` applies to its own subtree, and inner files win over outer ones. `.git`, `node_modules`, `target` and other folders that never hold source code are always skipped.

### 5. Using every core

After the walk, there's a list of files. `count_files` starts one thread per CPU core with `std::thread::scope`, and each thread repeatedly takes the next index from a shared `AtomicUsize`:

```rust
let i = next.fetch_add(1, Ordering::Relaxed);
let Some(path) = files.get(i) else { break };
```

This gives work-sharing without a queue or locks on the hot path. A thread that gets a big file simply takes fewer files. Each thread collects its own results, which are merged once at the end, and the output is sorted by path, so it's the same however many threads ran. Files with a NUL byte in the first 8 KiB are treated as binary and skipped.

## How it's tested

There are 16 integration tests (`cargo test`):

- **Counting:** trailing comments, comment markers inside strings, multi-line block comments, nested and non-nested comments (the same input gives different answers in Rust and C), multi-line strings that are blank or look like comments, raw strings, line continuation, char literals and lifetimes, and SQL, Shell, Ruby, PHP, JSON and TOML comment styles.
- **A fuzz test:** random mixes of quotes, comment markers, backslashes and newlines, in every language. Each line must be counted exactly once: code + comments + blanks = lines.
- **Language detection:** extensions, file names, `#!` lines, and dot files.
- **.gitignore:** globs, anchoring, negation, folder-only rules, and nested files relative to their folder.
- **Walking:** a temporary tree with nested `.gitignore` files, hidden and always-skipped folders, and `--exclude`.
- **Counting in parallel** with 1, 3 and 16 threads, with exact totals. Binary and unknown files are skipped.

CI runs `cargo fmt --check`, `cargo clippy -- -D warnings` and the tests.

## What you'll learn

- Designing a state machine for a real parsing problem, and why the obvious line-by-line approach fails
- How comments and strings differ across languages (nesting, raw strings, char literals), and describing them as data
- Writing a glob matcher and the essentials of `.gitignore`
- Simple parallelism in Rust: scoped threads and an atomic work counter
- Testing with properties ("every line is counted once") and comparing against an established tool

## Try it yourself

1. **Docstrings.** Count Python `"""docstrings"""` at the start of a function as comments, not code (tokei does this).
2. **Embedded languages.** Count `<script>` and `<style>` blocks in HTML as JavaScript and CSS.
3. **More languages.** Add Lua (`--`, `--[[ ]]`) and Haskell (`--`, nested `{- -}`). Each is a few lines of data.
4. **Diff mode.** `slocount --compare main` that shows how many lines each language gained or lost since a git revision.
5. **Speed.** Read files in large buffers and scan for interesting bytes with `memchr`-style tricks, then measure the difference.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
