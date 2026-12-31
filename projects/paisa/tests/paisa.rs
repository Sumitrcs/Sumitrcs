use paisa::format::{Grouping, format, group_digits, short};
use paisa::gst::{self, Supply};
use paisa::{Error, Money, Rounding, allocate, div_round, split_even, words};

fn m(s: &str) -> Money {
    Money::parse(s).unwrap()
}

/// A small deterministic random number generator (xorshift), so property
/// tests need no crates and always test the same cases.
struct Rng(u64);
impl Rng {
    fn next(&mut self) -> u64 {
        self.0 ^= self.0 << 13;
        self.0 ^= self.0 >> 7;
        self.0 ^= self.0 << 17;
        self.0
    }
    fn below(&mut self, n: u64) -> u64 {
        self.next() % n
    }
}

#[test]
fn parsing_accepts_common_ways_of_writing_amounts() {
    for (input, paise) in [
        ("0", 0),
        ("12", 1200),
        ("12.5", 1250),
        ("12.05", 1205),
        (".5", 50),
        ("1,23,456.78", 12345678),
        ("123,456.78", 12345678),
        ("₹ 99", 9900),
        ("Rs. 1,000", 100000),
        ("INR 5", 500),
        ("-₹50.25", -5025),
        ("+3", 300),
        ("  7.10  ", 710),
    ] {
        assert_eq!(Money::parse(input), Ok(Money::from_paise(paise)), "{input}");
    }
}

#[test]
fn parsing_rejects_bad_input() {
    for bad in [
        "", "abc", "1.2.3", "1e5", "--5", ",100", "100,", "1,,000", "₹", ".", "12a", "١٢",
    ] {
        assert!(Money::parse(bad).is_err(), "{bad:?} should fail");
    }
    assert!(matches!(
        Money::parse("1.234"),
        Err(Error::TooManyDecimals(_))
    ));
    assert_eq!(Money::parse("92233720368547758.07"), Ok(Money::MAX));
    assert_eq!(Money::parse("92233720368547758.08"), Err(Error::Overflow));
    assert_eq!(Money::parse("9".repeat(40).as_str()), Err(Error::Overflow));
}

#[test]
fn display_round_trips() {
    let mut rng = Rng(1);
    for _ in 0..10_000 {
        let p = (rng.next() as i64) >> rng.below(60);
        let x = Money::from_paise(p);
        assert_eq!(Money::parse(&x.to_string()), Ok(x));
        assert_eq!(Money::parse(&format(x, Grouping::Indian, true)), Ok(x));
        assert_eq!(
            Money::parse(&format(x, Grouping::International, false)),
            Ok(x)
        );
    }
}

#[test]
fn floats_drift_but_paise_do_not() {
    let float: f64 = (0..10).map(|_| 0.1).sum();
    assert_ne!(float, 1.0); // 0.9999999999999999
    let exact: Money = (0..10).map(|_| m("0.10")).sum();
    assert_eq!(exact, m("1"));
}

#[test]
fn rounding_matches_pythons_decimal_module() {
    let text = include_str!("rounding_cases.txt");
    let mut count = 0;
    for line in text.lines().filter(|l| !l.starts_with('#')) {
        let mut parts = line.split_whitespace();
        let amount = parts.next().unwrap();
        for (mode, want) in Rounding::ALL.into_iter().zip(parts) {
            let got = Money::parse_rounded(amount, mode).unwrap();
            let want = Money::parse(want.trim_start_matches('-'))
                .map(|w| if want.starts_with('-') { -w } else { w })
                .unwrap();
            assert_eq!(got, want, "{amount} {mode}");
            count += 1;
        }
    }
    assert!(count > 10_000);
}

#[test]
fn rounding_modes_on_the_classic_cases() {
    let table = [
        // n/d       half-up half-even half-down up down ceiling floor
        ((25, 10), [3, 2, 2, 3, 2, 3, 2]),
        ((35, 10), [4, 4, 3, 4, 3, 4, 3]),
        ((-25, 10), [-3, -2, -2, -3, -2, -2, -3]),
        ((21, 10), [2, 2, 2, 3, 2, 3, 2]),
        ((-29, 10), [-3, -3, -3, -3, -2, -2, -3]),
        ((7, -2), [-4, -4, -3, -4, -3, -3, -4]),
        ((6, 3), [2, 2, 2, 2, 2, 2, 2]),
    ];
    for ((n, d), want) in table {
        for (mode, w) in Rounding::ALL.into_iter().zip(want) {
            assert_eq!(div_round(n, d, mode), w, "{n}/{d} {mode}");
        }
    }
    assert_eq!("Half-Even".parse::<Rounding>(), Ok(Rounding::HalfEven));
    assert!("nearest".parse::<Rounding>().is_err());
}

