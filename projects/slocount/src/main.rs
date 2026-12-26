use std::path::PathBuf;
use std::process::ExitCode;
use std::thread;
use std::time::Instant;

use slocount::{FileStats, LangTotal, Options, Stats, count_files, find_files, lang, totals};

const USAGE: &str = "usage: slocount [options] [PATH ...]

Counts lines of code, comments and blank lines, by language.

options:
  --files            also list every file
  --sort KEY         code (default), lines, comments, blanks, files or name
  --json             machine-readable output
  --hidden           include files and folders whose names start with '.'
  --no-ignore        don't read .gitignore files
  --exclude GLOB     skip matching paths, e.g. --exclude 'tests/*' (repeatable)
  -j N               threads to use (default: all CPU cores)
  --languages        list the languages slocount knows";

struct Args {
    roots: Vec<PathBuf>,
    opts: Options,
    files: bool,
    json: bool,
    sort: String,
    threads: usize,
}

fn parse_args() -> Result<Option<Args>, String> {
    let mut args = Args {
        roots: Vec::new(),
        opts: Options::default(),
        files: false,
        json: false,
        sort: "code".into(),
        threads: thread::available_parallelism().map_or(4, |n| n.get()),
    };
    let mut it = std::env::args().skip(1);
    while let Some(a) = it.next() {
        match a.as_str() {
            "-h" | "--help" => {
                println!("{USAGE}");
                return Ok(None);
            }
            "--languages" => {
                for l in lang::LANGUAGES {
                    let mut names: Vec<String> =
                        l.extensions.iter().map(|e| format!(".{e}")).collect();
                    names.extend(l.filenames.iter().map(|f| f.to_string()));
                    println!("{:<12} {}", l.name, names.join(" "));
                }
                return Ok(None);
            }
            "--files" => args.files = true,
            "--json" => args.json = true,
            "--hidden" => args.opts.hidden = true,
            "--no-ignore" => args.opts.no_ignore = true,
            "--exclude" => args
                .opts
                .exclude
                .push(it.next().ok_or("--exclude needs a pattern")?),
            "--sort" => {
                let key = it.next().ok_or("--sort needs a key")?;
                if !["code", "lines", "comments", "blanks", "files", "name"].contains(&key.as_str())
                {
                    return Err(format!("unknown sort key {key:?}"));
                }
                args.sort = key;
            }
            "-j" => {
                let n = it.next().ok_or("-j needs a number")?;
                args.threads = n
                    .parse()
                    .ok()
                    .filter(|&n| n > 0)
                    .ok_or(format!("-j needs a positive number, got {n:?}"))?;
            }
            s if s.starts_with('-') && s.len() > 1 => return Err(format!("unknown option {s}")),
            path => args.roots.push(PathBuf::from(path)),
        }
    }
    if args.roots.is_empty() {
        args.roots.push(PathBuf::from("."));
    }
    for r in &args.roots {
        if !r.exists() {
            return Err(format!("{}: no such file or directory", r.display()));
        }
    }
    Ok(Some(args))
}

/// 1234567 → "1,234,567"
fn commas(n: u64) -> String {
    let digits = n.to_string();
    let mut out = String::new();
    for (i, c) in digits.chars().enumerate() {
        if i > 0 && (digits.len() - i).is_multiple_of(3) {
            out.push(',');
        }
        out.push(c);
    }
    out
}

fn json_escape(s: &str) -> String {
    let mut out = String::new();
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out
}

fn stats_json(s: &Stats) -> String {
    format!(
        "\"lines\": {}, \"code\": {}, \"comments\": {}, \"blanks\": {}",
        s.lines(),
        s.code,
        s.comments,
        s.blanks
    )
}

fn print_json(rows: &[(&str, LangTotal)], total: &LangTotal, files: Option<&[FileStats]>) {
    println!("{{");
    println!("  \"languages\": [");
    for (i, (name, t)) in rows.iter().enumerate() {
        let comma = if i + 1 < rows.len() { "," } else { "" };
        println!(
            "    {{\"language\": \"{}\", \"files\": {}, {}}}{comma}",
            json_escape(name),
            t.files,
            stats_json(&t.stats)
        );
    }
    print!(
        "  ],\n  \"total\": {{\"files\": {}, {}}}",
        total.files,
        stats_json(&total.stats)
    );
    if let Some(files) = files {
        println!(",\n  \"files\": [");
        for (i, f) in files.iter().enumerate() {
            let comma = if i + 1 < files.len() { "," } else { "" };
            println!(
                "    {{\"path\": \"{}\", \"language\": \"{}\", {}}}{comma}",
                json_escape(&f.path.display().to_string()),
                f.language,
                stats_json(&f.stats)
            );
        }
        print!("  ]");
    }
    println!("\n}}");
}

fn main() -> ExitCode {
    let args = match parse_args() {
        Ok(Some(a)) => a,
        Ok(None) => return ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("slocount: {e}\n\n{USAGE}");
            return ExitCode::from(2);
        }
    };
    let started = Instant::now();
    let paths = match find_files(&args.roots, &args.opts) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("slocount: {e}");
            return ExitCode::FAILURE;
        }
    };
    let files = count_files(&paths, args.threads);
    let by_lang = totals(&files);
    let mut rows: Vec<(&str, LangTotal)> = by_lang.into_iter().collect();
    let key = |t: &LangTotal| match args.sort.as_str() {
        "lines" => t.stats.lines(),
        "comments" => t.stats.comments,
        "blanks" => t.stats.blanks,
        "files" => t.files,
        _ => t.stats.code,
    };
    if args.sort != "name" {
        rows.sort_by(|a, b| key(&b.1).cmp(&key(&a.1)).then(a.0.cmp(b.0)));
    }
    let mut total = LangTotal::default();
    for (_, t) in &rows {
        total.files += t.files;
        total.stats.add(t.stats);
    }

    if args.json {
        print_json(&rows, &total, args.files.then_some(files.as_slice()));
        return ExitCode::SUCCESS;
    }

    let header = format!(
        "{:<12} {:>7} {:>10} {:>10} {:>10} {:>10}",
        "Language", "Files", "Lines", "Code", "Comments", "Blanks"
    );
    let rule = "-".repeat(header.len());
    let row = |name: &str, t: &LangTotal| {
        format!(
            "{:<12} {:>7} {:>10} {:>10} {:>10} {:>10}",
            name,
            commas(t.files),
            commas(t.stats.lines()),
            commas(t.stats.code),
            commas(t.stats.comments),
            commas(t.stats.blanks)
        )
    };
    println!("{header}\n{rule}");
    for (name, t) in &rows {
        println!("{}", row(name, t));
    }
    println!("{rule}\n{}", row("Total", &total));
    if args.files {
        println!();
        for f in &files {
            let s = f.stats;
            println!(
                "{:>7} code {:>6} comments {:>6} blanks  {}",
                commas(s.code),
                commas(s.comments),
                commas(s.blanks),
                f.path.display()
            );
        }
    }
    let skipped = paths.len() - files.len();
    let secs = started.elapsed().as_secs_f64();
    eprintln!(
        "\n{} files counted, {} skipped (unknown type or binary), in {:.2}s",
        commas(files.len() as u64),
        commas(skipped as u64),
        secs
    );
    ExitCode::SUCCESS
}
