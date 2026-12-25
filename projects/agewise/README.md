# agewise

[![CI](https://github.com/Sumitrcs/agewise/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/agewise/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**Who owes you, who you owe, and how late: receivables and payables ageing for small businesses, plus India's MSME 45-day rule.** You give it a CSV of invoices and payments. It matches payments to bills, sorts what's still open into ageing buckets, and works out DSO. For purchases from micro and small suppliers, it also finds what was paid late, works out the interest the MSMED Act charges, and lists the bills that would lose their **Section 43B(h)** income-tax deduction at the year end.

It's plain Python with only the standard library, and it uses `Decimal` throughout, so amounts are exact to the paisa.

```text
$ agewise ageing examples/sales.csv --parties examples/customers.csv --as-of 2026-03-31 --title Receivables
Receivables as of 31-03-2026 (days past due date)

Party                  Not due       1-30      31-60      61-90        90+    Advance        Total
-----------------  -----------  ---------  ---------  ---------  ---------  ---------  -----------
Gupta Electronics    84,300.00          -          -          -          -          -    84,300.00
Iyer Stores          27,400.00          -          -          -          -          -    27,400.00
Patel & Sons                 -  18,750.00          -          -  58,000.00          -    76,750.00
Sharma Traders               -  22,000.00  36,500.00  18,000.00          -          -    76,500.00
Verma Hardware               -          -          -          -          -  -5,200.00    -5,200.00
-----------------  -----------  ---------  ---------  ---------  ---------  ---------  -----------
Total              1,11,700.00  40,750.00  36,500.00  18,000.00  58,000.00  -5,200.00  2,59,750.00

Overdue: 57.8% of the amount owed
Oldest: Patel & Sons (119 days), Sharma Traders (86 days)
DSO: 72.2 days
```

Add `--detail` to see every open invoice:

```text
Sharma Traders
  INV-101      05-12-2025  due 04-01-2026       18,000.00  86 days overdue
  INV-118      10-01-2026  due 09-02-2026       36,500.00  50 days overdue
  INV-140      25-02-2026  due 27-03-2026       22,000.00  4 days overdue

Verma Hardware
  advance                                       -5,200.00  paid ahead, not yet used
```

For payables, the MSME check:

```text
$ agewise msme examples/purchases.csv --parties examples/suppliers.csv --bank-rate 5.75 --as-of 2026-05-15
MSME payments as of 15-05-2026: Section 15 limit, Section 16 interest at 17.25% (3 × bank rate 5.75%)

Supplier         Bill    Pay by           Amount  Paid late     Unpaid  Interest        Status
---------------  ------  ----------  -----------  ---------  ---------  --------  ------------
Kumar Castings   KC-77   15-04-2026  2,40,000.00          -          -         -       on time
Laxmi Packaging  LP-201  04-02-2026    60,000.00  60,000.00          -    170.14   6 days late
Laxmi Packaging  LP-233  22-03-2026    45,000.00          -  45,000.00  1,143.05  54 days late
Ravi Prints      RP-9    04-04-2026    18,000.00          -          -         -       on time
---------------  ------  ----------  -----------  ---------  ---------  --------  ------------
Total                                3,63,000.00  60,000.00  45,000.00  1,313.19

Pay these now (past the legal limit):
  Laxmi Packaging LP-233: 45,000.00, 54 days late, interest so far 1,143.05

Interest under Section 16 is not deductible as an expense (Section 23 of the MSMED Act).
```

And the year-end check:

```text
$ agewise 43bh examples/purchases.csv --parties examples/suppliers.csv --year-end 2026-03-31 --as-of 2026-05-15
Section 43B(h): micro and small suppliers' bills owed on 31-03-2026 (checked 15-05-2026)

Supplier         Bill    Pay by       Owed at YE  Paid in time  Disallowed  Pending
---------------  ------  ----------  -----------  ------------  ----------  -------
Kumar Castings   KC-77   15-04-2026  1,40,000.00   1,40,000.00           -        -
Laxmi Packaging  LP-233  22-03-2026    45,000.00             -   45,000.00        -
Ravi Prints      RP-9    04-04-2026    18,000.00     18,000.00           -        -
---------------  ------  ----------  -----------  ------------  ----------  -------
Total                                2,03,000.00   1,58,000.00   45,000.00     0.00
```

In the example, Kumar Castings agreed to 60 days of credit. The law caps that at 45, so the bill had to be paid by 15 April. Ravi Prints had no written terms, so the limit was 15 days.

## Install and use

```bash
pip install git+https://github.com/Sumitrcs/agewise
agewise ageing sales.csv --as-of 2026-03-31 --parties customers.csv [--detail] [--basis invoice] [--buckets 30,60,90,180] [--json]
agewise msme purchases.csv --parties suppliers.csv --bank-rate 5.75 [--as-of 2026-05-15]
agewise 43bh purchases.csv --parties suppliers.csv --year-end 2026-03-31 [--as-of 2026-05-15]
```

**The ledger** is a CSV with one row per invoice, payment or credit note. You can export one from Tally (Day Book or a party ledger) or from a spreadsheet.

```csv
date,party,type,ref,amount,due_date,against
2026-01-15,Gupta Electronics,invoice,INV-120,"1,25,000",,
2026-02-28,Gupta Electronics,payment,NEFT-2201,"1,25,000",,INV-120
```

- `type`: `invoice` (or `bill`, `sale`, `purchase`), `payment` (or `receipt`), or `credit` (a credit or debit note).
- Amounts are always positive; the type says which way the money went. They can be written as `1,25,000`, `₹ 999.50` or `Rs. 12`.
- Dates can be written as `2026-03-31`, `31-03-2026`, `31/03/2026` or `31-Mar-2026`.
- `due_date` and `against` (the bill a payment is for) are optional.

**The party list** gives each customer's or supplier's agreed credit days, and whether a supplier is a `micro`, `small` or `medium` enterprise (from their Udyam certificate). Leave `credit_days` empty when nothing was agreed in writing.

**The bank rate** is the RBI's *bank rate*. That's the repo rate plus 0.25%, and it is not the repo rate itself. It changes with monetary policy, so agewise asks for it rather than guessing: check the RBI website for the rate that applies.

## How it works

```text
agewise/ledger.py   reading the CSVs, and matching payments to invoices
agewise/ageing.py   buckets, totals, DSO
agewise/msme.py     Section 15 due dates, Section 16 interest, Section 43B(h)
agewise/report.py   tables and Indian number formatting
agewise/cli.py      the command line
```

### 1. Matching payments to invoices

A customer rarely pays exactly one invoice. They send ₹30,000 against bills of ₹48,000 and ₹36,500. To know which bills are still open, every payment has to be **allocated**.

agewise does what most accountants do:

1. If the payment names a bill (`against`), pay that first.
2. Spread the rest **first in, first out**: the bill due earliest gets cleared first.
3. Money left over, when everything is paid, is an **advance**. The party's next invoice uses it up.

Entries are processed in date order. On the same day, invoices come first, so a payment made on the day of the bill can settle it. Each invoice keeps a list of `(date, amount)` settlements, which lets later steps ask "what was still owed on 31 March?"

The tests check this with 300 random ledgers. Every time, money must balance (billed − paid = outstanding), no bill can be overpaid, and an advance can only exist when nothing is open.

### 2. Ageing buckets

For each open bill, ageing counts **days past the due date**. The due date is the one in the file, or the invoice date plus the party's credit days. Then it drops the amount into a bucket: *Not due*, 1–30, 31–60, 61–90, 90+.

A bill 30 days late is in "1–30", and one 31 days late is in "31–60". Off-by-one mistakes at the edges are common, so the tests check every edge. Use `--basis invoice` to age from the invoice date instead, and `--buckets` to choose your own limits.

### 3. DSO

**Days sales outstanding** answers "how many days of sales are sitting unpaid?":

```text
DSO = amount owed ÷ credit sales in the last 90 days × 90
    = 2,59,750 ÷ 3,23,750 × 90 = 72.2 days
```

If your terms are 30 days and DSO is 72, customers are paying more than a month late on average.

### 4. The MSME 45-day rule

The MSMED Act, 2006 protects micro and small suppliers:

- **Section 15**: the buyer must pay by the agreed date, and that date can't be more than **45 days** after acceptance. With no written agreement, the limit is **15 days**. In code, that's `min(credit_days, 45)`, or 15 when nothing was agreed. agewise takes the invoice date as the acceptance date.
- **Section 16**: if the buyer pays late, it owes **compound interest with monthly rests at three times the RBI bank rate**, from the day after the due date. agewise compounds by rate ÷ 12 for each full calendar month late. Leftover days add simple interest on the compounded amount. For example, 60,000 paid 6 days late at 17.25% costs 60,000 × 17.25% × 6/365 = ₹170.14.
- **Section 23**: that interest can't be deducted as an expense.

### 5. Section 43B(h): the year-end deduction

Since FY 2023-24, the Income-tax Act says a bill from a micro or small enterprise is deductible in the year it's **paid**, unless it's paid within the Section 15 limit. So at the year end, each MSE bill still owed falls into one of three groups:

| What happened | Effect on this year |
|---|---|
| Paid after 31 March but by its Section 15 date | Deductible this year: **paid in time** |
| Paid after its Section 15 date, or still unpaid past it | **Disallowed**: add it back, and deduct it in the year it's paid |
| Unpaid, and its Section 15 date hasn't come yet | **Pending**: pay on time to keep the deduction |

Run it during April and May with `--as-of` set to today. The "Pending" column then shows which bills to pay first, and when.

Medium enterprises, and suppliers who aren't MSMEs, aren't covered, so they never appear here. Traders registered on Udyam are also generally outside the Act's payment rules. Mark only suppliers who are covered as micro or small.

### 6. Exact money

Every amount is a `Decimal` rounded to paise, never a float. `0.1 + 0.2` is exactly `0.3`, so totals add up to the last paisa. `inr()` prints amounts the Indian way: the last three digits, then groups of two (`1,23,45,678.50`).

## How it's tested

There are 28 tests with pytest, run on Python 3.10–3.13. They cover:

- reading dates, amounts and CSVs, with errors that name the line;
- FIFO allocation, payments that name a bill, same-day ordering, advances, and due dates taken from the file or from the party's terms;
- 300 random ledgers where money must always balance;
- every bucket edge, both ageing bases, and DSO;
- Section 15 dates (the 45-day cap, the 15-day default, and paying exactly on the due date);
- Section 16 interest checked against hand calculations: simple for part of a month, compound for 3 months exactly, and 12 months giving 19.56%, more than the 18% simple rate;
- every Section 43B(h) case;
- Indian number formatting;
- the CLI's reports, JSON output and errors.

Mutation checks were also run: deliberately breaking the 45-day cap, the "× 3" rate, the on-time comparison and the same-day ordering each makes a test fail.

**This is a working aid, not tax advice.** Check what it finds with your accountant, especially whether a supplier is covered by the MSMED Act.

## What you'll learn

- How accountants match payments to invoices (FIFO, named bills, advances), and why it matters
- Ageing buckets, overdue percentage and DSO: how businesses track the cash they're owed
- Turning a law into code: Sections 15, 16 and 23 of the MSMED Act, and Section 43B(h)
- Compound interest with monthly rests, and date arithmetic with calendar months
- Money done right with `Decimal`, and Indian digit grouping
- Testing with properties ("money must balance") and mutation checks, not just examples

## Try it yourself

1. **Party statements.** Add `agewise statement PARTY` that prints a running-balance statement you could email to a customer.
2. **Reminder list.** Print bills that fall due in the next 7 days, grouped by customer, with phone and email from the party list.
3. **Tally import.** Read Tally's XML export of bills (Bill-wise details) directly, instead of a CSV.
4. **Form MSME-1.** Companies report dues to MSEs outstanding for more than 45 days every half year. Produce that list for a given period.
5. **Charts.** Write the ageing totals as an SVG bar chart for a monthly report.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
