"""Reading and writing rupee amounts the Indian way: 1,50,000 and 1.5L."""

from __future__ import annotations

import re

_SUFFIXES = {"k": 1e3, "l": 1e5, "lakh": 1e5, "lac": 1e5, "cr": 1e7, "crore": 1e7}


class AmountError(ValueError):
    pass


def parse_amount(text: str) -> float:
    """"5000", "25,000", "₹1,50,000", "1.5L", "2 lakh", "1cr" → a number of rupees."""
    s = str(text).strip().lower().replace(",", "").replace("₹", "").replace("rs.", "").replace("rs", "").strip()
    m = re.fullmatch(r"(-?\d+(?:\.\d+)?)\s*([a-z]*)", s)
    if not m or (m.group(2) and m.group(2) not in _SUFFIXES):
        raise AmountError(f"not an amount: {text!r} (examples: 5000, 25,000, 1.5L, 2cr)")
    return float(m.group(1)) * _SUFFIXES.get(m.group(2), 1)


def group_indian(n: int) -> str:
    """1234567 → "12,34,567": the last three digits, then groups of two."""
    s = str(abs(n))
    head, tail = s[:-3], s[-3:]
    groups = []
    while len(head) > 2:
        groups.insert(0, head[-2:])
        head = head[:-2]
    if head:
        groups.insert(0, head)
    return ("-" if n < 0 else "") + ",".join(groups + [tail])


def inr(amount: float, paise: bool = False) -> str:
    """₹12,34,567 (or ₹12,34,567.89 with paise=True)."""
    sign = "-" if amount < 0 else ""
    amount = abs(amount)
    if paise:
        rupees, p = divmod(round(amount * 100), 100)
        return f"{sign}₹{group_indian(rupees)}.{p:02d}"
    return f"{sign}₹{group_indian(round(amount))}"


def short_inr(amount: float) -> str:
    """₹1.25 Cr, ₹48.6 L, ₹5,000: how amounts are said out loud in India."""
    a = abs(amount)
    sign = "-" if amount < 0 else ""
    if a >= 1e7:
        return f"{sign}₹{a / 1e7:.2f} Cr"
    if a >= 1e5:
        return f"{sign}₹{a / 1e5:.2f} L"
    return inr(amount)


def pct(rate: float) -> str:
    return f"{rate * 100:.2f}%"
