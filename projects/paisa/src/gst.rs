//! GST breakups for an invoice line.
//!
//! Within a state (intra-state supply), the tax is split equally into
//! Central GST and State GST: 18% becomes 9% CGST + 9% SGST. Between states
//! it's all Integrated GST (IGST). Invoices print CGST and SGST as equal
//! amounts, so each half is computed and rounded on its own.

use crate::money::{Error, Money, parse_decimal};
use crate::round::Rounding;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Supply {
    IntraState,
    InterState,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Breakup {
    pub taxable: Money,
    pub cgst: Money,
    pub sgst: Money,
    pub igst: Money,
    pub total: Money,
}

impl Breakup {
    pub fn tax(&self) -> Money {
        self.cgst + self.sgst + self.igst
    }
}

/// The rate as a fraction: "18" -> 18/100, "0.25" -> 25/10000.
fn rate_fraction(rate: &str) -> Result<(i128, i128), Error> {
    let (num, scale) = parse_decimal(rate)?;
    if !(0..=100 * 10i128.pow(scale)).contains(&num) {
        return Err(Error::Invalid(format!("GST rate {rate}")));
    }
    Ok((num, 100 * 10i128.pow(scale)))
}

/// Tax added on top of a price that doesn't include it.
pub fn exclusive(taxable: Money, rate: &str, supply: Supply) -> Result<Breakup, Error> {
    let (num, den) = rate_fraction(rate)?;
    let half_up = Rounding::HalfUp;
    let (cgst, sgst, igst) = match supply {
        Supply::IntraState => {
            let half = taxable
                .mul_div(num, den * 2, half_up)
                .ok_or(Error::Overflow)?;
            (half, half, Money::ZERO)
        }
        Supply::InterState => (
            Money::ZERO,
            Money::ZERO,
            taxable.mul_div(num, den, half_up).ok_or(Error::Overflow)?,
        ),
    };
    let total = taxable
        .checked_add(cgst)
        .and_then(|t| t.checked_add(sgst))
        .and_then(|t| t.checked_add(igst))
        .ok_or(Error::Overflow)?;
    Ok(Breakup {
        taxable,
        cgst,
        sgst,
        igst,
        total,
    })
}

/// Works backwards from a price that already includes GST (an MRP, say).
/// The total stays exactly what the customer pays; the taxable value
/// absorbs any rounding paisa.
///
/// ```text
/// taxable = total × 100 / (100 + rate)
/// ```
pub fn inclusive(total: Money, rate: &str, supply: Supply) -> Result<Breakup, Error> {
    let (num, den) = rate_fraction(rate)?;
    let half_up = Rounding::HalfUp;
    let taxable_guess = total
        .mul_div(den, den + num, half_up)
        .ok_or(Error::Overflow)?;
    let b = exclusive(taxable_guess, rate, supply)?;
    let taxable = total.checked_sub(b.tax()).ok_or(Error::Overflow)?;
    Ok(Breakup {
        taxable,
        total,
        ..b
    })
}

/// Rounds an invoice total to the nearest rupee, as most invoices do, and
/// returns (rounded total, round-off line). The round-off can be negative.
pub fn round_off(total: Money) -> (Money, Money) {
    let rounded = total.round_to(100, Rounding::HalfUp);
    (rounded, rounded - total)
}
