//! Writing amounts the way people read them.
//!
//! India groups digits differently from most of the world: the last three
//! digits, then pairs. One crore is 1,00,00,000 in India and 10,000,000
//! elsewhere.

use crate::money::Money;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Grouping {
    /// 12,34,56,789 (thousand, lakh, crore)
    Indian,
    /// 123,456,789 (thousand, million, billion)
    International,
}

/// Inserts commas into a string of digits.
pub fn group_digits(digits: &str, grouping: Grouping) -> String {
    let n = digits.len();
    if n <= 3 {
        return digits.to_string();
    }
    let (head, last3) = digits.split_at(n - 3);
    let size = match grouping {
        Grouping::Indian => 2,
        Grouping::International => 3,
    };
    // Group the head from the right, in pairs (Indian) or threes.
    let mut groups: Vec<&str> = Vec::new();
    let mut end = head.len();
    while end > 0 {
        let start = end.saturating_sub(size);
        groups.push(&head[start..end]);
        end = start;
    }
    groups.reverse();
    groups.push(last3);
    groups.join(",")
}

/// "₹1,23,456.78", "-₹50.00". With `symbol` false: "1,23,456.78".
pub fn format(m: Money, grouping: Grouping, symbol: bool) -> String {
    let (rupees, paise) = m.rupees_and_paise();
    format!(
        "{}{}{}.{paise:02}",
        if m.is_negative() { "-" } else { "" },
        if symbol { "₹" } else { "" },
        group_digits(&rupees.to_string(), grouping)
    )
}

/// Short form for big numbers: "₹1.23 Cr", "₹45.6 L", "₹9,999.00".
pub fn short(m: Money) -> String {
    let (rupees, _) = m.rupees_and_paise();
    let sign = if m.is_negative() { "-" } else { "" };
    let (unit, size) = match rupees {
        r if r >= 1_00_00_000 => ("Cr", 1_00_00_000u64),
        r if r >= 1_00_000 => ("L", 1_00_000),
        _ => return format(m, Grouping::Indian, true),
    };
    // Two decimals, truncated rather than rounded so 99.999 lakh never shows as "100.00 L".
    let hundredths = m.paise().unsigned_abs() as u128 / (size as u128); // paise / size = hundredths of a unit
    let text = format!("{}.{:02}", hundredths / 100, hundredths % 100);
    let text = text.trim_end_matches('0').trim_end_matches('.');
    format!("{sign}₹{text} {unit}")
}
