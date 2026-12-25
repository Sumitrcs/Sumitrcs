from datetime import date
from decimal import Decimal as D

import pytest

from agewise.ageing import age, bucket_for, bucket_labels, dso
from agewise.ledger import Entry, Party, allocate
from agewise.msme import add_months, delays, late_interest, section_43bh, statutory_due
from agewise.report import inr, table


def inv(d, party, ref, amount, due=None):
    return Entry(date.fromisoformat(d), party, "invoice", ref, D(amount), date.fromisoformat(due) if due else None)


def pay(d, party, ref, amount, against=""):
    return Entry(date.fromisoformat(d), party, "payment", ref, D(amount), against=against)


def test_bucket_edges():
    assert bucket_labels() == ["Not due", "1-30", "31-60", "61-90", "90+"]
    assert bucket_labels((15, 45), "invoice") == ["0-15", "16-45", "45+"]
    expected = {-5: 0, 0: 0, 1: 1, 30: 1, 31: 2, 60: 2, 61: 3, 90: 3, 91: 4, 1000: 4}
    for days, b in expected.items():
        assert bucket_for(days) == b, days
    assert [bucket_for(d, basis="invoice") for d in (-3, 0, 30, 31, 90, 91)] == [0, 0, 0, 1, 2, 3]


def test_ageing_by_due_date_and_by_invoice_date():
    entries = [
        inv("2026-01-01", "A", "I1", "100", due="2026-01-31"),  # 59 days overdue on 31 March
        inv("2026-03-20", "A", "I2", "40", due="2026-04-19"),  # not due
        inv("2025-11-01", "B", "I3", "70"),  # no terms: due on the day, 150 days
        pay("2026-02-01", "C", "P", "25"),  # an advance and nothing else
    ]
    books = allocate(entries, date(2026, 3, 31))
    a = age(books, date(2026, 3, 31))
    rows = {r.party: r for r in a.rows}
    assert rows["A"].buckets == [D(40), 0, D(100), 0, 0]
    assert rows["A"].oldest_days == 59
    assert rows["B"].buckets[4] == D(70) and rows["B"].oldest_days == 150
    assert rows["C"].advance == D(25) and rows["C"].total == D(-25)
    assert a.totals == [D(40), 0, D(100), 0, D(70)]
    assert a.total == D(185)
    assert a.overdue_share() == D(170) / D(210)
    b = age(books, date(2026, 3, 31), basis="invoice")
    assert {r.party: r.buckets for r in b.rows}["A"] == [D(40), 0, D(100), 0]
    with pytest.raises(ValueError):
        age(books, date(2026, 3, 31), limits=(60, 30))
    with pytest.raises(ValueError):
        age(books, date(2026, 3, 31), basis="weekly")


def test_fully_paid_parties_disappear():
    books = allocate([inv("2026-01-01", "A", "I", "10"), pay("2026-01-02", "A", "P", "10")], date(2026, 3, 31))
    assert age(books, date(2026, 3, 31)).rows == []


def test_dso():
    entries = [inv("2026-01-15", "A", "I1", "900"), inv("2025-10-01", "A", "Old", "500"), pay("2026-02-01", "A", "P", "800")]
    books = allocate(entries, date(2026, 3, 31))
    # Owed 600; sales in the 90 days to 31 March: 900. 600/900 × 90 = 60.
    assert dso(entries, books, date(2026, 3, 31)) == D("60.0")
    assert dso([], {}, date(2026, 3, 31)) is None


def test_statutory_due_dates():
    d = date(2026, 3, 1)
    assert statutory_due(d, 30) == date(2026, 3, 31)
    assert statutory_due(d, 90) == date(2026, 4, 15), "agreed terms are capped at 45 days"
    assert statutory_due(d, None) == date(2026, 3, 16), "no written agreement: 15 days"
    assert statutory_due(d, 0) == d


def test_add_months_clamps_to_month_end():
    assert add_months(date(2026, 1, 31), 1) == date(2026, 2, 28)
    assert add_months(date(2028, 1, 31), 1) == date(2028, 2, 29)
    assert add_months(date(2026, 11, 15), 3) == date(2027, 2, 15)
    assert add_months(date(2026, 5, 31), 0) == date(2026, 5, 31)


def test_late_interest():
    rate = D("18")  # 3 × a 6% bank rate
    due = date(2026, 1, 10)
    assert late_interest(D(100000), due, due, rate) == 0
    # 10 days: simple interest, 100000 × 18% × 10/365.
    assert late_interest(D(100000), due, date(2026, 1, 20), rate) == D("493.15")
    # Exactly 3 months: compounded monthly, 100000 × (1.015³ − 1).
    assert late_interest(D(100000), due, date(2026, 4, 10), rate) == D("4567.84")
    # 1 month and 15 days: 101500 × (1 + 0.18 × 15/365) − 100000.
    assert late_interest(D(100000), due, date(2026, 2, 25), rate) == D("2250.82")
    # Interest grows faster than simple interest over a year (19.56% vs 18%).
    assert late_interest(D(100), due, date(2027, 1, 10), rate) == D("19.56")


