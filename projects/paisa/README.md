# paisa

[![CI](https://github.com/Sumitrcs/paisa/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/paisa/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**Exact money arithmetic for Indian rupees, in Rust.** paisa stores amounts as whole paise in an integer, never as floats. On top of that it gives you:

- all seven common rounding modes;
- splitting a bill so the shares always add up to the last paisa;
- GST breakups (CGST/SGST or IGST, tax-inclusive or exclusive);
- lakh/crore formatting;
- cheque-style amounts in words.

It's a library and a command-line tool, with no dependencies.

```text
$ paisa sum 10.10 20.20 30.30
exact: ₹60.60
f64:   60.599999999999994   <- floating point drift

$ paisa split 1000 3
   1           ₹333.34   (weight 1)
   2           ₹333.33   (weight 1)
   3           ₹333.33   (weight 1)
 sum         ₹1,000.00   = ₹1,000.00

$ paisa gst 999 --rate 5 --round-off
Taxable value                  ₹999.00
CGST @ 2.5%                     ₹24.98
SGST @ 2.5%                     ₹24.98
Round off                        ₹0.04
Total                        ₹1,049.00
Rupees One Thousand Forty Nine Only

$ paisa gst 499 --rate 18 --inclusive
Taxable value                  ₹422.88
CGST @ 9%                       ₹38.06
SGST @ 9%                       ₹38.06
Total                          ₹499.00

$ paisa words 2,47,00,350.75
Rupees Two Crore Forty Seven Lakh Three Hundred Fifty and Seventy Five Paise Only

$ paisa fmt 1234567890.5            $ paisa fmt 1234567890.5 --intl     $ paisa fmt 12345678 --short
₹1,23,45,67,890.50                  ₹1,234,567,890.50                   ₹1.23 Cr

$ paisa round 1234.565
half-up    1234.57
half-even  1234.56
half-down  1234.56
up         1234.57
down       1234.56
ceiling    1234.57
floor      1234.56
```

## Install and use

```bash
cargo install --path .     # or: cargo run --release -- <command>
paisa split 1000.01 --ratio 50:30:20
paisa gst 2500 --rate 12 --inter
```

As a library:

```rust
use paisa::{Money, Rounding, Grouping, split_even, gst, words, format};

let bill = Money::parse("₹1,000").unwrap();
let shares = split_even(bill, 3).unwrap();               // 333.34, 333.33, 333.33
let line = gst::exclusive(Money::parse("999").unwrap(), "18", gst::Supply::IntraState).unwrap();
println!("{}", format::format(line.total, Grouping::Indian, true));   // ₹1,178.82
println!("{}", words::amount(line.total, Grouping::Indian));
let tip = bill.percent("12.5", Rounding::HalfUp).unwrap();           // ₹125.00
```

## How it works

```text
src/money.rs    Money: an i64 of paise; parsing, checked arithmetic, percentages
src/round.rs    seven rounding modes on integer division
src/split.rs    allocation by the largest remainder method
src/gst.rs      CGST/SGST/IGST, tax-inclusive prices, round-off
src/format.rs   lakh/crore and international digit grouping
src/words.rs    numbers and amounts in words
src/main.rs     the command-line tool
```

### 1. Why not floats?

Computers store `f64` numbers in binary, and most decimal fractions have no exact binary form. 0.1 is really 0.1000000000000000055511…, so:

```text
0.1 + 0.2                 = 0.30000000000000004
10.10 + 20.20 + 30.30     = 60.599999999999994
```

In a ledger these tiny errors pile up, and comparisons like `total == 60.60` fail. The fix is old and simple: **count the smallest unit**. ₹60.60 is 6060 paise, and integer addition is always exact. `Money` wraps an `i64`, which can hold up to ₹92 lakh crore.

Every operation that could overflow is **checked**. `checked_add` returns `None`, and the `+` operator panics rather than silently wrapping round to a negative balance.

### 2. Rounding: where does the extra third of a paisa go?

Integer division in Rust truncates: `1000 / 3` is `333`, remainder `1`. The **remainder** decides the rounding. Compare twice the remainder with the divisor, so there's no fraction to get wrong:

| Mode | 2.5 | 3.5 | −2.5 | 2.1 | Used for |
|---|---|---|---|---|---|
| half-up | 3 | 4 | −3 | 2 | school rounding; GST invoices |
| half-even | 2 | 4 | −2 | 2 | "banker's rounding": ties alternate, so errors cancel over many values |
| half-down | 2 | 3 | −2 | 2 | |
| up | 3 | 4 | −3 | 3 | away from zero |
| down | 2 | 3 | −2 | 2 | truncate |
| ceiling | 3 | 4 | −2 | 3 | towards +∞ |
| floor | 2 | 3 | −3 | 2 | towards −∞ |

`mul_div` multiplies in `i128` *before* dividing, so a calculation like 18% of an amount is rounded once, at the end, and nothing is lost on the way.

### 3. Splitting without losing a paisa

₹100 split three ways is 33.333… each. Round every share and you get 33.33 × 3 = 99.99: a paisa has vanished. Round up and one appears from nowhere.

The **largest remainder method** (Hamilton's method, also used to share parliament seats between parties) gets it exactly right:

1. Give each share its exact value rounded *down*.
2. Count the paise left over. There are always fewer than the number of shares.
3. Hand them out one each, to the shares whose rounding-down cut off the most.

```text
₹1,000.01 split 50 : 30 : 20
exact       500.005    300.003    200.002
rounded     500.00     300.00     200.00     -> 1 paisa left over
largest remainder: the first (.005), so 500.01 + 300.00 + 200.00 = 1,000.01
```

The tests check three properties on 5,000 random splits:

- the shares add up exactly;
- each share is within one paisa of its exact proportion;
- equal splits never differ by more than a paisa.

### 4. GST

GST on a sale within one state is split equally into **CGST** (central) and **SGST** (state); between states it's all **IGST**. Invoices show CGST and SGST as equal amounts, so each half is computed and rounded on its own: 2.5% of ₹999 is 24.975, so each is ₹24.98.

For a **tax-inclusive** price like an MRP, the taxable value is found by working backwards:

```text
taxable = total × 100 / (100 + rate)       499 × 100 / 118 = 422.881…
```

Rounding can leave the parts a paisa off the price. paisa keeps the **total fixed**, because the customer pays exactly ₹499, and lets the taxable value absorb the difference. A property test checks this on 80,000 combinations of price, rate and supply type.

`--round-off` rounds the total to the nearest rupee and shows the adjustment line, as most invoices do.

### 5. Lakh, crore, and words

Indian grouping keeps the last three digits together, then groups in pairs:

```text
Indian:         1,23,45,67,890     (thousand, lakh, crore)
International:  1,234,567,890      (thousand, million, billion)
```

Amounts in words work the same way: split off crores, then lakhs, then thousands, then hundreds. The count of crores can itself be large, so it's spelled out with the same function (recursion). ₹1,000 crore is "One Thousand Crore". The words are checked against the `num2words` package (Indian English) on 4,000 numbers, including every number up to 1,000 and every power-of-ten boundary.

## How it's tested

22 tests (`cargo test`), plus `cargo fmt` and `clippy -D warnings` in CI:

- **Rounding:** 1,511 amounts × 7 modes (10,577 cases) checked against **Python's `decimal` module**, plus the classic tie cases and negative divisors.
- **Number words:** 4,000 numbers checked against **num2words** (en_IN).
- **Properties on random inputs:**
  - formatting and parsing round-trip on 10,000 amounts;
  - 5,000 random splits;
  - 80,000 tax-inclusive GST breakups.
- **Edges:**
  - parsing (₹, Rs., INR, commas, bad input, more than two decimals);
  - the largest possible amount and overflow;
  - zero weights;
  - 0.25% GST;
  - negative amounts.
- **CLI:** every command and exit code.
- **Mutation-checked:** the suite fails if any of these is broken:
  - half-even;
  - ceiling's sign rule;
  - negative divisors;
  - largest-remainder ordering;
  - the sign of split shares;
  - GST rounding;
  - inclusive totals;
  - Indian grouping;
  - recursion in words;
  - comma validation;
  - the two-decimal rule.

## What you'll learn

- Why floating point is wrong for money, and how integer minor units fix it
- Rounding modes, and how to implement them exactly with integer division and remainders
- The largest remainder method for fair allocation
- How GST is split, and how to work backwards from a tax-inclusive price
- Indian number formatting, and turning numbers into words with recursion
- Checked arithmetic and overflow in Rust; `i128` for exact intermediate values
- Testing against independent reference implementations (Python's decimal, num2words) and with properties

## Try it yourself

1. **Other currencies.** Add a `Currency` with its own number of minor units (yen has 0, the Kuwaiti dinar has 3) and make `Money` carry it.
2. **Invoice totals.** Read a CSV of line items and print a full invoice with a GST summary grouped by rate.
3. **TDS.** Add a `tds` command that deducts tax at a given rate and rounds to the rupee, which is how TDS amounts are deposited.
4. **Hindi words.** Write the amount in Hindi (एक लाख तेईस हज़ार…). Hindi has a separate word for every number from 1 to 99.
5. **Interest.** Add simple and compound interest with a chosen rounding mode, and compare half-up with half-even over a 20-year schedule.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)).
