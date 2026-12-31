//! Amounts in words, as written on cheques and invoices.
//!
//! Indian style counts in thousands, lakhs (1,00,000) and crores
//! (1,00,00,000): ₹1,23,45,678 is "One Crore Twenty Three Lakh Forty Five
//! Thousand Six Hundred Seventy Eight". International style uses thousands,
//! millions and billions.

use crate::format::Grouping;
use crate::money::Money;

const ONES: [&str; 20] = [
    "Zero",
    "One",
    "Two",
    "Three",
    "Four",
    "Five",
    "Six",
    "Seven",
    "Eight",
    "Nine",
    "Ten",
    "Eleven",
    "Twelve",
    "Thirteen",
    "Fourteen",
    "Fifteen",
    "Sixteen",
    "Seventeen",
    "Eighteen",
    "Nineteen",
];
const TENS: [&str; 10] = [
    "", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety",
];

/// 0..=999 in words, pushed onto `out`. Nothing for 0.
fn below_thousand(n: u64, out: &mut Vec<String>) {
    let (hundreds, rest) = (n / 100, n % 100);
    if hundreds > 0 {
        out.push(format!("{} Hundred", ONES[hundreds as usize]));
    }
    if rest >= 20 {
        let t = TENS[(rest / 10) as usize];
        out.push(if rest % 10 == 0 {
            t.to_string()
        } else {
            format!("{t} {}", ONES[(rest % 10) as usize])
        });
    } else if rest > 0 {
        out.push(ONES[rest as usize].to_string());
    }
}

/// A whole number in words. Large numbers repeat the biggest unit: in
/// Indian style 1,000 crore is "One Thousand Crore".
pub fn number(n: u64, grouping: Grouping) -> String {
    if n == 0 {
        return "Zero".to_string();
    }
    let mut out = Vec::new();
    push_number(n, grouping, &mut out);
    out.join(" ")
}

fn push_number(n: u64, grouping: Grouping, out: &mut Vec<String>) {
    let scales: &[(u64, &str)] = match grouping {
        Grouping::Indian => &[
            (1_00_00_000, "Crore"),
            (1_00_000, "Lakh"),
            (1_000, "Thousand"),
        ],
        Grouping::International => &[
            (1_000_000_000_000_000, "Quadrillion"),
            (1_000_000_000_000, "Trillion"),
            (1_000_000_000, "Billion"),
            (1_000_000, "Million"),
            (1_000, "Thousand"),
        ],
    };
    let mut rest = n;
    for &(size, name) in scales {
        if rest >= size {
            // The count of crores can itself be large ("One Thousand Crore"),
            // so it is spelled out with the same function.
            push_number(rest / size, grouping, out);
            out.push(name.to_string());
            rest %= size;
        }
    }
    below_thousand(rest, out);
}

/// "Rupees One Lakh Twenty Three Thousand Four Hundred Fifty Six and Seventy Eight Paise Only".
pub fn amount(m: Money, grouping: Grouping) -> String {
    let (rupees, paise) = m.rupees_and_paise();
    let mut text = String::new();
    if m.is_negative() {
        text.push_str("Minus ");
    }
    match (rupees, paise) {
        (0, 0) => text.push_str("Rupees Zero"),
        (0, p) => text.push_str(&format!("{} Paise", number(p, grouping))),
        (r, 0) => text.push_str(&format!("Rupees {}", number(r, grouping))),
        (r, p) => text.push_str(&format!(
            "Rupees {} and {} Paise",
            number(r, grouping),
            number(p, grouping)
        )),
    }
    text.push_str(" Only");
    text
}
