use slocount::lang::{by_name, detect};
use slocount::{Stats, count};

fn stats(lang: &str, text: &str) -> (u64, u64, u64) {
    let s: Stats = count(text, by_name(lang).unwrap());
    (s.code, s.comments, s.blanks)
}

#[test]
fn simple_lines() {
    let src = "fn main() {\n    // greet\n\n    println!(\"hi\");\n}\n";
    assert_eq!(stats("Rust", src), (3, 1, 1));
    assert_eq!(stats("Rust", ""), (0, 0, 0));
    assert_eq!(stats("Rust", "   \n\t\n"), (0, 0, 2));
    assert_eq!(stats("Rust", "x"), (1, 0, 0), "no trailing newline");
}

#[test]
fn code_with_a_trailing_comment_is_code() {
    assert_eq!(stats("C", "int x = 1; // one\n"), (1, 0, 0));
    assert_eq!(stats("C", "int x = 1; /* one */\n"), (1, 0, 0));
    assert_eq!(stats("C", "/* one */ int x = 1;\n"), (1, 0, 0));
    assert_eq!(stats("C", "/* one */ /* two */\n"), (0, 1, 0));
}

#[test]
fn comment_markers_inside_strings_are_code() {
    assert_eq!(
        stats("Rust", "let url = \"http://example.com\";\n"),
        (1, 0, 0)
    );
    assert_eq!(
        stats("C", "char *s = \"/* not a comment\";\nint y;\n"),
        (2, 0, 0)
    );
    assert_eq!(
        stats("Python", "s = '# not a comment'\n# real\n"),
        (1, 1, 0)
    );
    assert_eq!(
        stats(
            "C",
            "char *s = \"quote \\\" then // still string\";\n// real\n"
        ),
        (1, 1, 0)
    );
}

#[test]
fn block_comments_span_lines() {
    let src = "/*\n * Licence\n *\n */\nint main(void) {}\n";
    // A blank line inside a comment block is still part of the comment.
    assert_eq!(stats("C", src), (1, 4, 0));
    let src = "x = 1; /* starts here\n   and ends here */ y = 2;\n/* only */\n";
    assert_eq!(stats("C", src), (2, 1, 0));
    assert_eq!(stats("HTML", "<!-- a\nb -->\n<p>x</p>\n"), (1, 2, 0));
}

#[test]
fn rust_and_swift_block_comments_nest_but_c_does_not() {
    let src = "/* outer /* inner */ still comment */\nfn f() {}\n";
    assert_eq!(stats("Rust", src), (1, 1, 0));
    // In C the first */ ends the comment, so "still comment */" is code.
    assert_eq!(stats("C", src), (2, 0, 0));
    let deep = "/* a\n/* b\n/* c */\n*/\n*/\ncode();\n";
    assert_eq!(stats("Rust", deep), (1, 5, 0));
    assert_eq!(stats("Swift", deep), (1, 5, 0));
}

#[test]
fn multiline_strings_are_code_even_when_blank_or_comment_like() {
    let py = "doc = \"\"\"\nTitle\n\n# not a comment\n\"\"\"\nx = 1\n";
    assert_eq!(stats("Python", py), (6, 0, 0));
    let js = "const t = `\n// not a comment\n`;\n// real\n";
    assert_eq!(stats("JavaScript", js), (3, 1, 0));
    let rs = "let s = r#\"\n/* not */ \"quoted\"\n\"#;\n";
    assert_eq!(stats("Rust", rs), (3, 0, 0));
    let go = "s := `\n// raw\n`\n// real\n";
    assert_eq!(stats("Go", go), (3, 1, 0));
}

#[test]
fn single_line_strings_end_at_the_line_end() {
    // An unclosed string in C must not swallow the rest of the file.
    assert_eq!(stats("C", "char *s = \"oops;\n// comment\n"), (1, 1, 0));
    // ...unless the line ends with a backslash continuation.
    assert_eq!(stats("C", "char *s = \"one \\\n// two\";\n"), (2, 0, 0));
}

#[test]
fn rust_char_literals_and_lifetimes() {
    assert_eq!(stats("Rust", "let q = '\"';\n// comment\n"), (1, 1, 0));
    assert_eq!(stats("Rust", "let q = '\\'';\n// comment\n"), (1, 1, 0));
    assert_eq!(
        stats(
            "Rust",
            "fn f<'a>(x: &'a str) -> &'a str { x }\n// comment\n"
        ),
        (1, 1, 0)
    );
    assert_eq!(
        stats("Rust", "let c = 'é'; let d = '\\u{1F600}';\n// comment\n"),
        (1, 1, 0)
    );
    assert_eq!(stats("C", "char c = '/'; // slash\n/* c */\n"), (1, 1, 0));
}

#[test]
fn other_comment_styles() {
    assert_eq!(
        stats("SQL", "-- note\nSELECT 1; -- inline\n/* block */\n"),
        (1, 2, 0)
    );
    assert_eq!(
        stats("Shell", "#!/bin/sh\n# note\necho '# hi'\n"),
        (1, 2, 0)
    );
    assert_eq!(stats("Ruby", "=begin\nnotes\n=end\nputs 1\n"), (1, 3, 0));
    assert_eq!(stats("PHP", "<?php\n# a\n// b\necho 1;\n"), (2, 2, 0));
    assert_eq!(stats("JSON", "{\n  \"a\": \"//\"\n}\n"), (3, 0, 0));
    assert_eq!(stats("TOML", "# c\nname = \"x\" # trailing\n"), (1, 1, 0));
}

#[test]
fn every_line_is_counted_once() {
    // Whatever the input, code + comments + blanks = number of lines.
    let mut seed: u64 = 42;
    let pieces = [
        "//", "/*", "*/", "\"", "'", "\\", "x", " ", "#", "`", "\"\"\"", "r#\"", "\"#", "<!--",
        "-->", "\n", "\n", "é",
    ];
    for lang in slocount::lang::LANGUAGES {
        for _ in 0..200 {
            let mut text = String::new();
            for _ in 0..60 {
                seed = seed
                    .wrapping_mul(6364136223846793005)
                    .wrapping_add(1442695040888963407);
                text.push_str(pieces[(seed >> 33) as usize % pieces.len()]);
            }
            let s = count(&text, lang);
            assert_eq!(
                s.lines(),
                text.lines().count() as u64,
                "{} on {text:?}",
                lang.name
            );
        }
    }
}

#[test]
fn language_detection() {
    let name = |f: &str, first: &str| detect(f, first).map(|l| l.name);
    assert_eq!(name("main.rs", ""), Some("Rust"));
    assert_eq!(name("App.TSX", ""), Some("TypeScript"));
    assert_eq!(name("Makefile", ""), Some("Makefile"));
    assert_eq!(name("Dockerfile", ""), Some("Dockerfile"));
    assert_eq!(name("notes.txt", ""), None);
    assert_eq!(name(".bashrc", ""), None, "a dot file has no extension");
    assert_eq!(name("deploy", "#!/usr/bin/env python3"), Some("Python"));
    assert_eq!(name("run", "#!/bin/bash -e"), Some("Shell"));
    assert_eq!(
        name("serve", "#!/usr/bin/env -S node --flag"),
        Some("JavaScript")
    );
    assert_eq!(name("data", "hello"), None);
}
