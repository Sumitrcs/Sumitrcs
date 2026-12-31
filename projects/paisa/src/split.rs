//! Splitting an amount without losing (or inventing) a paisa.
//!
//! ₹100 split three ways is 33.333... each. Rounding every share gives
//! 33.33 × 3 = 99.99, and a paisa vanishes. Rounding up gives 100.02.
//! The fix is the largest remainder method (Hamilton's method, also used to
//! share out seats in parliaments): give everyone the rounded-down share,
//! then hand the leftover paise, one each, to the shares that lost the most.

use crate::money::Money;

/// Splits `total` in proportion to `weights`. The shares always add up to
/// exactly `total`. Leftover paise go to the largest remainders; ties go to
/// the earlier share. Returns None if there are no weights or they're all 0.
pub fn allocate(total: Money, weights: &[u64]) -> Option<Vec<Money>> {
    let sum: u128 = weights.iter().map(|&w| w as u128).sum();
    if sum == 0 {
        return None;
    }
    let negative = total.is_negative();
    let t = total.paise().unsigned_abs() as u128;

    let mut shares = Vec::with_capacity(weights.len());
    let mut remainders = Vec::with_capacity(weights.len());
    for (i, &w) in weights.iter().enumerate() {
        let exact = t * w as u128; // the share is exact / sum paise
        shares.push(exact / sum);
        remainders.push((exact % sum, i));
    }
    let mut leftover = t - shares.iter().sum::<u128>(); // always < number of shares
    remainders.sort_by(|a, b| b.0.cmp(&a.0).then(a.1.cmp(&b.1)));
    for &(_, i) in &remainders {
        if leftover == 0 {
            break;
        }
        shares[i] += 1;
        leftover -= 1;
    }
    Some(
        shares
            .into_iter()
            .map(|s| {
                let p = s as i64;
                Money::from_paise(if negative { -p } else { p })
            })
            .collect(),
    )
}

/// Splits `total` into `n` shares that differ by at most one paisa.
pub fn split_even(total: Money, n: usize) -> Option<Vec<Money>> {
    allocate(total, &vec![1; n])
}
