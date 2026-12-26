use std::fs;
use std::path::{Path, PathBuf};

use slocount::{Options, count_files, find_files, totals};

fn tree(files: &[(&str, &str)]) -> PathBuf {
    let dir = std::env::temp_dir().join(format!(
        "slocount-test-{}-{}",
        std::process::id(),
        files.len()
    ));
    let _ = fs::remove_dir_all(&dir);
    for (path, text) in files {
        let p = dir.join(path);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(p, text).unwrap();
    }
    dir
}

fn names(root: &Path, files: &[PathBuf]) -> Vec<String> {
    files
        .iter()
        .map(|p| {
            p.strip_prefix(root)
                .unwrap()
                .to_string_lossy()
                .replace('\\', "/")
        })
        .collect()
}

#[test]
fn walks_respecting_gitignore_hidden_and_always_skipped_folders() {
    let root = tree(&[
        ("src/main.rs", "fn main() {}\n"),
        ("src/gen.rs", "// generated\n"),
        ("src/.gitignore", "gen.rs\n"),
        (".gitignore", "*.log\n/out/\n!important.log\n"),
        ("app.log", "x\n"),
        ("important.log", "x\n"),
        ("out/a.js", "x\n"),
        ("lib/out/b.js", "x\n"),
        (".hidden/c.py", "x\n"),
        ("node_modules/pkg/index.js", "x\n"),
        ("target/debug/x.rs", "x\n"),
        ("README.md", "# hi\n"),
    ]);
    let files = find_files(std::slice::from_ref(&root), &Options::default()).unwrap();
    assert_eq!(
        names(&root, &files),
        ["README.md", "important.log", "lib/out/b.js", "src/main.rs"]
    );

    let all = find_files(
        std::slice::from_ref(&root),
        &Options {
            hidden: true,
            no_ignore: true,
            exclude: vec!["*.md".into()],
        },
    )
    .unwrap();
    let all = names(&root, &all);
    assert!(
        all.contains(&".hidden/c.py".to_string())
            && all.contains(&"src/gen.rs".to_string())
            && all.contains(&"app.log".to_string())
    );
    assert!(
        !all.contains(&"README.md".to_string())
            && !all.iter().any(|p| p.starts_with("node_modules"))
    );
    fs::remove_dir_all(root).unwrap();
}

#[test]
fn counts_in_parallel_and_skips_binary_and_unknown_files() {
    let mut files: Vec<(String, String)> = (0..50)
        .map(|i| (format!("f{i}.py"), "# c\nx = 1\n\n".repeat(i + 1)))
        .collect();
    files.push(("data.bin.c".into(), "int\0x;".into()));
    files.push(("notes.txt".into(), "words\n".into()));
    let refs: Vec<(&str, &str)> = files
        .iter()
        .map(|(a, b)| (a.as_str(), b.as_str()))
        .collect();
    let root = tree(&refs);
    let paths = find_files(std::slice::from_ref(&root), &Options::default()).unwrap();
    assert_eq!(paths.len(), 52);
    for threads in [1, 3, 16] {
        let counted = count_files(&paths, threads);
        assert_eq!(counted.len(), 50, "binary and .txt files are skipped");
        let t = totals(&counted);
        let py = &t["Python"];
        assert_eq!(py.files, 50);
        // 1 + 2 + ... + 50 = 1275 repetitions of (comment, code, blank).
        assert_eq!(
            (py.stats.code, py.stats.comments, py.stats.blanks),
            (1275, 1275, 1275)
        );
    }
    fs::remove_dir_all(root).unwrap();
}
