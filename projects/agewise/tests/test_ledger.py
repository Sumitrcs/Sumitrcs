import io
from datetime import date
from decimal import Decimal as D

import pytest

from agewise.ledger import Entry, LedgerError, Party, allocate, parse_amount, parse_date, read_ledger, read_parties


def inv(d, party, ref, amount, due=None):
    return Entry(date.fromisoformat(d), party, "invoice", ref, D(amount), date.fromisoformat(due) if due else None)


def pay(d, party, ref, amount, against=""):
    return Entry(date.fromisoformat(d), party, "payment", ref, D(amount), against=against)


def test_parse_dates_and_amounts():
    for text in ["2026-03-31", "31-03-2026", "31/03/2026", "31.03.2026", "31-Mar-2026", "31 Mar 2026"]:
        assert parse_date(text) == date(2026, 3, 31)
    with pytest.raises(ValueError):
        parse_date("03/31/2026")
    assert parse_amount("1,25,000") == D("125000.00")
    assert parse_amount("₹ 999.999") == D("1000.00")
    assert parse_amount("Rs. 12.5") == D("12.50")
    for bad in ["", "abc", "0", "-5", "NaN", "Infinity"]:
        with pytest.raises(ValueError):
            parse_amount(bad)


def test_read_ledger_and_errors():
    text = "Date,Party,Type,Ref,Amount,Due_Date,Against\n2026-01-01,A,Bill,B1,\"1,000\",2026-01-31,\n\n2026-01-05,A,Receipt,R1,400,,B1\n"
    entries = read_ledger(io.StringIO(text))
    assert [e.kind for e in entries] == ["invoice", "payment"]
    assert entries[0].due == date(2026, 1, 31) and entries[1].against == "B1"
    with pytest.raises(LedgerError, match="needs columns amount"):
        read_ledger(io.StringIO("date,party,type\n"))
    with pytest.raises(LedgerError, match="line 3: unknown type 'refund'"):
        read_ledger(io.StringIO("date,party,type,amount\n2026-01-01,A,invoice,5\n2026-01-02,A,refund,5\n"))
    with pytest.raises(LedgerError, match="line 2: party is empty"):
        read_ledger(io.StringIO("date,party,type,amount\n2026-01-01,,invoice,5\n"))
    # A missing ref gets one that points back to the file.
    assert read_ledger(io.StringIO("date,party,type,amount\n2026-01-01,A,invoice,5\n"))[0].ref == "line 2"


def test_read_parties():
    parties = read_parties(io.StringIO("party,credit_days,msme\nA,30,Micro\nB,,no\nC,45,\n"))
    assert parties["A"] == Party("A", 30, "micro")
    assert parties["B"] == Party("B", None, "")
    with pytest.raises(LedgerError, match="msme must be"):
        read_parties(io.StringIO("party,credit_days,msme\nA,30,huge\n"))
    with pytest.raises(LedgerError, match="whole number"):
        read_parties(io.StringIO("party,credit_days\nA,thirty\n"))


def test_fifo_allocation_clears_oldest_first():
    books = allocate([inv("2026-01-01", "A", "I1", "100"), inv("2026-01-10", "A", "I2", "100"), pay("2026-01-20", "A", "P1", "150")], date(2026, 2, 1))
    i1, i2 = books["A"].invoices
    assert (i1.outstanding, i2.outstanding) == (D(0), D(50))
    assert i2.settlements == [(date(2026, 1, 20), D(50))]
    assert books["A"].outstanding == D(50)


def test_named_invoice_is_paid_first_then_fifo():
    books = allocate([inv("2026-01-01", "A", "I1", "100"), inv("2026-01-10", "A", "I2", "100"), pay("2026-01-20", "A", "P1", "150", against="I2")], date(2026, 2, 1))
    i1, i2 = books["A"].invoices
    assert (i1.outstanding, i2.outstanding) == (D(50), D(0))


def test_overpayment_becomes_an_advance_used_by_the_next_invoice():
    books = allocate([pay("2026-01-01", "A", "P", "300"), inv("2026-01-05", "A", "I1", "100"), inv("2026-01-09", "A", "I2", "500")], date(2026, 2, 1))
    i1, i2 = books["A"].invoices
    assert i1.outstanding == 0 and i2.outstanding == D(300)
    assert books["A"].advance == 0
    books = allocate([inv("2026-01-01", "A", "I1", "100"), pay("2026-01-02", "A", "P", "130")], date(2026, 2, 1))
    assert books["A"].advance == D(30) and books["A"].outstanding == D(-30)


def test_same_day_invoice_is_settled_by_same_day_payment_and_as_of_cuts_off():
    entries = [pay("2026-01-01", "A", "P", "100"), inv("2026-01-01", "A", "I", "100"), inv("2026-03-01", "A", "Late", "50")]
    books = allocate(entries, date(2026, 2, 1))
    assert books["A"].invoices[0].outstanding == 0 and books["A"].advance == 0
    assert len(books["A"].invoices) == 1, "entries after as_of are ignored"


def test_due_dates_come_from_the_file_or_the_party_terms():
    entries = [inv("2026-01-01", "A", "I1", "10", due="2026-01-05"), inv("2026-01-01", "A", "I2", "10"), inv("2026-01-01", "B", "I3", "10")]
    books = allocate(entries, date(2026, 2, 1), {"A": Party("A", 30)})
    assert books["A"].invoices[0].due == date(2026, 1, 5)
    assert books["A"].invoices[1].due == date(2026, 1, 31)
    assert books["B"].invoices[0].due is None


def test_payments_go_to_the_earliest_due_invoice():
    # I2 is newer but due sooner, so it is cleared first.
    entries = [inv("2026-01-01", "A", "I1", "100", due="2026-03-01"), inv("2026-01-05", "A", "I2", "100", due="2026-01-20"), pay("2026-01-25", "A", "P", "100")]
    i1, i2 = allocate(entries, date(2026, 2, 1))["A"].invoices
    assert i1.outstanding == D(100) and i2.outstanding == 0


def test_allocation_conserves_money():
    import random

    rng = random.Random(3)
    for _ in range(300):
        entries = []
        for n in range(rng.randint(1, 15)):
            d = date(2026, 1, 1 + rng.randint(0, 27)).isoformat()
            amt = str(rng.randint(1, 500))
            if rng.random() < 0.55:
                entries.append(inv(d, "P", f"I{n}", amt))
            else:
                entries.append(pay(d, "P", f"R{n}", amt, against=f"I{rng.randint(0, 15)}" if rng.random() < 0.3 else ""))
        book = allocate(entries, date(2026, 12, 31))["P"]
        billed = sum((e.amount for e in entries if e.kind == "invoice"), D(0))
        paid = sum((e.amount for e in entries if e.kind != "invoice"), D(0))
        assert book.outstanding == billed - paid
        assert book.advance >= 0
        for i in book.invoices:
            assert 0 <= i.outstanding <= i.amount
        # An advance only exists when nothing is left open.
        assert book.advance == 0 or all(i.outstanding == 0 for i in book.invoices)


def test_payment_naming_a_bill_from_the_same_day_finds_it():
    entries = [inv("2026-01-01", "A", "I1", "100"), pay("2026-01-05", "A", "P", "100", against="I2"), inv("2026-01-05", "A", "I2", "100")]
    i1, i2 = allocate(entries, date(2026, 2, 1))["A"].invoices
    assert i1.outstanding == D(100) and i2.outstanding == 0
