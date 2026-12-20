"""Return calculations: XIRR, XNPV, CAGR and absolute return.

Absolute return answers "how much did I make?" and ignores time. CAGR
answers "at what yearly rate did one lump sum grow?". Neither works for a
SIP, where money goes in on many different dates. XIRR does: it is the one
yearly rate at which all your investments, grown to today, would add up to
exactly what you have now.
"""

from __future__ import annotations

import math
from datetime import date
from typing import Iterable, Sequence

Cashflow = tuple[date, float]  # negative = money you put in, positive = money you got (or have)


class ReturnsError(ValueError):
    pass


def _years(d: date, start: date) -> float:
    # Excel's XIRR counts actual days over a 365-day year; so do we, so the
    # answers match a spreadsheet.
    return (d - start).days / 365.0


def xnpv(rate: float, flows: Sequence[Cashflow]) -> float:
    """Net present value of dated cashflows at a yearly rate, as of the first date."""
    if rate <= -1:
        raise ReturnsError("rate must be above -100%")
    start = min(d for d, _ in flows)
    return sum(amount / (1 + rate) ** _years(d, start) for d, amount in flows)


def _xnpv_derivative(rate: float, flows: Sequence[Cashflow], start: date) -> float:
    return sum(-_years(d, start) * amount / (1 + rate) ** (_years(d, start) + 1) for d, amount in flows)


def xirr(flows: Iterable[Cashflow], guess: float = 0.1) -> float:
    """The yearly rate that makes the XNPV of the cashflows zero.

    First Newton's method (fast: a handful of steps from a good guess). If
    that wanders off or doesn't settle, bisection takes over: slower, but
    certain to find the answer once a rate with a positive XNPV and one with
    a negative XNPV have been found.
    """
    flows = sorted(flows)
    if len(flows) < 2:
        raise ReturnsError("need at least two cashflows")
    if not any(a < 0 for _, a in flows) or not any(a > 0 for _, a in flows):
        raise ReturnsError("need at least one investment (negative) and one return (positive)")
    if flows[0][0] == flows[-1][0]:
        raise ReturnsError("all cashflows are on the same day, so there is no yearly rate")
    start = flows[0][0]

    rate = guess
    for _ in range(50):
        try:
            value = xnpv(rate, flows)
            slope = _xnpv_derivative(rate, flows, start)
        except (OverflowError, ZeroDivisionError, ReturnsError):
            break
        if slope == 0 or not math.isfinite(value) or not math.isfinite(slope):
            break
        step = value / slope
        rate -= step
        if rate <= -1 or not math.isfinite(rate):
            break
        if abs(step) < 1e-12:
            return rate
    return _bisect(flows)


def _bisect(flows: Sequence[Cashflow]) -> float:
    def f(r: float) -> float:
        try:
            return xnpv(r, flows)
        except OverflowError:
            return math.inf if flows[0][1] > 0 else -math.inf

    low, high = -0.999999, 1.0
    f_low = f(low)
    while f(high) * f_low > 0:
        high *= 2
        if high > 1e9:
            raise ReturnsError("no rate makes these cashflows balance")
    for _ in range(300):
        mid = (low + high) / 2
        f_mid = f(mid)
        if f_mid == 0 or (high - low) < 1e-12:
            return mid
        if (f_mid > 0) == (f_low > 0):
            low, f_low = mid, f_mid
        else:
            high = mid
    return (low + high) / 2


def cagr(start_value: float, end_value: float, years: float) -> float:
    """Compound annual growth rate: (end / start) ** (1 / years) - 1."""
    if start_value <= 0 or years <= 0:
        raise ReturnsError("start value and years must be positive")
    if end_value < 0:
        raise ReturnsError("end value can't be negative")
    return (end_value / start_value) ** (1 / years) - 1


def absolute_return(invested: float, value: float) -> float:
    """(value - invested) / invested."""
    if invested <= 0:
        raise ReturnsError("invested amount must be positive")
    return (value - invested) / invested
