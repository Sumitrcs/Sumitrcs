//! Sorting a file's lines into code, comments and blanks.
//!
//! The obvious approach, "a line starting with // is a comment", goes wrong
//! quickly:
//!
//! ```text
//! let url = "http://example.com";   // code: the // is inside a string
//! x = 1; /* note */                 // code: there is code before the comment
//! /* a comment that
//!    runs over lines */             // both lines are comments
//! ```
//!
//! So each file is read by a small state machine that remembers, from one
//! line to the next, whether it is inside a block comment (and how deeply,
//! for languages where they nest) or inside a string that spans lines.

use crate::lang::{Language, Quote};

#[derive(Debug, Default, Clone, Copy, PartialEq, Eq)]
pub struct Stats {
    pub code: u64,
    pub comments: u64,
    pub blanks: u64,
}

impl Stats {
    pub fn lines(&self) -> u64 {
        self.code + self.comments + self.blanks
    }

    pub fn add(&mut self, other: Stats) {
        self.code += other.code;
        self.comments += other.comments;
        self.blanks += other.blanks;
    }
}

#[derive(Debug, Clone, Copy)]
enum State {
    Code,
    /// Inside a block comment; `depth` > 1 only for nested comments.
    Block {
        which: usize,
        depth: u32,
    },
    /// Inside a string literal.
    Str(Quote),
}

/// Counts the lines of `text`, written in `lang`.
pub fn count(text: &str, lang: &Language) -> Stats {
    let mut stats = Stats::default();
    let mut state = State::Code;
    for line in text.lines() {
        // A line that starts inside a string is code, even if it is blank:
        // it's part of a value the program uses.
        let started_in_string = matches!(state, State::Str(_));
        let (has_code, has_comment) = scan_line(line.as_bytes(), lang, &mut state);
        if has_code || started_in_string {
            stats.code += 1;
        } else if has_comment {
            stats.comments += 1;
        } else {
            stats.blanks += 1;
        }
        // A string that can't span lines ends at the end of the line, unless
        // the line ends with a backslash (C's line continuation).
        if let State::Str(quote) = state
            && !quote.multiline
            && !line.trim_end().ends_with('\\')
        {
            state = State::Code;
        }
    }
    stats
}

/// Scans one line, updating `state`. Returns (has code, has comment).
fn scan_line(line: &[u8], lang: &Language, state: &mut State) -> (bool, bool) {
    let mut has_code = false;
    let mut has_comment = false;
    let mut i = 0;
    while i < line.len() {
        let rest = &line[i..];
        match *state {
            State::Block { which, depth } => {
                has_comment = true;
                let (open, close) = lang.block_comments[which];
                if rest.starts_with(close.as_bytes()) {
                    i += close.len();
                    *state = if depth > 1 {
                        State::Block {
                            which,
                            depth: depth - 1,
                        }
                    } else {
                        State::Code
                    };
                } else if lang.nested && rest.starts_with(open.as_bytes()) {
                    i += open.len();
                    *state = State::Block {
                        which,
                        depth: depth + 1,
                    };
                } else {
                    i += 1;
                }
            }
            State::Str(quote) => {
                has_code = true;
                if quote.escapes && rest[0] == b'\\' {
                    i += 2; // skip the escaped character, whatever it is
                } else if rest.starts_with(quote.close.as_bytes()) {
                    i += quote.close.len();
                    *state = State::Code;
                } else {
                    i += 1;
                }
            }
            State::Code => {
                let c = rest[0];
                if c.is_ascii_whitespace() {
                    i += 1;
                } else if lang
                    .line_comments
                    .iter()
                    .any(|m| rest.starts_with(m.as_bytes()))
                {
                    has_comment = true;
                    break; // the rest of the line is a comment
                } else if let Some(which) = lang
                    .block_comments
                    .iter()
                    .position(|(open, _)| rest.starts_with(open.as_bytes()))
                {
                    has_comment = true;
                    i += lang.block_comments[which].0.len();
                    *state = State::Block { which, depth: 1 };
                } else if let Some(quote) = lang
                    .quotes
                    .iter()
                    .find(|q| rest.starts_with(q.open.as_bytes()))
                {
                    has_code = true;
                    i += quote.open.len();
                    *state = State::Str(*quote);
                } else if c == b'\'' && lang.char_literals {
                    // 'a' or '\n' is a character literal: skip it whole, so
                    // '"' doesn't start a string. Otherwise it's a Rust
                    // lifetime ('a) or a C++ digit separator: plain code.
                    has_code = true;
                    i += char_literal_len(rest).unwrap_or(1);
                } else {
                    has_code = true;
                    i += 1;
                }
            }
        }
    }
    (has_code, has_comment)
}

/// The length of a character literal at the start of `s`, if there is one:
/// `'x'`, `'\n'`, `'\''`, `'\u{1F600}'`, or a multi-byte UTF-8 character.
fn char_literal_len(s: &[u8]) -> Option<usize> {
    debug_assert_eq!(s.first(), Some(&b'\''));
    if s.get(1) == Some(&b'\\') {
        // An escape: find the closing quote within a short distance.
        let end = s.iter().skip(3).position(|&b| b == b'\'')? + 3;
        return (end <= 12).then_some(end + 1);
    }
    // One character, which may be several bytes long in UTF-8.
    let first = *s.get(1)?;
    let width = match first {
        0x00..=0x7f => 1,
        0xc0..=0xdf => 2,
        0xe0..=0xef => 3,
        _ => 4,
    };
    (s.get(1 + width) == Some(&b'\'') && first != b'\'').then_some(width + 2)
}