#[test]
fn split_never_loses_a_paisa() {
    assert_eq!(
        split_even(m("100"), 3).unwrap(),
        vec![m("33.34"), m("33.33"), m("33.33")]
    );
    assert_eq!(
        split_even(m("-100"), 3).unwrap(),
        vec![m("-33.34"), m("-33.33"), m("-33.33")]
    );
    assert_eq!(
        split_even(m("0.02"), 5).unwrap(),
        vec![m("0.01"), m("0.01"), m("0"), m("0"), m("0")]
    );
    // 50:30:20 of ₹1,000.01: the exact shares are 500.005, 300.003, 200.002,
    // so the spare paisa goes to the first (largest remainder).
    assert_eq!(
        allocate(m("1000.01"), &[50, 30, 20]).unwrap(),
        vec![m("500.01"), m("300"), m("200")]
    );
    assert_eq!(
        allocate(m("10"), &[1, 0, 1]).unwrap(),
        vec![m("5"), m("0"), m("5")]
    );
    assert_eq!(allocate(m("10"), &[0, 0]), None);
    assert_eq!(allocate(m("10"), &[]), None);
    assert_eq!(
        allocate(Money::MAX, &[u64::MAX, u64::MAX])
            .unwrap()
            .into_iter()
            .sum::<Money>(),
        Money::MAX
    );
}

#[test]
fn split_properties_on_random_inputs() {
    let mut rng = Rng(42);
    for _ in 0..5_000 {
        let total = Money::from_paise(rng.below(10_000_000_000) as i64 - 5_000_000_000);
        let n = 1 + rng.below(12) as usize;
        let weights: Vec<u64> = (0..n).map(|_| rng.below(1000)).collect();
        let Some(shares) = allocate(total, &weights) else {
            assert!(weights.iter().all(|&w| w == 0));
            continue;
        };
        // 1. The shares add up exactly.
        assert_eq!(shares.iter().copied().sum::<Money>(), total);
        // 2. Each share is within one paisa of its exact proportion.
        let sum: i128 = weights.iter().map(|&w| w as i128).sum();
        for (s, &w) in shares.iter().zip(&weights) {
            let exact_times_sum = total.paise() as i128 * w as i128;
            let diff = (s.paise() as i128 * sum - exact_times_sum).abs();
            assert!(diff < sum, "share {s} too far from {w}/{sum} of {total}");
        }
        // 3. Even splits differ by at most one paisa.
        let even = split_even(total, n).unwrap();
        let (lo, hi) = (even.iter().min().unwrap(), even.iter().max().unwrap());
        assert!(hi.paise() - lo.paise() <= 1);
    }
}

#[test]
fn percentages_and_rounding_to_rupees() {
    assert_eq!(m("999").percent("18", Rounding::HalfUp), Ok(m("179.82")));
    assert_eq!(
        m("100.10").percent("12.5", Rounding::HalfUp),
        Ok(m("12.51"))
    ); // 12.5125
    assert_eq!(m("0.05").percent("10", Rounding::HalfUp), Ok(m("0.01"))); // half a paisa rounds up
    assert_eq!(m("0.05").percent("10", Rounding::HalfEven), Ok(m("0")));
    assert_eq!(m("10").mul_div(1, 3, Rounding::HalfUp), Some(m("3.33")));
    assert_eq!(Money::MAX.mul_div(2, 1, Rounding::HalfUp), None);
    assert_eq!(m("149.50").round_to(100, Rounding::HalfUp), m("150"));
    assert_eq!(m("149.49").round_to(100, Rounding::HalfUp), m("149"));
    assert_eq!(m("-149.50").round_to(100, Rounding::HalfUp), m("-150"));
    assert_eq!(Money::MAX.checked_add(m("0.01")), None);
    assert_eq!(Money::from_rupees(i64::MAX), None);
}

#[test]
fn gst_exclusive_intra_and_inter_state() {
    let b = gst::exclusive(m("999"), "18", Supply::IntraState).unwrap();
    assert_eq!(
        (b.taxable, b.cgst, b.sgst, b.igst, b.total),
        (m("999"), m("89.91"), m("89.91"), m("0"), m("1178.82"))
    );
    let b = gst::exclusive(m("999"), "18", Supply::InterState).unwrap();
    assert_eq!((b.igst, b.total), (m("179.82"), m("1178.82")));
    // CGST and SGST are each rounded, so they're always equal on the invoice.
    let b = gst::exclusive(m("10.01"), "5", Supply::IntraState).unwrap(); // 2.5% of 10.01 = 0.25025
    assert_eq!((b.cgst, b.sgst, b.tax()), (m("0.25"), m("0.25"), m("0.50")));
    let b = gst::exclusive(m("100"), "0.25", Supply::IntraState).unwrap(); // the rate for rough diamonds
    assert_eq!(b.cgst, m("0.13")); // 0.125 rounds half up
    assert!(gst::exclusive(m("1"), "101", Supply::IntraState).is_err());
    assert!(gst::exclusive(m("1"), "-5", Supply::IntraState).is_err());
}

