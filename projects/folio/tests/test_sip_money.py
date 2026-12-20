import pytest

from folio.money import AmountError, group_indian, inr, parse_amount, pct, short_inr
from folio.sip import PlanError, inflate, lumpsum, monthly_for_goal, sip, sip_closed_form


def test_sip_matches_the_textbook_formula_and_common_calculators():
    res = sip(5000, 10, 0.12)
    assert res.invested == 600_000
    assert res.value == pytest.approx(sip_closed_form(5000, 10, 0.12))
    assert round(res.value) == 1_161_695  # what mutual fund website calculators show
    assert round(sip(10_000, 20, 0.12).value) == 9_991_479
    assert sip_closed_form(1000, 2, 0) == 24_000
    assert sip(1000, 2, 0).value == pytest.approx(24_000)


def test_yearly_table():
    res = sip(5000, 3, 0.12)
    assert [y for y, _, _ in res.yearly] == [1, 2, 3]
    assert res.yearly[0][1] == 60_000
    assert round(res.yearly[0][2]) == 64_047
    assert res.yearly[-1][2] == res.value


def test_step_up():
    flat = sip(5000, 10, 0.12)
    stepped = sip(5000, 10, 0.12, step_up=0.10)
    # Invested: 60,000 × (1 + 1.1 + 1.21 + ...) for 10 years.
    assert stepped.invested == pytest.approx(60_000 * (1.1**10 - 1) / 0.1)
    # Same result computed another way: each year's 12 instalments are a
    # one-year SIP, which then keeps growing until the end.
    i = 0.12 / 12
    expected = sum(sip_closed_form(5000 * 1.1**k, 1, 0.12) * (1 + i) ** (12 * (9 - k)) for k in range(10))
    assert stepped.value == pytest.approx(expected)
    assert stepped.value > flat.value


def test_goal_planning_round_trips():
    for step in (0.0, 0.10):
        monthly = monthly_for_goal(10_000_000, 15, 0.12, step)
        assert sip(monthly, 15, 0.12, step).value == pytest.approx(10_000_000)
    assert round(monthly_for_goal(10_000_000, 15, 0.12)) == 19_819
    with pytest.raises(PlanError):
        monthly_for_goal(0, 10, 0.1)


def test_lumpsum_and_inflation():
    assert lumpsum(100_000, 10, 0.12) == pytest.approx(310_584.82, abs=0.01)
    assert inflate(10_000_000, 15, 0.06) == pytest.approx(23_965_581.9, abs=0.1)


def test_plan_errors():
    for args in [(0, 10, 0.1), (100, 0, 0.1), (100, 10, -1)]:
        with pytest.raises(PlanError):
            sip(*args)
    with pytest.raises(PlanError):
        sip(100, 10, 0.1, step_up=-0.1)


@pytest.mark.parametrize("text, value", [
    ("5000", 5000), ("25,000", 25_000), ("₹1,50,000", 150_000), ("1.5L", 150_000), ("2 lakh", 200_000),
    ("1cr", 10_000_000), ("2.5 Cr", 25_000_000), ("10k", 10_000), ("-8000", -8000), ("Rs. 500", 500),
])
def test_parse_amount(text, value):
    assert parse_amount(text) == value


@pytest.mark.parametrize("bad", ["", "abc", "5 bucks", "1.2.3", "L"])
def test_parse_amount_rejects(bad):
    with pytest.raises(AmountError):
        parse_amount(bad)


def test_indian_formatting():
    assert group_indian(0) == "0"
    assert group_indian(999) == "999"
    assert group_indian(1000) == "1,000"
    assert group_indian(1234567) == "12,34,567"
    assert group_indian(123456789) == "12,34,56,789"
    assert inr(1161695.4) == "₹11,61,695"
    assert inr(-5822.5, paise=True) == "-₹5,822.50"
    assert short_inr(23965582) == "₹2.40 Cr"
    assert short_inr(1161695) == "₹11.62 L"
    assert short_inr(5000) == "₹5,000"
    assert pct(0.0941) == "9.41%"
