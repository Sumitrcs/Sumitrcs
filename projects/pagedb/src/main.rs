use std::io::{self, BufRead, Write};
use std::process::ExitCode;
use std::time::Instant;

use pagedb::{Db, Error, show};

const USAGE: &str = "\
usage: pagedb FILE                      interactive prompt
       pagedb FILE COMMAND [ARGS...]    run one command

commands:
  set KEY VALUE        insert or replace a key
  get KEY              print a key's value
  del KEY              delete a key
  scan [FROM [TO]]     list keys from FROM (inclusive) to TO (exclusive)
  count                number of keys
  stats                tree height, pages, fill
  check                verify the tree's structure
  dump                 draw the tree (for small databases)
  bench [N]            insert and read N random keys (default 100,000)

Use quotes for keys or values with spaces: set \"city:Pune\" \"Maharashtra, India\"";

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let Some(path) = args.first() else {
        eprintln!("{USAGE}");
        return ExitCode::from(2);
    };
    if path == "-h" || path == "--help" {
        println!("{USAGE}");
        return ExitCode::SUCCESS;
    }
    let mut db = match Db::open(path) {
        Ok(db) => db,
        Err(e) => {
            eprintln!("pagedb: {path}: {e}");
            return ExitCode::FAILURE;
        }
    };
    let result = if args.len() > 1 {
        run(&mut db, &args[1..]).map(|_| ())
    } else {
        repl(&mut db)
    };
    let result = result.and_then(|()| db.flush());
    match result {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("pagedb: {e}");
            ExitCode::FAILURE
        }
    }
}

fn repl(db: &mut Db) -> Result<(), Error> {
    let stdin = io::stdin();
    let interactive = std::io::IsTerminal::is_terminal(&stdin);
    if interactive {
        println!(
            "pagedb: {} keys. Type 'help' for commands, Ctrl-D to quit.",
            db.len()
        );
    }
    loop {
        if interactive {
            print!("> ");
            io::stdout().flush()?;
        }
        let mut line = String::new();
        if stdin.lock().read_line(&mut line)? == 0 {
            return Ok(());
        }
        let words = match split_words(&line) {
            Ok(w) => w,
            Err(e) => {
                println!("error: {e}");
                continue;
            }
        };
        match words.first().map(String::as_str) {
            None => continue,
            Some("quit" | "exit") => return Ok(()),
            Some("help") => println!(
                "{}",
                USAGE.split("commands:").nth(1).unwrap_or("").trim_end()
            ),
            Some(_) => match run(db, &words) {
                Ok(()) => {}
                Err(Error::Io(e)) => return Err(Error::Io(e)),
                Err(e) => println!("error: {e}"),
            },
        }
    }
}

// Splits a command line into words; double quotes group words with spaces.
fn split_words(line: &str) -> Result<Vec<String>, String> {
    let mut words = Vec::new();
    let mut chars = line.trim().chars().peekable();
    while let Some(&c) = chars.peek() {
        if c.is_whitespace() {
            chars.next();
        } else if c == '"' {
            chars.next();
            let mut w = String::new();
            loop {
                match chars.next() {
                    Some('"') => break,
                    Some('\\') => w.extend(chars.next()),
                    Some(c) => w.push(c),
                    None => return Err("missing closing quote".into()),
                }
            }
            words.push(w);
        } else {
            let mut w = String::new();
            while let Some(&c) = chars.peek() {
                if c.is_whitespace() {
                    break;
                }
                w.push(c);
                chars.next();
            }
            words.push(w);
        }
    }
    Ok(words)
}

fn run(db: &mut Db, words: &[String]) -> Result<(), Error> {
    let arg = |i: usize| words.get(i).map(|s| s.as_bytes());
    let need = |n: usize, usage: &str| -> Result<(), Error> {
        if words.len() == n {
            Ok(())
        } else {
            Err(Error::Io(io::Error::new(
                io::ErrorKind::InvalidInput,
                format!("usage: {usage}"),
            )))
        }
    };
    match words[0].as_str() {
        "set" => {
            need(3, "set KEY VALUE")?;
            match db.put(arg(1).unwrap(), arg(2).unwrap())? {
                Some(old) => println!("updated (was {})", show(&old)),
                None => println!("ok"),
            }
        }
        "get" => {
            need(2, "get KEY")?;
            match db.get(arg(1).unwrap())? {
                Some(v) => println!("{}", show(&v)),
                None => println!("(not found)"),
            }
        }
        "del" => {
            need(2, "del KEY")?;
            match db.delete(arg(1).unwrap())? {
                Some(_) => println!("deleted"),
                None => println!("(not found)"),
            }
        }
        "scan" => {
            if words.len() > 3 {
                need(3, "scan [FROM [TO]]")?;
            }
            let rows = db.scan(arg(1), arg(2), usize::MAX)?;
            for (k, v) in &rows {
                println!("{} = {}", show(k), show(v));
            }
            println!("({} keys)", rows.len());
        }
        "count" => println!("{}", db.len()),
        "stats" => {
            let s = db.stats()?;
            println!("keys:           {}", s.keys);
            println!("tree height:    {}", s.height);
            println!("leaf pages:     {}", s.leaf_pages);
            println!("internal pages: {}", s.internal_pages);
            println!(
                "file:           {} pages of {} bytes",
                s.file_pages,
                pagedb::PAGE_SIZE
            );
            println!("leaf fill:      {:.0}%", s.leaf_fill);
        }
        "check" => {
            db.check()?;
            println!("ok: {} keys, all B+tree rules hold", db.len());
        }
        "dump" => print!("{}", db.dump()?),
        "bench" => {
            let n = match words.get(1) {
                Some(s) => s
                    .replace('_', "")
                    .parse()
                    .map_err(|_| Error::Corrupt(format!("not a number: {s}")))?,
                None => 100_000,
            };
            bench(db, n)?;
        }
        other => {
            return Err(Error::Io(io::Error::new(
                io::ErrorKind::InvalidInput,
                format!("unknown command {other:?} (try help)"),
            )));
        }
    }
    Ok(())
}

fn bench(db: &mut Db, n: u64) -> Result<(), Error> {
    // xorshift: a tiny random number generator, seeded so runs are repeatable
    let mut x: u64 = 0x2545_f491_4f6c_dd1d;
    let mut next = move || {
        x ^= x << 13;
        x ^= x >> 7;
        x ^= x << 17;
        x
    };
    let keys: Vec<String> = (0..n).map(|_| format!("user:{:016x}", next())).collect();
    let start = Instant::now();
    for (i, k) in keys.iter().enumerate() {
        db.put(k.as_bytes(), format!("value {i}").as_bytes())?;
    }
    db.flush()?;
    let write = start.elapsed().as_secs_f64();
    let start = Instant::now();
    let mut found = 0;
    for k in &keys {
        found += db.get(k.as_bytes())?.is_some() as u64;
    }
    let read = start.elapsed().as_secs_f64();
    let s = db.stats()?;
    println!(
        "inserted {n} random keys in {write:.2} s ({:.0} per second, including the final fsync)",
        n as f64 / write
    );
    println!(
        "read them back in {read:.2} s ({:.0} per second); found {found}",
        n as f64 / read
    );
    println!(
        "tree height {}, {} pages ({:.1} MiB), leaves {:.0}% full",
        s.height,
        s.file_pages,
        s.file_pages as f64 * pagedb::PAGE_SIZE as f64 / 1048576.0,
        s.leaf_fill
    );
    Ok(())
}
