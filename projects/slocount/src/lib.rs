//! slocount: count lines of code, comments and blanks, per language.

pub mod count;
pub mod ignore;
pub mod lang;

use std::collections::BTreeMap;
use std::fs;
use std::io::{self, Read};
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::thread;

pub use count::{Stats, count};
use ignore::Ignore;
use lang::Language;

/// Folders that are never source code, whatever .gitignore says.
const ALWAYS_SKIP: &[&str] = &[
    ".git",
    ".hg",
    ".svn",
    "node_modules",
    "target",
    "__pycache__",
    ".venv",
    "venv",
];

#[derive(Debug, Clone, Default)]
pub struct Options {
    pub hidden: bool,         // include files and folders starting with "."
    pub no_ignore: bool,      // don't read .gitignore files
    pub exclude: Vec<String>, // extra glob patterns to skip
}

/// The result for one file.
#[derive(Debug, Clone)]
pub struct FileStats {
    pub path: PathBuf,
    pub language: &'static str,
    pub stats: Stats,
}

/// Totals for one language.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct LangTotal {
    pub files: u64,
    pub stats: Stats,
}

/// Finds the files to count under each root, honouring .gitignore files.
pub fn find_files(roots: &[PathBuf], opts: &Options) -> io::Result<Vec<PathBuf>> {
    let exclude = Ignore::parse("", &opts.exclude.join("\n"));
    let mut out = Vec::new();
    for root in roots {
        if root.is_file() {
            out.push(root.clone());
            continue;
        }
        let mut stack: Vec<(PathBuf, String, Vec<Ignore>)> =
            vec![(root.clone(), String::new(), Vec::new())];
        while let Some((dir, rel, mut ignores)) = stack.pop() {
            if !opts.no_ignore
                && let Ok(text) = fs::read_to_string(dir.join(".gitignore"))
            {
                ignores.push(Ignore::parse(&rel, &text));
            }
            let mut entries: Vec<_> = fs::read_dir(&dir)?.filter_map(Result::ok).collect();
            entries.sort_by_key(|e| e.file_name());
            for entry in entries {
                let name = entry.file_name().to_string_lossy().into_owned();
                let Ok(kind) = entry.file_type() else {
                    continue;
                };
                if kind.is_symlink() {
                    continue; // avoids loops, and counting the same file twice
                }
                let is_dir = kind.is_dir();
                let path = if rel.is_empty() {
                    name.clone()
                } else {
                    format!("{rel}/{name}")
                };
                if (name.starts_with('.') && !opts.hidden)
                    || (is_dir && ALWAYS_SKIP.contains(&name.as_str()))
                {
                    continue;
                }
                if exclude.check(&path, is_dir) == Some(true) {
                    continue;
                }
                // Inner .gitignore files are checked last, so they win.
                let ignored = ignores
                    .iter()
                    .filter_map(|ig| ig.check(&path, is_dir))
                    .next_back()
                    .unwrap_or(false);
                if ignored {
                    continue;
                }
                if is_dir {
                    stack.push((entry.path(), path, ignores.clone()));
                } else if kind.is_file() {
                    out.push(entry.path());
                }
            }
        }
    }
    out.sort();
    Ok(out)
}

/// Reads and counts one file. None if it isn't a known language, or looks
/// like a binary file.
pub fn count_file(path: &Path) -> Option<FileStats> {
    let mut bytes = Vec::new();
    fs::File::open(path).ok()?.read_to_end(&mut bytes).ok()?;
    if bytes[..bytes.len().min(8192)].contains(&0) {
        return None; // NUL bytes: binary
    }
    let text = String::from_utf8_lossy(&bytes);
    let name = path.file_name()?.to_string_lossy();
    let first_line = text.lines().next().unwrap_or("");
    let language: &Language = lang::detect(&name, first_line)?;
    Some(FileStats {
        path: path.to_path_buf(),
        language: language.name,
        stats: count(&text, language),
    })
}

/// Counts many files on every CPU core. Each thread takes the next file
/// from a shared counter until none are left.
pub fn count_files(files: &[PathBuf], threads: usize) -> Vec<FileStats> {
    let next = AtomicUsize::new(0);
    let results = Mutex::new(Vec::with_capacity(files.len()));
    thread::scope(|s| {
        for _ in 0..threads.max(1) {
            s.spawn(|| {
                let mut mine = Vec::new();
                loop {
                    let i = next.fetch_add(1, Ordering::Relaxed);
                    let Some(path) = files.get(i) else { break };
                    if let Some(fs) = count_file(path) {
                        mine.push(fs);
                    }
                }
                results.lock().unwrap().extend(mine);
            });
        }
    });
    let mut results = results.into_inner().unwrap();
    results.sort_by(|a, b| a.path.cmp(&b.path));
    results
}

/// Adds the per-file results up by language.
pub fn totals(files: &[FileStats]) -> BTreeMap<&'static str, LangTotal> {
    let mut map: BTreeMap<&'static str, LangTotal> = BTreeMap::new();
    for f in files {
        let t = map.entry(f.language).or_default();
        t.files += 1;
        t.stats.add(f.stats);
    }
    map
}
