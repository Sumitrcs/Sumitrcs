"""Text reports, with amounts in the Indian style (12,34,567.00)."""

from __future__ import annotations

from datetime import date
from decimal import Decimal

from .ageing import Ageing
from .msme import Delay, YearEndItem


def inr(amount: Decimal) -> str:
    """12345678.5 → '1,23,45,678.50': the last three digits, then pairs."""
    negative = amount < 0
    whole, frac = f"{abs(amount):.2f}".split(".")
    head, tail = whole[:-3], whole[-3:]
    groups = []
    while len(head) > 2:
        groups.insert(0, head[-2:])
        head = head[:-2]
    if head:
        groups.insert(0, head)
    text = ",".join(groups + [tail]) + "." + frac
    return f"-{text}" if negative else text


def fmt_date(d: date) -> str:
    return d.strftime("%d-%m-%Y")


def table(headers: list[str], rows: list[list[str]], right_from: int = 1) -> str:
    """A plain-text table; columns from `right_from` on are right-aligned (numbers)."""
    widths = [max(len(str(x)) for x in col) for col in zip(headers, *rows)]

    def line(cells: list[str]) -> str:
        return "  ".join(c.rjust(w) if i >= right_from else c.ljust(w) for i, (c, w) in enumerate(zip(cells, widths))).rstrip()

    rule = "  ".join("-" * w for w in widths)
    out = [line(headers), rule] + [line(r) for r in rows[:-1]]
    if rows:
        out += [rule, line(rows[-1])] if rows[-1][0] == "Total" else [line(rows[-1])]
    return "\n".join(out)


def ageing_report(a: Ageing, title: str, dso: Decimal | None = None, detail: bool = False) -> str:
    basis = "days past due date" if a.basis == "due" else "days since invoice date"
    out = [f"{title} as of {fmt_date(a.as_of)} ({basis})", ""]
    if not a.rows:
        return "\n".join(out + ["Nothing outstanding."])
    has_adv = a.advances != 0
    headers = ["Party", *a.labels] + (["Advance"] if has_adv else []) + ["Total"]
    rows = []
    for r in a.rows:
        cells = [r.party] + [inr(x) if x else "-" for x in r.buckets]
        if has_adv:
            cells.append(f"-{inr(r.advance)}" if r.advance else "-")
        rows.append(cells + [inr(r.total)])
    totals = ["Total"] + [inr(x) if x else "-" for x in a.totals]
    if has_adv:
        totals.append(f"-{inr(a.advances)}")
    rows.append(totals + [inr(a.total)])
    out.append(table(headers, rows))
    out.append("")
    if a.basis == "due":
        out.append(f"Overdue: {a.overdue_share() * 100:.1f}% of the amount owed")
    worst = sorted((r for r in a.rows if r.oldest_days > 0), key=lambda r: -r.oldest_days)[:3]
    if worst:
        out.append("Oldest: " + ", ".join(f"{r.party} ({r.oldest_days} days)" for r in worst))
    if dso is not None:
        out.append(f"DSO: {dso} days")
    if detail:
        for r in a.rows:
            out += ["", r.party]
            label = "due" if a.basis == "due" else "date"
            for ref, inv_date, ref_date, days, owed in r.items:
                late = f"{days} days overdue" if a.basis == "due" and days > 0 else ("not due" if a.basis == "due" else f"{days} days old")
                out.append(f"  {ref:<12} {fmt_date(inv_date)}  {label} {fmt_date(ref_date)}  {inr(owed):>14}  {late}")
            if r.advance:
                out.append(f"  {'advance':<12} {'':10}  {'':14}  {('-' + inr(r.advance)):>14}  paid ahead, not yet used")
    return "\n".join(out)


def msme_report(items: list[Delay], as_of: date, bank_rate: Decimal) -> str:
    out = [
        f"MSME payments as of {fmt_date(as_of)}: Section 15 limit, Section 16 interest at {bank_rate * 3}% "
        f"(3 × bank rate {bank_rate}%)",
        "",
    ]
    if not items:
        return "\n".join(out + ["No bills from suppliers marked micro or small."])
    rows = []
    for d in items:
        late_amt = sum((x[1] for x in d.late), Decimal(0))
        worst = max([x[2] for x in d.late] + [d.unpaid_days_late])
        status = "on time" if not late_amt and not d.unpaid_days_late else f"{worst} days late"
        if d.unpaid and not d.unpaid_days_late:
            status = "open, not due" if not late_amt else status
        rows.append([d.supplier, d.ref, fmt_date(d.due), inr(d.amount), inr(late_amt) if late_amt else "-",
                     inr(d.unpaid) if d.unpaid else "-", inr(d.interest) if d.interest else "-", status])
    total_interest = sum((d.interest for d in items), Decimal(0))
    rows.append(["Total", "", "", inr(sum((d.amount for d in items), Decimal(0))),
                 inr(sum((sum((x[1] for x in d.late), Decimal(0)) for d in items), Decimal(0))),
                 inr(sum((d.unpaid for d in items), Decimal(0))), inr(total_interest), ""])
    out.append(table(["Supplier", "Bill", "Pay by", "Amount", "Paid late", "Unpaid", "Interest", "Status"], rows, right_from=3))
    overdue = [d for d in items if d.unpaid_days_late]
    if overdue:
        out += ["", "Pay these now (past the legal limit):"]
        for d in sorted(overdue, key=lambda d: -d.unpaid_days_late):
            out.append(f"  {d.supplier} {d.ref}: {inr(d.unpaid)}, {d.unpaid_days_late} days late, interest so far {inr(d.unpaid_interest)}")
    out += ["", "Interest under Section 16 is not deductible as an expense (Section 23 of the MSMED Act)."]
    return "\n".join(out)


def section_43bh_report(items: list[YearEndItem], year_end: date, as_of: date) -> str:
    out = [f"Section 43B(h): micro and small suppliers' bills owed on {fmt_date(year_end)} (checked {fmt_date(as_of)})", ""]
    if not items:
        return "\n".join(out + ["Nothing owed to micro or small suppliers at the year end."])
    rows = [[i.supplier, i.ref, fmt_date(i.due), inr(i.owed_at_year_end), inr(i.allowed) if i.allowed else "-",
             inr(i.disallowed) if i.disallowed else "-", inr(i.pending) if i.pending else "-"] for i in items]
    total = lambda attr: inr(sum((getattr(i, attr) for i in items), Decimal(0)))  # noqa: E731
    rows.append(["Total", "", "", total("owed_at_year_end"), total("allowed"), total("disallowed"), total("pending")])
    out.append(table(["Supplier", "Bill", "Pay by", "Owed at YE", "Paid in time", "Disallowed", "Pending"], rows, right_from=3))
    out += [
        "",
        "Paid in time: paid after the year end but within the limit, so still deductible this year.",
        "Disallowed: add back to this year's income; deduct in the year it is paid.",
        "Pending: not due yet. Pay by the date shown to keep the deduction.",
    ]
    return "\n".join(out)
