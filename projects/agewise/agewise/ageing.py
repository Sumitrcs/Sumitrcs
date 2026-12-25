"""Ageing: sorting what is owed by how late it is."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import date
from decimal import Decimal

from .ledger import Book, Entry, INVOICE

DEFAULT_LIMITS = (30, 60, 90)


def bucket_labels(limits: tuple[int, ...] = DEFAULT_LIMITS, basis: str = "due") -> list[str]:
    """("Not due", "1-30", "31-60", "61-90", "90+") for the due-date basis;
    ("0-30", "31-60", ...) when ageing from the invoice date."""
    labels = ["Not due"] if basis == "due" else []
    low = 1 if basis == "due" else 0
    for high in limits:
        labels.append(f"{low}-{high}")
        low = high + 1
    labels.append(f"{limits[-1]}+")
    return labels


def bucket_for(days: int, limits: tuple[int, ...] = DEFAULT_LIMITS, basis: str = "due") -> int:
    """The index of the bucket for an item `days` old (or overdue)."""
    if basis == "due":
        if days <= 0:
            return 0
        offset = 1
    else:
        days = max(days, 0)
        offset = 0
    for i, high in enumerate(limits):
        if days <= high:
            return i + offset
    return len(limits) + offset


@dataclass
class Row:
    party: str
    buckets: list[Decimal]
    advance: Decimal
    oldest_days: int  # the most overdue open invoice, in days
    items: list[tuple[str, date, date, int, Decimal]] = field(default_factory=list)  # ref, date, ref date, days, amount

    @property
    def total(self) -> Decimal:
        return sum(self.buckets, Decimal(0)) - self.advance


@dataclass
class Ageing:
    as_of: date
    basis: str
    labels: list[str]
    rows: list[Row]

    @property
    def totals(self) -> list[Decimal]:
        return [sum((r.buckets[i] for r in self.rows), Decimal(0)) for i in range(len(self.labels))]

    @property
    def advances(self) -> Decimal:
        return sum((r.advance for r in self.rows), Decimal(0))

    @property
    def total(self) -> Decimal:
        return sum(self.totals, Decimal(0)) - self.advances

    def overdue_share(self) -> Decimal:
        """The fraction of the gross amount owed that is past its due date."""
        gross = sum(self.totals, Decimal(0))
        if self.basis != "due" or gross == 0:
            return Decimal(0)
        return (gross - self.totals[0]) / gross


def age(books: dict[str, Book], as_of: date, limits: tuple[int, ...] = DEFAULT_LIMITS, basis: str = "due") -> Ageing:
    if basis not in ("due", "invoice"):
        raise ValueError("basis must be 'due' or 'invoice'")
    if list(limits) != sorted(set(limits)) or not limits or limits[0] < 1:
        raise ValueError("bucket limits must be increasing whole numbers, e.g. 30,60,90")
    labels = bucket_labels(limits, basis)
    rows = []
    for name in sorted(books, key=str.lower):
        book = books[name]
        row = Row(name, [Decimal(0)] * len(labels), book.advance, 0)
        for inv in book.invoices:
            owed = inv.outstanding
            if owed <= 0:
                continue
            # With no due date (no terms given), a bill is due when issued.
            ref_date = (inv.due or inv.date) if basis == "due" else inv.date
            days = (as_of - ref_date).days
            row.buckets[bucket_for(days, limits, basis)] += owed
            row.oldest_days = max(row.oldest_days, days)
            row.items.append((inv.ref, inv.date, ref_date, days, owed))
        if any(row.buckets) or row.advance:
            rows.append(row)
    return Ageing(as_of, basis, labels, rows)


def dso(entries: list[Entry], books: dict[str, Book], as_of: date, period_days: int = 90) -> Decimal | None:
    """Days sales outstanding: how many days of recent sales are still
    unpaid. (Amount owed ÷ sales in the last `period_days`) × period_days.
    None when there were no sales in the period."""
    start = date.fromordinal(as_of.toordinal() - period_days + 1)
    sales = sum((e.amount for e in entries if e.kind == INVOICE and start <= e.date <= as_of), Decimal(0))
    if sales == 0:
        return None
    owed = sum((b.outstanding for b in books.values()), Decimal(0))
    return (max(owed, Decimal(0)) / sales * period_days).quantize(Decimal("0.1"))
