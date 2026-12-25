"""Paying micro and small suppliers on time: the MSMED Act's 45-day rule.

India's MSMED Act, 2006 protects micro and small suppliers:

* Section 15: a buyer must pay by the date agreed in writing, and that
  date can't be more than 45 days after the goods or services are
  accepted. With no written agreement, the limit is 15 days.
* Section 16: if the buyer pays late, it owes the supplier compound
  interest, with monthly rests, at three times the bank rate notified
  by the Reserve Bank, from the day after the due date.
* Section 43B(h) of the Income-tax Act (from FY 2023-24): an amount owed
  to a micro or small enterprise that isn't paid within the Section 15
  limit can only be deducted as an expense in the year it is actually
  paid. So a bill still unpaid at the year end, and then paid late,
  moves out of this year's profit and loss deduction.

This module works those out from a purchases ledger. It treats the
invoice date as the date of acceptance (a supplier's goods are deemed
accepted on delivery unless objected to), and leaves out traders and
medium enterprises for 43B(h), as the law does: the party list says
which suppliers are micro or small.
"""

from __future__ import annotations

import calendar
from dataclasses import dataclass
from datetime import date, timedelta
from decimal import Decimal, ROUND_HALF_UP

from .ledger import Book, Party

MAX_AGREED_DAYS = 45
NO_AGREEMENT_DAYS = 15
PAISA = Decimal("0.01")


def statutory_due(invoice_date: date, credit_days: int | None) -> date:
    """The latest date allowed by Section 15."""
    days = NO_AGREEMENT_DAYS if credit_days is None else min(credit_days, MAX_AGREED_DAYS)
    return invoice_date + timedelta(days=days)


def add_months(d: date, months: int) -> date:
    """The same day `months` later, clamped to the month's end (31 Jan + 1 → 28/29 Feb)."""
    y, m = divmod(d.month - 1 + months, 12)
    year, month = d.year + y, m + 1
    return date(year, month, min(d.day, calendar.monthrange(year, month)[1]))


def late_interest(amount: Decimal, due: date, paid: date, annual_rate: Decimal) -> Decimal:
    """Section 16 interest on `amount` due on `due` and paid on `paid`.

    Compound interest with monthly rests: for each full month late the
    balance grows by rate/12, then the leftover days earn simple
    interest on the compounded balance (by the day, out of 365).
    """
    if paid <= due or amount <= 0:
        return Decimal(0)
    months = 0
    while add_months(due, months + 1) <= paid:
        months += 1
    leftover_days = (paid - add_months(due, months)).days
    monthly = annual_rate / 100 / 12
    balance = amount * (1 + monthly) ** months
    balance *= 1 + annual_rate / 100 * leftover_days / 365
    return (balance - amount).quantize(PAISA, ROUND_HALF_UP)


@dataclass
class Delay:
    supplier: str
    msme: str
    ref: str
    invoice_date: date
    due: date
    amount: Decimal
    on_time: Decimal  # paid by the due date
    late: list[tuple[date, Decimal, int, Decimal]]  # paid on, amount, days late, interest
    unpaid: Decimal  # still owed at as_of
    unpaid_days_late: int
    unpaid_interest: Decimal  # accrued up to as_of on the unpaid part

    @property
    def interest(self) -> Decimal:
        return sum((x[3] for x in self.late), Decimal(0)) + self.unpaid_interest


def delays(books: dict[str, Book], parties: dict[str, Party], as_of: date, bank_rate: Decimal) -> list[Delay]:
    """Every MSME purchase invoice, with what was paid late and the interest."""
    rate = bank_rate * 3
    out = []
    for name, book in sorted(books.items(), key=lambda kv: kv[0].lower()):
        party = parties.get(name)
        if not party or party.msme not in ("micro", "small"):
            continue
        for inv in book.invoices:
            due = statutory_due(inv.date, party.credit_days)
            on_time = sum((a for d, a in inv.settlements if d <= due), Decimal(0))
            late = [(d, a, (d - due).days, late_interest(a, due, d, rate)) for d, a in inv.settlements if d > due]
            unpaid = inv.outstanding
            overdue = unpaid > 0 and as_of > due
            out.append(Delay(
                supplier=name, msme=party.msme, ref=inv.ref, invoice_date=inv.date, due=due, amount=inv.amount,
                on_time=on_time, late=late, unpaid=unpaid,
                unpaid_days_late=(as_of - due).days if overdue else 0,
                unpaid_interest=late_interest(unpaid, due, as_of, rate) if overdue else Decimal(0),
            ))
    return out


@dataclass
class YearEndItem:
    supplier: str
    ref: str
    invoice_date: date
    due: date
    owed_at_year_end: Decimal
    allowed: Decimal  # paid after the year end but by the due date: still deductible this year
    disallowed: Decimal  # paid late, or still unpaid after the due date: deductible only when paid
    pending: Decimal  # unpaid, but the due date hasn't come yet: decide by paying on time


def section_43bh(books: dict[str, Book], parties: dict[str, Party], year_end: date, as_of: date) -> list[YearEndItem]:
    """Bills from micro and small suppliers still owed at `year_end`,
    split by what happens to their deduction for that year.

    Pass an `as_of` after the year end (and a ledger that includes the
    later payments) to see how the bills were actually settled.
    """
    out = []
    for name, book in sorted(books.items(), key=lambda kv: kv[0].lower()):
        party = parties.get(name)
        if not party or party.msme not in ("micro", "small"):
            continue
        for inv in book.invoices:
            if inv.date > year_end:
                continue
            owed = inv.outstanding_on(year_end)
            if owed <= 0:
                continue
            due = statutory_due(inv.date, party.credit_days)
            after = [(d, a) for d, a in inv.settlements if d > year_end]
            allowed = sum((a for d, a in after if d <= due), Decimal(0))
            late = sum((a for d, a in after if d > due), Decimal(0))
            unpaid = owed - allowed - late
            if as_of > due:
                disallowed, pending = late + unpaid, Decimal(0)
            else:
                disallowed, pending = late, unpaid
            out.append(YearEndItem(name, inv.ref, inv.date, due, owed, allowed, disallowed, pending))
    return out
