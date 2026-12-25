"""Reading a ledger of invoices and payments, and matching them up.

A ledger is a list of entries for many parties (customers or suppliers):
invoices raise what a party owes, payments and credit notes reduce it.
To know *which* invoices are still open, every payment has to be
allocated to invoices. Businesses usually do this first-in, first-out:
a payment clears the oldest bill first, unless it names the bill it is for.
"""

from __future__ import annotations

import csv
from dataclasses import dataclass, field
from datetime import date, datetime
from decimal import Decimal, InvalidOperation
from typing import Iterable, TextIO

INVOICE = "invoice"
PAYMENT = "payment"
CREDIT = "credit"  # a credit note: reduces what is owed, like a payment
KINDS = {
    "invoice": INVOICE, "bill": INVOICE, "sale": INVOICE, "purchase": INVOICE,
    "payment": PAYMENT, "receipt": PAYMENT,
    "credit": CREDIT, "credit_note": CREDIT, "credit note": CREDIT, "debit_note": CREDIT,
}


class LedgerError(ValueError):
    """A problem with the input, with the line number it was found on."""


@dataclass(frozen=True)
class Entry:
    date: date
    party: str
    kind: str
    ref: str
    amount: Decimal
    due: date | None = None  # for invoices, when given in the file
    against: str = ""  # for payments: the invoice ref it was meant for


@dataclass
class Invoice:
    party: str
    ref: str
    date: date
    amount: Decimal
    due: date | None
    settlements: list[tuple[date, Decimal]] = field(default_factory=list)

    @property
    def paid(self) -> Decimal:
        return sum((amt for _, amt in self.settlements), Decimal(0))

    @property
    def outstanding(self) -> Decimal:
        return self.amount - self.paid

    def outstanding_on(self, day: date) -> Decimal:
        """What was still owed at the end of `day`."""
        return self.amount - sum((amt for d, amt in self.settlements if d <= day), Decimal(0))


@dataclass
class Party:
    name: str
    credit_days: int | None = None  # agreed credit period; None = not agreed
    msme: str = ""  # "micro", "small", "medium" or "" (not an MSME / unknown)


@dataclass
class Book:
    """One party's invoices after allocation, plus any unused advance."""

    party: str
    invoices: list[Invoice]
    advance: Decimal = Decimal(0)

    @property
    def outstanding(self) -> Decimal:
        return sum((i.outstanding for i in self.invoices), Decimal(0)) - self.advance


def parse_date(text: str) -> date:
    text = text.strip()
    for fmt in ("%Y-%m-%d", "%d-%m-%Y", "%d/%m/%Y", "%d.%m.%Y", "%d-%b-%Y", "%d %b %Y"):
        try:
            return datetime.strptime(text, fmt).date()
        except ValueError:
            pass
    raise ValueError(f"can't read the date {text!r} (use 2026-03-31 or 31-03-2026)")


def parse_amount(text: str) -> Decimal:
    cleaned = text.strip().replace(",", "").replace("₹", "").replace("Rs.", "").replace("Rs", "").strip()
    try:
        value = Decimal(cleaned)
    except InvalidOperation:
        raise ValueError(f"can't read the amount {text!r}") from None
    if not value.is_finite() or value <= 0:
        raise ValueError(f"amounts must be positive, got {text!r} (the type column says which way money moved)")
    return value.quantize(Decimal("0.01"))


def read_ledger(f: TextIO) -> list[Entry]:
    """Reads a CSV with columns date, party, type, ref, amount and,
    optionally, due_date and against."""
    reader = csv.DictReader(f)
    fields = {(name or "").strip().lower() for name in reader.fieldnames or []}
    missing = {"date", "party", "type", "amount"} - fields
    if missing:
        raise LedgerError(f"the ledger needs columns {', '.join(sorted(missing))}")
    entries = []
    for n, row in enumerate(reader, start=2):
        row = {(k or "").strip().lower(): (v or "").strip() for k, v in row.items()}
        if not any(row.values()):
            continue
        try:
            kind = KINDS.get(row["type"].lower())
            if kind is None:
                raise ValueError(f"unknown type {row['type']!r} (use invoice, payment or credit)")
            if not row["party"]:
                raise ValueError("party is empty")
            entries.append(Entry(
                date=parse_date(row["date"]),
                party=row["party"],
                kind=kind,
                ref=row.get("ref", "") or f"line {n}",
                amount=parse_amount(row["amount"]),
                due=parse_date(row["due_date"]) if row.get("due_date") else None,
                against=row.get("against", ""),
            ))
        except ValueError as e:
            raise LedgerError(f"line {n}: {e}") from None
    return entries


def read_parties(f: TextIO) -> dict[str, Party]:
    """Reads a CSV with columns party, credit_days and msme."""
    parties = {}
    for n, row in enumerate(csv.DictReader(f), start=2):
        row = {(k or "").strip().lower(): (v or "").strip() for k, v in row.items()}
        name = row.get("party", "")
        if not name:
            continue
        days = row.get("credit_days", "")
        msme = row.get("msme", "").lower()
        if msme in ("no", "none", "-", "n"):
            msme = ""
        if msme not in ("", "micro", "small", "medium"):
            raise LedgerError(f"parties line {n}: msme must be micro, small, medium or no, got {msme!r}")
        try:
            credit_days = int(days) if days else None
        except ValueError:
            raise LedgerError(f"parties line {n}: credit_days must be a whole number, got {days!r}") from None
        if credit_days is not None and credit_days < 0:
            raise LedgerError(f"parties line {n}: credit_days can't be negative")
        parties[name] = Party(name, credit_days, msme)
    return parties


def allocate(entries: Iterable[Entry], as_of: date, parties: dict[str, Party] | None = None) -> dict[str, Book]:
    """Matches payments to invoices, party by party, up to and including as_of.

    A payment goes first to the invoice it names (if any), then to the
    oldest open invoices. Money left over is an advance, used up by the
    party's next invoices.
    """
    parties = parties or {}
    by_party: dict[str, list[Entry]] = {}
    for e in entries:
        if e.date <= as_of:
            by_party.setdefault(e.party, []).append(e)

    books = {}
    for name, items in by_party.items():
        # Same day: invoices first, so a payment made on the day of the
        # bill can settle it.
        items.sort(key=lambda e: (e.date, e.kind != INVOICE))
        terms = parties.get(name, Party(name))
        book = Book(name, [])
        for e in items:
            if e.kind == INVOICE:
                due = e.due
                if due is None and terms.credit_days is not None:
                    due = date.fromordinal(e.date.toordinal() + terms.credit_days)
                inv = Invoice(name, e.ref, e.date, e.amount, due)
                book.invoices.append(inv)
                if book.advance > 0:
                    used = min(book.advance, inv.amount)
                    inv.settlements.append((e.date, used))
                    book.advance -= used
            else:
                left = e.amount
                named = [i for i in book.invoices if e.against and i.ref == e.against and i.outstanding > 0]
                oldest_first = sorted((i for i in book.invoices if i.outstanding > 0), key=lambda i: (i.due or i.date, i.date))
                for inv in named + oldest_first:
                    if left <= 0:
                        break
                    take = min(left, inv.outstanding)
                    if take > 0:
                        inv.settlements.append((e.date, take))
                        left -= take
                book.advance += left
        books[name] = book
    return books
