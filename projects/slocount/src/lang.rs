//! What each language's comments and strings look like.

/// A string literal's delimiters.
#[derive(Debug, Clone, Copy)]
pub struct Quote {
    pub open: &'static str,
    pub close: &'static str,
    /// Can it run onto the next line? (Python's `"""`, JavaScript's `` ` ``, Rust's `"`.)
    pub multiline: bool,
    /// Does a backslash escape the next character?
    pub escapes: bool,
}

const fn q(open: &'static str, close: &'static str, multiline: bool, escapes: bool) -> Quote {
    Quote {
        open,
        close,
        multiline,
        escapes,
    }
}

#[derive(Debug)]
pub struct Language {
    pub name: &'static str,
    pub extensions: &'static [&'static str],
    /// Exact file names, for files with no extension (Makefile, Dockerfile).
    pub filenames: &'static [&'static str],
    pub line_comments: &'static [&'static str],
    pub block_comments: &'static [(&'static str, &'static str)],
    /// Can block comments nest? (Rust and Swift: /* /* */ */ is one comment.)
    pub nested: bool,
    /// Longest delimiters first, so `"""` is tried before `"`.
    pub quotes: &'static [Quote],
    /// `'x'` is a character, not a string, and `'` alone may be a lifetime (Rust) or a digit separator (C++14).
    pub char_literals: bool,
}

const C_QUOTES: &[Quote] = &[q("\"", "\"", false, true)];
const C_BLOCK: &[(&str, &str)] = &[("/*", "*/")];
const SLASHES: &[&str] = &["//"];
const HASH: &[&str] = &["#"];

macro_rules! lang {
    ($name:expr, ext: $ext:expr, files: $files:expr, line: $line:expr, block: $block:expr, nested: $nested:expr, quotes: $quotes:expr, chars: $chars:expr) => {
        Language {
            name: $name,
            extensions: $ext,
            filenames: $files,
            line_comments: $line,
            block_comments: $block,
            nested: $nested,
            quotes: $quotes,
            char_literals: $chars,
        }
    };
}

