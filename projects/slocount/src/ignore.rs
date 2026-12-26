//! Enough of `.gitignore` to skip what a project doesn't track.
//!
//! Supported: comments (`#`), negation (`!keep.rs`), directory-only patterns
//! (`build/`), anchored patterns (`/target`, `docs/*.html`), and the
//! wildcards `*`, `?`, `[abc]` and `**`.

#[derive(Debug, Clone)]
struct Rule {
    pattern: String,
    negate: bool,
    dir_only: bool,
    /// Has a slash before the end, so it matches the path from the
    /// .gitignore's directory rather than any file name at any depth.
    anchored: bool,
}

/// The rules from one .gitignore file. `base` is the path of its
/// directory, relative to the root being counted ("" for the root).
#[derive(Debug, Clone, Default)]
pub struct Ignore {
    base: String,
    rules: Vec<Rule>,
}

impl Ignore {
    pub fn parse(base: &str, text: &str) -> Ignore {
        let mut rules = Vec::new();
        for line in text.lines() {
            let mut line = line.trim_end();
            if line.is_empty() || line.starts_with('#') {
                continue;
            }
            let negate = line.starts_with('!');
            if negate {
                line = &line[1..];
            }
            let line = line.strip_prefix('\\').unwrap_or(line); // \#file, \!file
            let dir_only = line.ends_with('/');
            let line = line.trim_end_matches('/');
            if line.is_empty() {
                continue;
            }
            let anchored = line.contains('/');
            let pattern = line.trim_start_matches('/').to_string();
            rules.push(Rule {
                pattern,
                negate,
                dir_only,
                anchored,
            });
        }
        Ignore {
            base: base.to_string(),
            rules,
        }
    }

    /// Some(true) if this file says to ignore `path` (relative to the
    /// counting root), Some(false) if it says to keep it, None if it says
    /// nothing. The last matching rule wins, as in git.
    pub fn check(&self, path: &str, is_dir: bool) -> Option<bool> {
        let rel = if self.base.is_empty() {
            path
        } else {
            path.strip_prefix(&self.base)?.strip_prefix('/')?
        };
        let name = rel.rsplit('/').next().unwrap_or(rel);
        let mut verdict = None;
        for rule in &self.rules {
            if rule.dir_only && !is_dir {
                continue;
            }
            let target = if rule.anchored { rel } else { name };
            if glob(rule.pattern.as_bytes(), target.as_bytes()) {
                verdict = Some(!rule.negate);
            }
        }
        verdict
    }
}

/// Matches a gitignore-style glob. `*` and `?` don't match `/`; `**`
/// matches anything, including several directories.
pub fn glob(pattern: &[u8], text: &[u8]) -> bool {
    match pattern.first() {
        None => text.is_empty(),
        Some(b'*') if pattern.get(1) == Some(&b'*') => {
            // "**/" also matches no directories at all: "a/**/b" matches "a/b".
            let rest = &pattern[2..];
            if let Some(after_slash) = rest.strip_prefix(b"/")
                && glob(after_slash, text)
            {
                return true;
            }
            (0..=text.len()).any(|i| glob(rest, &text[i..]))
        }
        Some(b'*') => {
            let rest = &pattern[1..];
            for i in 0..=text.len() {
                if glob(rest, &text[i..]) {
                    return true;
                }
                if i < text.len() && text[i] == b'/' {
                    break;
                }
            }
            false
        }
        Some(b'?') => {
            matches!(text.first(), Some(&c) if c != b'/') && glob(&pattern[1..], &text[1..])
        }
        Some(b'[') => {
            let Some(end) = pattern
                .iter()
                .skip(2)
                .position(|&b| b == b']')
                .map(|p| p + 2)
            else {
                return text.first() == Some(&b'[') && glob(&pattern[1..], &text[1..]);
            };
            let Some(&c) = text.first() else { return false };
            let (negated, set) = match pattern[1] {
                b'!' | b'^' => (true, &pattern[2..end]),
                _ => (false, &pattern[1..end]),
            };
            let mut found = false;
            let mut k = 0;
            while k < set.len() {
                if k + 2 < set.len() && set[k + 1] == b'-' {
                    found |= set[k] <= c && c <= set[k + 2];
                    k += 3;
                } else {
                    found |= set[k] == c;
                    k += 1;
                }
            }
            found != negated && c != b'/' && glob(&pattern[end + 1..], &text[1..])
        }
        Some(&p) => text.first() == Some(&p) && glob(&pattern[1..], &text[1..]),
    }
}
