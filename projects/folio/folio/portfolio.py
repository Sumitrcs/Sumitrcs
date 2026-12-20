"""A mutual fund portfolio from a list of transactions.

transactions.csv (one row per purchase, SIP instalment or redemption):

    date,fund,amount,units
    2024-01-05,Nifty 50 Index Fund,5000,21.739
    2024-06-10,Nifty 50 Index Fund,-8000,-30.1      <- a redemption: money out of the fund

Positive amount = money you invested; negative = money you got back
(redemptions, dividend payouts). Units bought are positive, units sold
negative. Today's value comes from each fund's latest NAV.
"""

from __future__ import annotations

import csv
from collections import defaultdict
from dataclasses import dataclass, field
from datetime import date, datetime
from typing import Iterable, TextIO

from .money import AmountError, parse_amount
from .returns import ReturnsError, xirr


class PortfolioError(ValueError):
    pass


@dataclass
class Txn:
    date: date
    fund: str
    amount: float  # + invested, - received
    units: float


@dataclass
class Holding:
    fund: str
    invested: float = 0.0
    received: float = 0.0
    units: float = 0.0
    nav: float = 0.0
    flows: list[tuple[date, float]] = field(default_factory=list)  # the investor's view: in = negative
    xirr: float | None = None
    first: date | None = None

    @property
    def value(self) -> float:
        return self.units * self.nav

    @property
    def gain(self) -> float:
        return self.value + self.received - self.invested

    @property
    def absolute(self) -> float | None:
        return self.gain / self.invested if self.invested else None


DATE_FORMATS = ("%Y-%m-%d", "%d-%m-%Y", "%d/%m/%Y", "%d-%b-%Y", "%d %b %Y")


def parse_date(text: str) -> date:
    """2024-01-05, 05-01-2024, 05/01/2024 or 05-Jan-2024 (day first, as Indian statements write it)."""
    for fmt in DATE_FORMATS:
        try:
            return datetime.strptime(text.strip(), fmt).date()
        except ValueError:
            continue
    raise PortfolioError(f"not a date: {text!r} (use 2024-01-05 or 05-01-2024)")


def read_transactions(f: TextIO) -> list[Txn]:
    reader = csv.DictReader(f)
    fields = {(name or "").strip().lower() for name in reader.fieldnames or []}
    missing = {"date", "fund", "amount", "units"} - fields
    if missing:
        raise PortfolioError(f"transactions file is missing column(s): {', '.join(sorted(missing))}")
    txns = []
    for line, row in enumerate(reader, start=2):
        row = {(k or "").strip().lower(): (v or "").strip() for k, v in row.items()}
        if not any(row.values()):
            continue
        try:
            txns.append(Txn(parse_date(row["date"]), row["fund"], parse_amount(row["amount"]), float(row["units"] or 0)))
        except (PortfolioError, AmountError, ValueError) as e:
            raise PortfolioError(f"line {line}: {e}") from None
        if not row["fund"]:
            raise PortfolioError(f"line {line}: empty fund name")
    if not txns:
        raise PortfolioError("no transactions found")
    return txns


def read_navs(f: TextIO) -> dict[str, float]:
    """navs.csv: fund,nav (other columns, such as a date, are ignored)."""
    reader = csv.DictReader(f)
    navs = {}
    for line, row in enumerate(reader, start=2):
        row = {(k or "").strip().lower(): (v or "").strip() for k, v in row.items()}
        try:
            navs[row["fund"]] = float(row["nav"])
        except (KeyError, ValueError):
            raise PortfolioError(f"navs file line {line}: need fund and nav columns with a number") from None
    return navs


def build(txns: Iterable[Txn], navs: dict[str, float], as_of: date) -> tuple[list[Holding], Holding]:
    """Per-fund holdings and a "total" holding for the whole portfolio."""
    holdings: dict[str, Holding] = {}
    for t in sorted(txns, key=lambda t: t.date):
        if t.date > as_of:
            raise PortfolioError(f"{t.fund}: transaction on {t.date} is after the valuation date {as_of}")
        h = holdings.setdefault(t.fund, Holding(t.fund, first=t.date))
        if t.amount >= 0:
            h.invested += t.amount
        else:
            h.received += -t.amount
        h.units += t.units
        h.flows.append((t.date, -t.amount))
    missing = [f for f, h in holdings.items() if h.units > 1e-6 and f not in navs]
    if missing:
        raise PortfolioError(f"no NAV given for: {', '.join(missing)}")
    total = Holding("Total", first=min(h.first for h in holdings.values()))
    for h in holdings.values():
        if h.units < -1e-6:
            raise PortfolioError(f"{h.fund}: more units sold than bought ({h.units:.3f})")
        if abs(h.units) <= 1e-6:
            h.units = 0.0
        h.nav = navs.get(h.fund, 0.0)
        flows = h.flows + ([(as_of, h.value)] if h.value > 0 else [])
        h.xirr = _safe_xirr(flows)
        total.invested += h.invested
        total.received += h.received
        total.flows += h.flows
    total_value = sum(h.value for h in holdings.values())
    # The total "holds" one unit worth the whole portfolio, so value works out.
    total.units, total.nav = (1.0, total_value) if total_value else (0.0, 0.0)
    total.xirr = _safe_xirr(total.flows + ([(as_of, total_value)] if total_value > 0 else []))
    return sorted(holdings.values(), key=lambda h: -h.value), total


def _safe_xirr(flows: list[tuple[date, float]]) -> float | None:
    # Merge flows on the same day first: a buy and a sell on one date are
    # really one net flow.
    merged: dict[date, float] = defaultdict(float)
    for d, a in flows:
        merged[d] += a
    try:
        return xirr(list(merged.items()))
    except ReturnsError:
        return None  # e.g. bought today: no time has passed, so no yearly rate