def purchases():
    entries = [
        inv("2026-01-05", "Micro A", "A1", "60000"),
        pay("2026-02-10", "Micro A", "PA", "60000"),  # due 4 Feb: 6 days late
        inv("2026-03-01", "Small B", "B1", "240000"),
        pay("2026-03-15", "Small B", "PB1", "100000"),
        pay("2026-04-10", "Small B", "PB2", "140000"),  # due 15 April (60 days capped to 45): on time
        inv("2026-03-20", "Micro C", "C1", "18000"),  # no agreement: due 4 April, unpaid
        inv("2026-03-25", "Big D", "D1", "500000"),  # not an MSME
        inv("2026-03-30", "Medium E", "E1", "10000"),  # medium: not covered
    ]
    parties = {
        "Micro A": Party("Micro A", 30, "micro"), "Small B": Party("Small B", 60, "small"), "Micro C": Party("Micro C", None, "micro"),
        "Big D": Party("Big D", 60, ""), "Medium E": Party("Medium E", 30, "medium"),
    }
    return entries, parties


def test_delays_and_interest():
    entries, parties = purchases()
    books = allocate(entries, date(2026, 4, 30), parties)
    items = {d.ref: d for d in delays(books, parties, date(2026, 4, 30), D("6"))}
    assert set(items) == {"A1", "B1", "C1"}
    a = items["A1"]
    assert a.due == date(2026, 2, 4) and a.on_time == 0
    assert a.late == [(date(2026, 2, 10), D(60000), 6, D("177.53"))]
    b = items["B1"]
    assert b.due == date(2026, 4, 15) and b.on_time == D(240000) and b.interest == 0
    c = items["C1"]
    assert c.due == date(2026, 4, 4) and c.unpaid == D(18000) and c.unpaid_days_late == 26
    assert c.unpaid_interest == late_interest(D(18000), date(2026, 4, 4), date(2026, 4, 30), D(18))
    # Before the due date nothing is late.
    early = {d.ref: d for d in delays(allocate(entries, date(2026, 4, 1), parties), parties, date(2026, 4, 1), D("6"))}
    assert early["C1"].unpaid_days_late == 0 and early["C1"].interest == 0


def test_section_43bh():
    entries, parties = purchases()
    year_end = date(2026, 3, 31)
    items = {i.ref: i for i in section_43bh(allocate(entries, date(2026, 5, 15), parties), parties, year_end, date(2026, 5, 15))}
    assert set(items) == {"B1", "C1"}, "A1 was paid before the year end; D1 and E1 aren't covered"
    assert (items["B1"].owed_at_year_end, items["B1"].allowed, items["B1"].disallowed) == (D(140000), D(140000), 0)
    assert (items["C1"].owed_at_year_end, items["C1"].disallowed, items["C1"].pending) == (D(18000), D(18000), 0)
    # Checked on 1 April, C1 isn't due yet: pending, still savable.
    early = {i.ref: i for i in section_43bh(allocate(entries, date(2026, 4, 1), parties), parties, year_end, date(2026, 4, 1))}
    assert early["C1"].pending == D(18000) and early["C1"].disallowed == 0
    assert early["B1"].pending == D(140000)


def test_43bh_late_payment_after_year_end_is_disallowed():
    parties = {"M": Party("M", 30, "micro")}
    entries = [inv("2026-03-10", "M", "X", "1000"), pay("2026-04-05", "M", "P1", "400"), pay("2026-05-01", "M", "P2", "600")]
    (item,) = section_43bh(allocate(entries, date(2026, 6, 1), parties), parties, date(2026, 3, 31), date(2026, 6, 1))
    assert item.due == date(2026, 4, 9)
    assert (item.allowed, item.disallowed, item.pending) == (D(400), D(600), 0)


def test_inr_formatting_and_table():
    assert inr(D("0")) == "0.00"
    assert inr(D("999")) == "999.00"
    assert inr(D("1000")) == "1,000.00"
    assert inr(D("100000")) == "1,00,000.00"
    assert inr(D("12345678.5")) == "1,23,45,678.50"
    assert inr(D("-5200")) == "-5,200.00"
    text = table(["Name", "Amt"], [["a", "1"], ["Total", "1"]])
    assert text.splitlines()[-2].startswith("-----")


def test_paying_on_the_due_date_is_on_time():
    parties = {"M": Party("M", 30, "micro")}
    entries = [inv("2026-03-01", "M", "X", "1000"), pay("2026-03-31", "M", "P", "1000")]
    (d,) = delays(allocate(entries, date(2026, 5, 1), parties), parties, date(2026, 5, 1), D("6"))
    assert d.due == date(2026, 3, 31) and d.on_time == D(1000) and d.late == [] and d.interest == 0
    entries = [inv("2026-03-01", "M", "Y", "1000"), pay("2026-04-30", "M", "P", "1000")]
    (item,) = section_43bh(allocate(entries, date(2026, 5, 1), parties), parties, date(2026, 3, 31), date(2026, 5, 1))
    assert item.allowed == 0 and item.disallowed == D(1000)
    entries = [inv("2026-03-10", "M", "Z", "1000"), pay("2026-04-09", "M", "P", "1000")]
    (item,) = section_43bh(allocate(entries, date(2026, 5, 1), parties), parties, date(2026, 3, 31), date(2026, 5, 1))
    assert item.allowed == D(1000), "paid exactly on the due date after the year end"
