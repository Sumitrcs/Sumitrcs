//! Rounding: what to do with the part of a paisa that doesn't fit.
//!
//! Dividing ₹10.00 by 3 gives 333.333... paise. Money has to be a whole
//! number of paise, so something must decide where the extra third goes.
//! Each mode is a different rule, and laws, banks and tax departments each
//! pick one.

use std::fmt;
use std::str::FromStr;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Rounding {
    /// 2.5 -> 3, -2.5 -> -3. What most people learn at school, and what GST
    /// invoices use.
    HalfUp,
    /// 2.5 -> 2, 3.5 -> 4: ties go to the even neighbour, so over many
    /// roundings the errors cancel out instead of always pushing upwards.
    /// Also called banker's rounding; IEEE 754 and Python's round() use it.
    HalfEven,
    /// 2.5 -> 2, -2.5 -> -2.
    HalfDown,
    /// Always away from zero: 2.1 -> 3.
    Up,
    /// Always towards zero (truncate): 2.9 -> 2.
    Down,
    /// Always towards +infinity: 2.1 -> 3, -2.9 -> -2.
    Ceiling,
    /// Always towards -infinity: 2.9 -> 2, -2.1 -> -3.
    Floor,
}

impl Rounding {
    pub const ALL: [Rounding; 7] = [
        Rounding::HalfUp,
        Rounding::HalfEven,
        Rounding::HalfDown,
        Rounding::Up,
        Rounding::Down,
        Rounding::Ceiling,
        Rounding::Floor,
    ];
}

impl fmt::Display for Rounding {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        let name = match self {
            Rounding::HalfUp => "half-up",
            Rounding::HalfEven => "half-even",
            Rounding::HalfDown => "half-down",
            Rounding::Up => "up",
            Rounding::Down => "down",
            Rounding::Ceiling => "ceiling",
            Rounding::Floor => "floor",
        };
        f.write_str(name)
    }
}

impl FromStr for Rounding {
    type Err = String;
    fn from_str(s: &str) -> Result<Self, String> {
        Rounding::ALL
            .into_iter()
            .find(|r| r.to_string() == s.to_ascii_lowercase())
            .ok_or_else(|| format!("unknown rounding mode {s:?} (try half-up, half-even, half-down, up, down, ceiling or floor)"))
    }
}

/// Divides `n` by `d` (d != 0) and rounds the result to a whole number.
///
/// Integer division in Rust truncates towards zero, which gives the
/// quotient and the remainder. The remainder decides everything: is it
/// zero, less than half of `d`, exactly half, or more?
pub fn div_round(n: i128, d: i128, mode: Rounding) -> i128 {
    assert!(d != 0, "division by zero");
    let (n, d) = if d < 0 { (-n, -d) } else { (n, d) };
    let q = n / d; // truncated towards zero
    let r = n % d; // has the same sign as n
    if r == 0 {
        return q;
    }
    let negative = n < 0;
    let away = if negative { q - 1 } else { q + 1 }; // the next whole number away from zero
    // Compare |r| with d/2 without dividing: |r| * 2 versus d.
    let twice = r.abs() * 2;
    let half = twice.cmp(&d);
    use std::cmp::Ordering::*;
    let go_away = match mode {
        Rounding::Up => true,
        Rounding::Down => false,
        Rounding::Ceiling => !negative,
        Rounding::Floor => negative,
        Rounding::HalfUp => half != Less,
        Rounding::HalfDown => half == Greater,
        Rounding::HalfEven => half == Greater || (half == Equal && q % 2 != 0),
    };
    if go_away { away } else { q }
}
