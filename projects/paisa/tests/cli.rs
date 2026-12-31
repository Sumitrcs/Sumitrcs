use std::process::Command;

fn run(args: &[&str]) -> (i32, String, String) {
    let out = Command::new(env!("CARGO_BIN_EXE_paisa"))
        .args(args)
        .output()
        .unwrap();
    (
        out.status.code().unwrap(),
        String::from_utf8(out.stdout).unwrap(),
        String::from_utf8(out.stderr).unwrap(),
    )
}

#[test]
fn fmt_and_words() {
    assert_eq!(run(&["fmt", "1234567.5"]).1, "₹12,34,567.50\n");
    assert_eq!(run(&["fmt", "1234567.5", "--intl"]).1, "₹1,234,567.50\n");
    assert_eq!(run(&["fmt", "12345678", "--short"]).1, "₹1.23 Cr\n");
    assert_eq!(
        run(&["words", "1,00,001.10"]).1,
        "Rupees One Lakh One and Ten Paise Only\n"
    );
}

#[test]
fn split_prints_shares_and_their_sum() {
    let (code, out, _) = run(&["split", "1000", "3"]);
    assert_eq!(code, 0);
    assert_eq!(
        out.lines()
            .map(|l| l.split_whitespace().nth(1).unwrap())
            .collect::<Vec<_>>(),
        ["₹333.34", "₹333.33", "₹333.33", "₹1,000.00"]
    );
    let (_, out, _) = run(&["split", "100", "--ratio", "1:2"]);
    assert!(out.contains("₹33.33") && out.contains("₹66.67"));
    assert_eq!(run(&["split", "100", "0"]).0, 1);
    assert_eq!(run(&["split", "100", "--ratio", "0:0"]).0, 1);
}

#[test]
fn gst_breakups() {
    let (_, out, _) = run(&["gst", "999", "--rate", "18"]);
    assert_eq!(
        out,
        "Taxable value                  ₹999.00\nCGST @ 9%                       ₹89.91\nSGST @ 9%                       ₹89.91\nTotal                        ₹1,178.82\n"
    );
    let (_, out, _) = run(&["gst", "499", "--rate", "5", "--inter"]);
    assert!(out.contains("IGST @ 5%") && out.contains("₹24.95"));
    let (_, out, _) = run(&["gst", "999", "--rate", "5", "--round-off"]);
    assert!(
        out.contains("CGST @ 2.5%")
            && out.contains("Round off")
            && out.contains("Rupees One Thousand Forty Nine Only")
    );
    let (_, out, _) = run(&["gst", "499", "--rate", "18", "--inclusive"]);
    assert!(out.contains("₹422.88") && out.contains("₹38.06") && out.contains("₹499.00"));
    assert_eq!(run(&["gst", "100"]).0, 1);
}

#[test]
fn round_and_sum() {
    let (_, out, _) = run(&["round", "2.345"]);
    assert!(
        out.contains("half-up    2.35")
            && out.contains("half-even  2.34")
            && out.contains("floor      2.34")
    );
    let (_, out, _) = run(&["sum", "0.10", "0.20"]);
    assert_eq!(
        out,
        "exact: ₹0.30\nf64:   0.30000000000000004   <- floating point drift\n"
    );
}

#[test]
fn errors_and_usage() {
    let (code, _, err) = run(&["fmt", "1.234"]);
    assert_eq!(code, 1);
    assert!(err.contains("more than 2 decimal places"));
    assert_eq!(run(&[]).0, 2);
    assert_eq!(run(&["frobnicate"]).0, 2);
}
