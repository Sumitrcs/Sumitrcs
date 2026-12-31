//! The Money type: a whole number of paise in an i64.
//!
//! Why not f64? Because 0.1 has no exact binary representation, so
//! 0.1 + 0.2 == 0.30000000000000004 and a ledger built on floats slowly
//! drifts. Counting paise in an integer is exact: 10 + 20 is always 30.
//! An i64 holds up to about 92 lakh crore rupees, enough for most uses,
//! and every operation that could overflow is checked.

use crate::round::{Rounding, div_round};
use std::fmt;
use std::iter::Sum;
use std::ops::{Add, Neg, Sub};
use std::str::FromStr;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]
pub struct Money(i64);

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Error {
    Empty,
    Invalid(String),
    TooManyDecimals(String),
    Overflow,
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        match self {
            Error::Empty => write!(f, "empty amount"),
            Error::Invalid(s) => write!(f, "not an amount: {s:?}"),
            Error::TooManyDecimals(s) => write!(
                f,
                "{s:?} has more than 2 decimal places (paise are the smallest unit)"
            ),
            Error::Overflow => write!(f, "amount too large"),
        }
    }
}

impl std::error::Error for Error {}

/// A decimal number as digits and a scale: "12.5" is (125, 1), meaning 125 / 10^1.
/// Used for amounts and for rates like 12.5%. Accepts commas between digits
/// and an optional ₹ / Rs / Rs. / INR in front.
pub fn parse_decimal(input: &str) -> Result<(i128, u32), Error> {
    let mut s = input.trim();
    if s.is_empty() {
        return Err(Error::Empty);
    }
    let mut negative = false;
    if let Some(rest) = s.strip_prefix('-') {
        negative = true;
        s = rest.trim_start();
    } else if let Some(rest) = s.strip_prefix('+') {
        s = rest.trim_start();
    }
    for prefix in ["₹", "INR", "Rs.", "Rs", "rs.", "rs"] {
        if let Some(rest) = s.strip_prefix(prefix) {
            s = rest.trim_start();
            break;
        }
    }
    let bad = || Error::Invalid(input.trim().to_string());
    let (whole, frac) = match s.split_once('.') {
        Some((w, f)) => (w, f),
        None => (s, ""),
    };
    if whole.is_empty() && frac.is_empty() {
        return Err(bad());
    }
    // Commas may separate digit groups (Indian 1,23,456 or international
    // 123,456) but can't start, end or double up.
    if whole.starts_with(',') || whole.ends_with(',') || whole.contains(",,") {
        return Err(bad());
    }
    let digits: String = whole.chars().filter(|&c| c != ',').collect();
    if !digits.chars().all(|c| c.is_ascii_digit()) || !frac.chars().all(|c| c.is_ascii_digit()) {
        return Err(bad());
    }
    if digits.len() + frac.len() > 30 {
        return Err(Error::Overflow);
    }
    let mut value: i128 = 0;
    for c in digits.chars().chain(frac.chars()) {
        value = value * 10 + (c as u8 - b'0') as i128;
    }
    Ok((if negative { -value } else { value }, frac.len() as u32))
}

impl Money {
    pub const ZERO: Money = Money(0);
    pub const MAX: Money = Money(i64::MAX);

    pub const fn from_paise(paise: i64) -> Money {
        Money(paise)
    }

    pub fn from_rupees(rupees: i64) -> Option<Money> {
        rupees.checked_mul(100).map(Money)
    }

    pub const fn paise(self) -> i64 {
        self.0
    }

    /// Parses an amount with up to 2 decimal places: "1,23,456.78", "₹99", "-0.5".
    pub fn parse(s: &str) -> Result<Money, Error> {
        let (value, scale) = parse_decimal(s)?;
        if scale > 2 {
            return Err(Error::TooManyDecimals(s.trim().to_string()));
        }
        let paise = value * 10i128.pow(2 - scale);
        i64::try_from(paise).map(Money).map_err(|_| Error::Overflow)
    }

    /// Parses an amount with any number of decimals, rounding to paise.
    pub fn parse_rounded(s: &str, mode: Rounding) -> Result<Money, Error> {
        let (value, scale) = parse_decimal(s)?;
        let paise = if scale <= 2 {
            value * 10i128.pow(2 - scale)
        } else {
            div_round(value, 10i128.pow(scale - 2), mode)
        };
        i64::try_from(paise).map(Money).map_err(|_| Error::Overflow)
    }

    pub fn checked_add(self, other: Money) -> Option<Money> {
        self.0.checked_add(other.0).map(Money)
    }

    pub fn checked_sub(self, other: Money) -> Option<Money> {
        self.0.checked_sub(other.0).map(Money)
    }

    pub fn checked_mul(self, n: i64) -> Option<Money> {
        self.0.checked_mul(n).map(Money)
    }

    /// self × num / den, rounded to the paisa. The multiplication is done
    /// in i128 first, so nothing is lost before the single rounding step.
    pub fn mul_div(self, num: i128, den: i128, mode: Rounding) -> Option<Money> {
        let exact = (self.0 as i128).checked_mul(num)?;
        i64::try_from(div_round(exact, den, mode)).ok().map(Money)
    }

    /// `rate` percent of this amount, where rate is a decimal string like "18" or "12.5".
    pub fn percent(self, rate: &str, mode: Rounding) -> Result<Money, Error> {
        let (num, scale) = parse_decimal(rate)?;
        self.mul_div(num, 100 * 10i128.pow(scale), mode)
            .ok_or(Error::Overflow)
    }

    /// Rounds to a whole multiple of `step` paise (100 = nearest rupee).
    pub fn round_to(self, step: i64, mode: Rounding) -> Money {
        Money((div_round(self.0 as i128, step as i128, mode) * step as i128) as i64)
    }

    pub fn is_negative(self) -> bool {
        self.0 < 0
    }

    pub fn abs(self) -> Money {
        Money(self.0.abs())
    }

    /// Whole rupees and the paise left over, both non-negative.
    pub fn rupees_and_paise(self) -> (u64, u64) {
        let p = self.0.unsigned_abs();
        (p / 100, p % 100)
    }
}

impl fmt::Display for Money {
    /// Plain form: "-1234.50". See the format module for ₹ and digit grouping.
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        let (r, p) = self.rupees_and_paise();
        write!(f, "{}{r}.{p:02}", if self.0 < 0 { "-" } else { "" })
    }
}

impl FromStr for Money {
    type Err = Error;
    fn from_str(s: &str) -> Result<Money, Error> {
        Money::parse(s)
    }
}

// The operators panic on overflow (like integer overflow in debug builds,
// but in release too): silently wrapping money would be far worse.
impl Add for Money {
    type Output = Money;
    fn add(self, o: Money) -> Money {
        self.checked_add(o).expect("money overflow")
    }
}

impl Sub for Money {
    type Output = Money;
    fn sub(self, o: Money) -> Money {
        self.checked_sub(o).expect("money overflow")
    }
}

impl Neg for Money {
    type Output = Money;
    fn neg(self) -> Money {
        Money(self.0.checked_neg().expect("money overflow"))
    }
}

impl Sum for Money {
    fn sum<I: Iterator<Item = Money>>(iter: I) -> Money {
        iter.fold(Money::ZERO, |a, b| a + b)
    }
}
