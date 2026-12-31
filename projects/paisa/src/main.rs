use paisa::format::{format, short};
use paisa::gst::{self, Supply};
use paisa::{Grouping, Money, Rounding, allocate, words};
use std::process::ExitCode;

const USAGE: &str = "\
usage: paisa <command> [args]

  fmt AMOUNT [--intl] [--short]     ₹1,23,456.78 (lakh/crore), or 123,456.78 with --intl
  words AMOUNT [--intl]             amount in words, cheque style
  split AMOUNT N                    N equal shares that add up exactly
  split AMOUNT --ratio 50:30:20     shares in proportion
  gst AMOUNT --rate R [--inclusive] [--inter] [--round-off]
                                    CGST/SGST (or IGST) breakup of an invoice line
  round AMOUNT                      an amount with extra decimals, in every rounding mode
  sum AMOUNT...                     add amounts exactly (and see what floats would say)
";

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match run(&args) {
        Ok(out) => {
            print!("{out}");
            ExitCode::SUCCESS
        }
        Err(e) if e.is_empty() => {
            eprint!("{USAGE}");
            ExitCode::from(2)
        }
        Err(e) => {
            eprintln!("paisa: {e}");
            ExitCode::from(1)
        }
    }
}

fn flag(args: &[String], name: &str) -> bool {
    args.iter().any(|a| a == name)
}

fn option<'a>(args: &'a [String], name: &str) -> Option<&'a str> {
    args.iter()
        .position(|a| a == name)
        .and_then(|i| args.get(i + 1))
        .map(|s| s.as_str())
}

fn positional(args: &[String]) -> Vec<&str> {
    let mut out = Vec::new();
    let mut skip = false;
    for a in args {
        if skip {
            skip = false;
        } else if a == "--rate" || a == "--ratio" {
            skip = true;
        } else if !a.starts_with("--") {
            out.push(a.as_str());
        }
    }
    out
}

fn amount(s: Option<&&str>) -> Result<Money, String> {
    let s = s.ok_or_else(String::new)?;
    Money::parse(s).map_err(|e| e.to_string())
}

fn run(args: &[String]) -> Result<String, String> {
    let (cmd, rest) = args.split_first().ok_or_else(String::new)?;
    let pos = positional(rest);
    let grouping = if flag(rest, "--intl") {
        Grouping::International
    } else {
        Grouping::Indian
    };
    let mut out = String::new();
    match cmd.as_str() {
        "fmt" => {
            let m = amount(pos.first())?;
            out = if flag(rest, "--short") {
                short(m)
            } else {
                format(m, grouping, true)
            } + "\n";
        }
        "words" => out = words::amount(amount(pos.first())?, grouping) + "\n",
        "split" => {
            let total = amount(pos.first())?;
            let weights: Vec<u64> = match option(rest, "--ratio") {
                Some(r) => r
                    .split(':')
                    .map(|w| w.trim().parse().map_err(|_| format!("bad ratio {r:?}")))
                    .collect::<Result<_, _>>()?,
                None => {
                    let n: usize = pos
                        .get(1)
                        .ok_or_else(String::new)?
                        .parse()
                        .map_err(|_| "N must be a whole number".to_string())?;
                    if n == 0 || n > 10_000 {
                        return Err("N must be between 1 and 10000".into());
                    }
                    vec![1; n]
                }
            };
            let shares = allocate(total, &weights).ok_or("the ratio can't be all zeros")?;
            for (i, (s, w)) in shares.iter().zip(&weights).enumerate() {
                out += &format!(
                    "{:>4}  {:>16}   (weight {w})\n",
                    i + 1,
                    format(*s, grouping, true)
                );
            }
            let sum: Money = shares.iter().copied().sum();
            out += &format!(
                "{:>4}  {:>16}   = {}\n",
                "sum",
                format(sum, grouping, true),
                format(total, grouping, true)
            );
        }
        "gst" => {
            let m = amount(pos.first())?;
            let rate = option(rest, "--rate").ok_or("--rate is required, e.g. --rate 18")?;
            let supply = if flag(rest, "--inter") {
                Supply::InterState
            } else {
                Supply::IntraState
            };
            let b = if flag(rest, "--inclusive") {
                gst::inclusive(m, rate, supply)
            } else {
                gst::exclusive(m, rate, supply)
            }
            .map_err(|e| e.to_string())?;
            let line =
                |label: &str, v: Money| format!("{label:<22}{:>16}\n", format(v, grouping, true));
            out += &line("Taxable value", b.taxable);
            let half = half_rate(rate);
            match supply {
                Supply::IntraState => {
                    out += &line(&format!("CGST @ {half}%"), b.cgst);
                    out += &line(&format!("SGST @ {half}%"), b.sgst);
                }
                Supply::InterState => out += &line(&format!("IGST @ {rate}%"), b.igst),
            }
            if flag(rest, "--round-off") {
                let (rounded, adj) = gst::round_off(b.total);
                out += &line("Round off", adj);
                out += &line("Total", rounded);
                out += &format!("{}\n", words::amount(rounded, grouping));
            } else {
                out += &line("Total", b.total);
            }
        }
        "round" => {
            let s = pos.first().ok_or_else(String::new)?;
            for mode in Rounding::ALL {
                let m = Money::parse_rounded(s, mode).map_err(|e| e.to_string())?;
                out += &format!("{:<10} {}\n", mode.to_string(), m);
            }
        }
        "sum" => {
            if pos.is_empty() {
                return Err(String::new());
            }
            let mut total = Money::ZERO;
            let mut float = 0.0f64;
            for s in &pos {
                let m = Money::parse(s).map_err(|e| e.to_string())?;
                total = total.checked_add(m).ok_or("amount too large")?;
                float += s
                    .replace(['₹', ','], "")
                    .trim()
                    .parse::<f64>()
                    .unwrap_or(m.paise() as f64 / 100.0);
            }
            out += &format!("exact: {}\n", format(total, grouping, true));
            out += &format!(
                "f64:   {float:?}{}\n",
                if float == total.paise() as f64 / 100.0 {
                    ""
                } else {
                    "   <- floating point drift"
                }
            );
        }
        _ => return Err(String::new()),
    }
    Ok(out)
}

/// "18" -> "9", "5" -> "2.5", "0.25" -> "0.125".
fn half_rate(rate: &str) -> String {
    match paisa::money::parse_decimal(rate) {
        Ok((num, scale)) => {
            let (num, scale) = (num * 5, scale + 1); // num/10^scale / 2 = num*5/10^(scale+1)
            let s = format!("{:0>width$}", num, width = scale as usize + 1);
            let (w, f) = s.split_at(s.len() - scale as usize);
            let f = f.trim_end_matches('0');
            if f.is_empty() {
                w.to_string()
            } else {
                format!("{w}.{f}")
            }
        }
        Err(_) => rate.to_string(),
    }
}
