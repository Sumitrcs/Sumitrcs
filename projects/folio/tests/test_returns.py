import math
import random
from datetime import date, timedelta

import pytest

from folio.returns import ReturnsError, absolute_return, cagr, xirr, xnpv

# The worked example from the spreadsheet documentation for XIRR / XNPV.
EXAMPLE = [
    (date(2008, 1, 1), -10000),
    (date(2008, 3, 1), 2750),
    (date(2008, 10, 30), 4250),
    (date(2009, 2, 15), 3250),
    (date(2009, 4, 1), 2750),
]


def test_matches_spreadsheet_xirr_and_xnpv():
    assert xirr(EXAMPLE) == pytest.approx(0.373362535, abs=1e-8)  # the documented value, rounded
    assert xnpv(0.09, EXAMPLE) == pytest.approx(2086.65, abs=0.01)


def test_one_year_lump_sum_is_its_plain_return():
    flows = [(date(2023, 1, 1), -100_000), (date(2024, 1, 1), 112_000)]
    assert xirr(flows) == pytest.approx(0.12, abs=1e-9)


def test_order_of_cashflows_does_not_matter():
    shuffled = EXAMPLE[::-1]
    assert xirr(shuffled) == pytest.approx(xirr(EXAMPLE))


def test_losses_and_huge_gains():
    assert xirr([(date(2021, 1, 1), -1000), (date(2022, 1, 1), 500)]) == pytest.approx(-0.5, abs=1e-9)  # 2021 has 365 days
    # A tenfold gain in 6 months: Newton from 10% needs help from bisection.
    r = xirr([(date(2020, 1, 1), -1000), (date(2020, 7, 1), 10_000)])
    assert xnpv(r, [(date(2020, 1, 1), -1000), (date(2020, 7, 1), 10_000)]) == pytest.approx(0, abs=1e-6)
    assert r > 50
    # Almost everything lost.
    r = xirr([(date(2020, 1, 1), -1000), (date(2022, 1, 1), 1)])
    assert r == pytest.approx((1 / 1000) ** (1 / 2.0027) - 1, rel=1e-3)


def test_random_sips_always_balance():
    rng = random.Random(1)
    for _ in range(500):
        start = date(2015, 1, 1) + timedelta(days=rng.randrange(2000))
        flows = [(start + timedelta(days=30 * i), -rng.choice([1000, 2500, 5000])) for i in range(rng.randrange(1, 60))]
        growth = rng.uniform(0.3, 3.0)
        flows.append((flows[-1][0] + timedelta(days=rng.randrange(1, 900)), -sum(a for _, a in flows) * growth))
        r = xirr(flows)
        assert abs(xnpv(r, flows)) < 1e-4 * abs(flows[-1][1]), flows
        assert (r > 0) == (growth > 1)


def test_bad_inputs():
    with pytest.raises(ReturnsError, match="at least two"):
        xirr([(date(2020, 1, 1), -100)])
    with pytest.raises(ReturnsError, match="one investment"):
        xirr([(date(2020, 1, 1), 100), (date(2021, 1, 1), 100)])
    with pytest.raises(ReturnsError, match="same day"):
        xirr([(date(2020, 1, 1), -100), (date(2020, 1, 1), 110)])
    with pytest.raises(ReturnsError):
        xnpv(-1, EXAMPLE)


def test_cagr_and_absolute_return():
    assert cagr(100_000, 250_000, 7) == pytest.approx(2.5 ** (1 / 7) - 1)
    assert round(cagr(100_000, 250_000, 7), 6) == 0.139852
    assert cagr(100, 100, 3) == 0
    assert absolute_return(330_000, 375_786) == pytest.approx(0.13874, abs=1e-5)
    with pytest.raises(ReturnsError):
        cagr(0, 10, 1)
    with pytest.raises(ReturnsError):
        absolute_return(0, 10)
    # CAGR and XIRR agree for a single lump sum held a whole number of 365-day years.
    flows = [(date(2019, 1, 1), -100_000), (date(2019, 1, 1) + timedelta(days=365 * 5), 200_000)]
    assert xirr(flows) == pytest.approx(cagr(100_000, 200_000, 5), abs=1e-9)
    assert math.isclose(cagr(1, 2, 1), 1.0)