#[test]
fn gst_inclusive_keeps_the_total_exact() {
    let b = gst::inclusive(m("1180"), "18", Supply::IntraState).unwrap();
    assert_eq!(
        (b.taxable, b.cgst, b.sgst, b.total),
        (m("1000"), m("90"), m("90"), m("1180"))
    );
    let b = gst::inclusive(m("499"), "18", Supply::IntraState).unwrap();
    assert_eq!(
        (b.taxable, b.cgst, b.sgst, b.total),
        (m("422.88"), m("38.06"), m("38.06"), m("499"))
    );
    let mut rng = Rng(9);
    for _ in 0..5_000 {
        let total = Money::from_paise(rng.below(100_000_000) as i64);
        for rate in ["0", "0.25", "3", "5", "12", "18", "28", "40"] {
            for supply in [Supply::IntraState, Supply::InterState] {
                let b = gst::inclusive(total, rate, supply).unwrap();
                assert_eq!(b.taxable + b.tax(), total);
                assert_eq!(b.cgst, b.sgst);
                // Adding the tax back to the taxable value lands within a
                // paisa or two of the price we started from.
                let back = gst::exclusive(b.taxable, rate, supply).unwrap();
                assert!(
                    (back.total.paise() - total.paise()).abs() <= 2,
                    "{total} {rate}"
                );
            }
        }
    }
}

#[test]
fn round_off_to_the_nearest_rupee() {
    assert_eq!(gst::round_off(m("1178.82")), (m("1179"), m("0.18")));
    assert_eq!(gst::round_off(m("1178.49")), (m("1178"), m("-0.49")));
    assert_eq!(gst::round_off(m("1178.50")), (m("1179"), m("0.50")));
}

#[test]
fn indian_and_international_grouping() {
    for (digits, indian, intl) in [
        ("0", "0", "0"),
        ("999", "999", "999"),
        ("1000", "1,000", "1,000"),
        ("100000", "1,00,000", "100,000"),
        ("1234567", "12,34,567", "1,234,567"),
        ("10000000", "1,00,00,000", "10,000,000"),
        ("123456789012", "1,23,45,67,89,012", "123,456,789,012"),
    ] {
        assert_eq!(group_digits(digits, Grouping::Indian), indian);
        assert_eq!(group_digits(digits, Grouping::International), intl);
    }
    assert_eq!(format(m("-1234.5"), Grouping::Indian, true), "-₹1,234.50");
    assert_eq!(format(m("0.07"), Grouping::Indian, false), "0.07");
}

#[test]
fn short_form_uses_lakh_and_crore() {
    assert_eq!(short(m("99999")), "₹99,999.00");
    assert_eq!(short(m("100000")), "₹1 L");
    assert_eq!(short(m("4560000")), "₹45.6 L");
    assert_eq!(short(m("9999999")), "₹99.99 L"); // truncated, never shown as 100 L
    assert_eq!(short(m("12345678")), "₹1.23 Cr");
    assert_eq!(short(m("-50000000")), "-₹5 Cr");
}

#[test]
fn number_words_match_num2words() {
    let text = include_str!("words_cases.txt");
    let mut count = 0;
    for line in text.lines().filter(|l| !l.starts_with('#')) {
        let (n, want) = line.split_once('|').unwrap();
        assert_eq!(
            words::number(n.parse().unwrap(), Grouping::Indian),
            want,
            "{n}"
        );
        count += 1;
    }
    assert!(count >= 4000);
}

#[test]
fn amounts_in_words() {
    let w = |s: &str| words::amount(m(s), Grouping::Indian);
    assert_eq!(
        w("123456.78"),
        "Rupees One Lakh Twenty Three Thousand Four Hundred Fifty Six and Seventy Eight Paise Only"
    );
    assert_eq!(w("0"), "Rupees Zero Only");
    assert_eq!(w("0.50"), "Fifty Paise Only");
    assert_eq!(w("1"), "Rupees One Only");
    assert_eq!(w("-10"), "Minus Rupees Ten Only");
    assert_eq!(w("10000000000"), "Rupees One Thousand Crore Only");
    // The largest amount: 9,22,33,72,036 crore + 85,47,758 rupees. The count of
    // crores is itself spelled out in crores, lakhs and thousands.
    assert_eq!(
        w("92233720368547758.07"),
        "Rupees Nine Hundred Twenty Two Crore Thirty Three Lakh Seventy Two Thousand Thirty Six Crore \
         Eighty Five Lakh Forty Seven Thousand Seven Hundred Fifty Eight and Seven Paise Only"
    );
    assert_eq!(
        words::amount(m("1234567.89"), Grouping::International),
        "Rupees One Million Two Hundred Thirty Four Thousand Five Hundred Sixty Seven and Eighty Nine Paise Only"
    );
    assert_eq!(
        words::number(1_000_000_000_000, Grouping::International),
        "One Trillion"
    );
}
