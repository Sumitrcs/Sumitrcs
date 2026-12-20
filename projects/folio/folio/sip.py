"""SIP and goal planning.

A SIP (systematic investment plan) invests a fixed amount every month. The
calculators on mutual fund websites use a monthly rate of (yearly rate / 12)
and assume each instalment is invested at the start of its month, so it
earns a full month of growth. This module does the same, so its numbers
can be checked against them.
"""

from __future__ import annotations

from dataclasses import dataclass


class PlanError(ValueError):
    pass


@dataclass
class SipResult:
    invested: float
    value: float
    yearly: list[tuple[int, float, float]]  # (year, invested so far, value at year end)

    @property
    def gain(self) -> float:
        return self.value - self.invested


def sip(monthly: float, years: int, yearly_rate: float, step_up: float = 0.0) -> SipResult:
    """Grow a monthly SIP. step_up raises the instalment once a year (0.10 = 10%)."""
    if monthly <= 0 or years <= 0:
        raise PlanError("monthly amount and years must be positive")
    if yearly_rate <= -1 or step_up < 0:
        raise PlanError("rate must be above -100% and step-up can't be negative")
    i = yearly_rate / 12
    value = invested = 0.0
    instalment = monthly
    yearly = []
    for year in range(1, years + 1):
        for _ in range(12):
            value = (value + instalment) * (1 + i)  # invest, then a month of growth
            invested += instalment
        yearly.append((year, invested, value))
        instalment *= 1 + step_up
    return SipResult(invested, value, yearly)


def sip_closed_form(monthly: float, years: int, yearly_rate: float) -> float:
    """The textbook formula for a flat SIP: P × ((1+i)^n − 1) / i × (1+i)."""
    i = yearly_rate / 12
    n = years * 12
    if i == 0:
        return monthly * n
    return monthly * ((1 + i) ** n - 1) / i * (1 + i)


def lumpsum(amount: float, years: float, yearly_rate: float) -> float:
    """A one-time investment compounded yearly."""
    return amount * (1 + yearly_rate) ** years


def monthly_for_goal(target: float, years: int, yearly_rate: float, step_up: float = 0.0) -> float:
    """The starting monthly SIP that reaches `target` in `years`.

    The final value is proportional to the starting instalment (doubling
    every instalment doubles the result), so one trial run with ₹1 gives
    the answer by simple division."""
    if target <= 0:
        raise PlanError("target must be positive")
    per_rupee = sip(1.0, years, yearly_rate, step_up).value
    return target / per_rupee


def inflate(amount: float, years: float, inflation: float) -> float:
    """What today's amount will cost in `years` at a yearly inflation rate."""
    return amount * (1 + inflation) ** years
