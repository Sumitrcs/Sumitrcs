# folio

[![CI](https://github.com/Sumitrcs/folio/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/folio/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**Mutual fund and SIP returns for Indian investors, in one small Python tool with no dependencies.**
Give it your transactions and today's NAVs and it shows what each fund and the whole portfolio really returned, as **XIRR** (the same number a spreadsheet's `XIRR()` gives). It also plans SIPs and goals, with step-up and inflation, and prints amounts the Indian way: ₹12,34,567, ₹48.6 L, ₹1.25 Cr.

```text
$ folio report examples/transactions.csv --navs examples/navs.csv --as-of 2025-12-20
Portfolio value on 20 Dec 2025

Fund                     Invested     Redeemed         Value         Gain      Abs.      XIRR
---------------------------------------------------------------------------------------------
Nifty 50 Index Fund     ₹1,80,000           ₹0     ₹2,02,997      ₹22,997    12.78%     8.17%
Flexi Cap Fund            ₹90,000           ₹0     ₹1,01,755      ₹11,755    13.06%    10.10%
Liquid Fund               ₹50,000      ₹20,000       ₹35,822       ₹5,822    11.64%     7.82%
Gold ETF                  ₹10,000           ₹0       ₹15,212       ₹5,212    52.12%    41.07%
---------------------------------------------------------------------------------------------
Total                   ₹3,30,000      ₹20,000     ₹3,55,786      ₹45,786    13.87%     9.41%

Abs. = total gain ÷ amount invested.  XIRR = the yearly return, taking into account when each rupee went in.
```

The sample files in `examples/` are made-up SIPs, not real fund data. Notice the Nifty fund: its absolute gain is 12.78%, but since most of that money went in during the last couple of years, the yearly return (XIRR) is only 8.17%.

```text
$ folio sip --monthly 5000 --years 10 --rate 12
SIP of ₹5,000 a month for 10 years at 12.00%

Year        Invested           Value
   1         ₹60,000         ₹64,047
   2       ₹1,20,000       ₹1,36,216
   3       ₹1,80,000       ₹2,17,538
   5       ₹3,00,000       ₹4,12,432
  10       ₹6,00,000      ₹11,61,695

You invest ₹6,00,000 (₹6.00 L); it grows to ₹11,61,695 (₹11.62 L).
Gain: ₹5,61,695, 1.94× your money.
(The same total invested as a lump sum on day one would grow to ₹18.64 L.)

$ folio goal --target 1cr --years 15 --rate 12 --inflation 6
₹1.00 Cr in today's money is ₹2.40 Cr after 15 years at 6.00% inflation.
To reach ₹2,39,65,582 (₹2.40 Cr) in 15 years at 12.00% a year,
invest ₹47,496 a month.
With a 10% yearly step-up you could start at ₹27,598 a month instead.
```

The SIP numbers match the calculators on mutual fund websites (₹11,61,695 is the figure they show for this SIP).

## Install and use

```bash
pip install .                       # or run without installing: python -m folio ...

folio report transactions.csv --navs navs.csv [--as-of 2025-12-20]
folio report transactions.csv --nav "Gold ETF=93.10"       # NAVs on the command line
folio xirr cashflows.csv            # date,amount per line; money in is negative
folio cagr 1L 2.5L 7                # a lump sum's yearly growth rate
folio sip --monthly 10000 --years 20 --rate 12 --step-up 10 --inflation 6
folio goal --target 50L --years 10 --rate 11
```

`transactions.csv` has one row per purchase, SIP instalment, redemption or dividend payout:

```text
date,fund,amount,units
2024-01-05,Nifty 50 Index Fund,5000,21.739
2025-02-20,Liquid Fund,-20000,-6.557          ← a redemption: negative amount and units
```

Amounts accept `25,000`, `₹1,50,000`, `1.5L` or `2cr`; dates accept `2024-01-05`, `05-01-2024`, `05/01/2024` or `05-Jan-2024`. You can copy units and NAVs from your account statement (CAS) or your fund house's app.

## How it works

### 1. Three kinds of return, and when each is right

| Measure | Formula | Good for |
|---|---|---|
| **Absolute return** | (value − invested) ÷ invested | "How much did I make?" Ignores time completely. |
| **CAGR** | (end ÷ start)^(1/years) − 1 | One lump sum, held for a known time. |
| **XIRR** | the rate where all cashflows balance | Anything with money going in or out on different dates: SIPs, top-ups, redemptions. |

A 13% absolute gain means something very different after 1 year than after 5. And in a SIP, each instalment has been invested for a different length of time, so neither of the first two can give a fair yearly figure.

### 2. What XIRR actually is

Write every rupee that moved as a dated cashflow, from your point of view: money you put in is negative, money you got back is positive, and today's value counts as if you sold everything today.

```text
2008-01-01   −10,000
2008-03-01    +2,750
2008-10-30    +4,250
2009-02-15    +3,250
2009-04-01    +2,750
```

XIRR is the yearly rate *r* that makes their present value zero:

```text
            amountᵢ
  Σ  ───────────────────  =  0        tᵢ = days since the first cashflow ÷ 365
      (1 + r) ^ tᵢ
```

There's no formula you can rearrange to get *r*, so it's found numerically. The rate for the table above is 37.34%, matching the worked example in spreadsheet documentation to eight decimal places. A test checks exactly that.

### 3. Finding the rate: Newton's method, with a safety net

**Newton's method** starts from a guess (10%) and repeatedly slides down the tangent of the curve to where it crosses zero. Each step roughly doubles the number of correct digits, so 5 or 6 steps are usually enough.

```text
r_next = r − f(r) / f′(r)
```

But Newton can overshoot wildly, for example when money grew tenfold in six months. So if it goes below −100% or doesn't settle, **bisection** takes over. It finds one rate that gives a positive value and one that gives a negative value, then halves the gap until it's tiny. That's slower, but it is guaranteed to converge once the two rates are found. The tests run 500 random SIPs and check that the rate found really makes the cashflows balance.

### 4. The SIP formula

Mutual fund calculators use a monthly rate *i* = yearly rate ÷ 12, and assume each instalment goes in at the start of its month (so it earns that month's growth):

```text
FV = P × ((1 + i)ⁿ − 1) / i × (1 + i)        n = number of months
```

folio simulates month by month instead (invest, then grow), which handles step-ups, where the instalment rises every year. The tests check that the simulation equals the formula when there's no step-up, and an independent year-by-year calculation when there is.

To plan a goal, notice that the final value is **proportional** to the instalment: double every instalment and you double the result. So folio runs the plan once with ₹1 a month, and divides the target by what ₹1 a month would grow to.

### 5. Inflation

₹1 crore in 15 years won't buy what ₹1 crore buys today. At 6% inflation, prices multiply by 1.06¹⁵ ≈ 2.4, so `--inflation` turns your goal into future rupees (or the SIP's result back into today's).

## How it's tested

37 pytest tests, which CI runs on Python 3.10 to 3.13. They cover:

- XIRR and XNPV against the spreadsheet documentation's worked example;
- 500 random SIPs, losses, near-total losses and tenfold gains (where bisection has to rescue Newton);
- the SIP formula, step-ups, goal planning round trips, and website calculator figures;
- portfolio reports whose numbers are checked by hand, fully redeemed funds, purchases made today, and clear errors for bad dates, amounts, missing NAVs and overselling;
- every CLI command run end to end.

## Limits

folio doesn't calculate tax. Capital gains rules for funds have changed several times recently, so check the current rules or ask your CA. It doesn't download NAVs either; you type or copy them in. All projections assume a steady yearly return, which real markets never give.

## What you'll learn

- Why time matters in returns, and how XIRR, CAGR and absolute return differ
- Root finding: Newton's method, its failure modes, and bisection as a fallback
- Present value and discounting, the core idea of finance
- Annuity formulas, and checking a formula against a simulation
- Python: dataclasses, `csv.DictReader`, `argparse` subcommands, and pytest with `parametrize`, `capsys` and `tmp_path`

## Try it yourself

1. **Fetch NAVs.** Download the daily NAV file that AMFI publishes and fill in `--navs` automatically.
2. **Tax estimate.** Track each purchase lot and its date (first in, first out) and split gains into short-term and long-term. Make the rates a config file, since they change.
3. **Benchmark comparison.** For the same cashflows, work out what you'd have if the money had gone into an index fund on the same dates.
4. **SWP.** Add a systematic withdrawal plan: how long does a corpus last if you withdraw ₹40,000 a month?
5. **A chart.** Plot invested vs value over time for each fund, from the transactions and a NAV history.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