pub static LANGUAGES: &[Language] = &[
    lang!("Rust", ext: &["rs"], files: &[], line: SLASHES, block: C_BLOCK, nested: true,
          quotes: &[q("r#\"", "\"#", true, false), q("\"", "\"", true, true)], chars: true),
    lang!("C", ext: &["c"], files: &[], line: SLASHES, block: C_BLOCK, nested: false, quotes: C_QUOTES, chars: true),
    lang!("C Header", ext: &["h"], files: &[], line: SLASHES, block: C_BLOCK, nested: false, quotes: C_QUOTES, chars: true),
    lang!("C++", ext: &["cpp", "cc", "cxx", "hpp", "hh", "hxx"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: C_QUOTES, chars: true),
    lang!("C#", ext: &["cs"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("@\"", "\"", true, false), q("\"", "\"", false, true)], chars: true),
    lang!("Go", ext: &["go"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("`", "`", true, false), q("\"", "\"", false, true)], chars: true),
    lang!("Java", ext: &["java"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("\"\"\"", "\"\"\"", true, true), q("\"", "\"", false, true)], chars: true),
    lang!("Kotlin", ext: &["kt", "kts"], files: &[], line: SLASHES, block: C_BLOCK, nested: true,
          quotes: &[q("\"\"\"", "\"\"\"", true, false), q("\"", "\"", false, true)], chars: true),
    lang!("Swift", ext: &["swift"], files: &[], line: SLASHES, block: C_BLOCK, nested: true,
          quotes: &[q("\"\"\"", "\"\"\"", true, true), q("\"", "\"", false, true)], chars: false),
    lang!("JavaScript", ext: &["js", "mjs", "cjs", "jsx"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("`", "`", true, true), q("\"", "\"", false, true), q("'", "'", false, true)], chars: false),
    lang!("TypeScript", ext: &["ts", "mts", "cts", "tsx"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("`", "`", true, true), q("\"", "\"", false, true), q("'", "'", false, true)], chars: false),
    lang!("Python", ext: &["py", "pyw"], files: &[], line: HASH, block: &[], nested: false,
          quotes: &[q("\"\"\"", "\"\"\"", true, true), q("'''", "'''", true, true), q("\"", "\"", false, true), q("'", "'", false, true)],
          chars: false),
    lang!("Ruby", ext: &["rb"], files: &["Rakefile", "Gemfile"], line: HASH, block: &[("=begin", "=end")], nested: false,
          quotes: &[q("\"", "\"", true, true), q("'", "'", true, true)], chars: false),
    lang!("PHP", ext: &["php"], files: &[], line: &["//", "#"], block: C_BLOCK, nested: false,
          quotes: &[q("\"", "\"", true, true), q("'", "'", true, true)], chars: false),
    lang!("Shell", ext: &["sh", "bash", "zsh"], files: &[], line: HASH, block: &[], nested: false,
          quotes: &[q("\"", "\"", true, true), q("'", "'", true, false)], chars: false),
    lang!("SQL", ext: &["sql"], files: &[], line: &["--"], block: C_BLOCK, nested: false,
          quotes: &[q("'", "'", true, false)], chars: false),
    lang!("HTML", ext: &["html", "htm"], files: &[], line: &[], block: &[("<!--", "-->")], nested: false, quotes: &[], chars: false),
    lang!("XML", ext: &["xml", "svg"], files: &[], line: &[], block: &[("<!--", "-->")], nested: false, quotes: &[], chars: false),
    lang!("CSS", ext: &["css"], files: &[], line: &[], block: C_BLOCK, nested: false,
          quotes: &[q("\"", "\"", false, true), q("'", "'", false, true)], chars: false),
    lang!("SCSS", ext: &["scss"], files: &[], line: SLASHES, block: C_BLOCK, nested: false,
          quotes: &[q("\"", "\"", false, true), q("'", "'", false, true)], chars: false),
    lang!("Makefile", ext: &["mk"], files: &["Makefile", "makefile", "GNUmakefile"], line: HASH, block: &[], nested: false,
          quotes: &[], chars: false),
    lang!("Dockerfile", ext: &[], files: &["Dockerfile"], line: HASH, block: &[], nested: false, quotes: &[], chars: false),
    lang!("TOML", ext: &["toml"], files: &[], line: HASH, block: &[], nested: false,
          quotes: &[q("\"\"\"", "\"\"\"", true, true), q("\"", "\"", false, true), q("'", "'", false, false)], chars: false),
    lang!("YAML", ext: &["yml", "yaml"], files: &[], line: HASH, block: &[], nested: false,
          quotes: &[q("\"", "\"", false, true), q("'", "'", false, false)], chars: false),
    lang!("JSON", ext: &["json"], files: &[], line: &[], block: &[], nested: false, quotes: &[q("\"", "\"", false, true)], chars: false),
    lang!("Markdown", ext: &["md", "markdown"], files: &[], line: &[], block: &[("<!--", "-->")], nested: false, quotes: &[], chars: false),
];

/// Finds the language for a file from its name, or from a `#!` line.
pub fn detect(file_name: &str, first_line: &str) -> Option<&'static Language> {
    if let Some(lang) = LANGUAGES.iter().find(|l| l.filenames.contains(&file_name)) {
        return Some(lang);
    }
    if let Some((stem, ext)) = file_name.rsplit_once('.')
        && !stem.is_empty()
    {
        let ext = ext.to_ascii_lowercase();
        return LANGUAGES
            .iter()
            .find(|l| l.extensions.contains(&ext.as_str()));
    }
    let shebang = first_line.strip_prefix("#!")?;
    // "#!/usr/bin/env python3" → "python3"; "#!/bin/bash -e" → "bash"
    let mut words = shebang.split_whitespace();
    let mut prog = words.next()?.rsplit('/').next()?;
    if prog == "env" {
        prog = words.find(|w| !w.starts_with('-'))?;
    }
    let name = match prog.trim_end_matches(|c: char| c.is_ascii_digit() || c == '.') {
        "python" => "Python",
        "sh" | "bash" | "zsh" | "dash" | "ksh" => "Shell",
        "node" => "JavaScript",
        "ruby" => "Ruby",
        "php" => "PHP",
        _ => return None,
    };
    by_name(name)
}

pub fn by_name(name: &str) -> Option<&'static Language> {
    LANGUAGES.iter().find(|l| l.name.eq_ignore_ascii_case(name))
}
