import io
from datetime import date
from pathlib import Path

import pytest

from folio.cli import main
from folio.portfolio import PortfolioError, build, parse_date, read_navs, read_transactions
from folio.returns import xirr

EXAMPLES = Path(__file__).parent.parent / "examples"


def txns(text):
    return read_transactions(io.StringIO(text))


def test_report_numbers_add_up():
    t = txns("date,fund,amount,units\n"
             "2024-01-01,A,10000,100\n"
             "2024-07-01,A,10000,80\n"
             "2025-01-01,A,-5000,-30\n"
             "2024-03-01,B,20000,10\n")
    holdings, total = build(t, {"A": 150.0, "B": 2100.0}, date(2025, 6, 30))
    a = next(h for h in holdings if h.fund == "A")
    assert (a.invested, a.received, a.units, a.value) == (20_000, 5_000, 150, 22_500)
    assert a.gain == 7_500
    assert a.absolute == pytest.approx(0.375)
    expected = xirr([(date(2024, 1, 1), -10000), (date(2024, 7, 1), -10000), (date(2025, 1, 1), 5000), (date(2025, 6, 30), 22500)])
    assert a.xirr == pytest.approx(expected)
    assert total.invested == 40_000 and total.value == 22_500 + 21_000
    assert total.gain == pytest.approx(a.gain + 1_000)
    assert holdings[0].fund == "A"  # largest value first


def test_fully_redeemed_fund_still_has_a_return():
    t = txns("date,fund,amount,units\n2023-01-01,X,1000,10\n2024-01-01,X,-1100,-10\n")
    holdings, _ = build(t, {}, date(2025, 1, 1))  # no NAV needed: nothing left
    assert holdings[0].value == 0
    assert holdings[0].xirr == pytest.approx(0.10, abs=1e-9)


def test_bought_today_has_no_yearly_rate():
    t = txns("date,fund,amount,units\n2025-01-01,X,1000,10\n")
    holdings, total = build(t, {"X": 101}, date(2025, 1, 1))
    assert holdings[0].xirr is None
    assert holdings[0].gain == 10


def test_errors_are_clear():
    with pytest.raises(PortfolioError, match="missing column"):
        txns("date,fund,amount\n2024-01-01,A,100\n")
    with pytest.raises(PortfolioError, match="line 3: not a date"):
        txns("date,fund,amount,units\n2024-01-01,A,100,1\nyesterday,A,100,1\n")
    with pytest.raises(PortfolioError, match="line 2: not an amount"):
        txns("date,fund,amount,units\n2024-01-01,A,lots,1\n")
    with pytest.raises(PortfolioError, match="no transactions"):
        txns("date,fund,amount,units\n")
    t = txns("date,fund,amount,units\n2024-01-01,A,100,1\n")
    with pytest.raises(PortfolioError, match="no NAV given for: A"):
        build(t, {}, date(2025, 1, 1))
    with pytest.raises(PortfolioError, match="after the valuation date"):
        build(t, {"A": 1}, date(2023, 1, 1))
    t = txns("date,fund,amount,units\n2024-01-01,A,100,1\n2024-02-01,A,-300,-3\n")
    with pytest.raises(PortfolioError, match="more units sold"):
        build(t, {"A": 1}, date(2025, 1, 1))
    with pytest.raises(PortfolioError, match="fund and nav"):
        read_navs(io.StringIO("fund,nav\nA,abc\n"))


def test_dates_in_indian_formats():
    for text in ["2024-03-05", "05-03-2024", "05/03/2024", "05-Mar-2024", "05 Mar 2024"]:
        assert parse_date(text) == date(2024, 3, 5)


def test_cli_report_on_the_example(capsys):
    code = main(["report", str(EXAMPLES / "transactions.csv"), "--navs", str(EXAMPLES / "navs.csv"), "--as-of", "2025-12-20"])
    out = capsys.readouterr().out
    assert code == 0
    assert "Portfolio value on 20 Dec 2025" in out
    total = [line for line in out.splitlines() if line.startswith("Total")][0]
    assert "₹3,30,000" in total and "₹3,55,786" in total and "9.41%" in total


def test_cli_nav_override_and_errors(capsys, tmp_path):
    f = tmp_path / "t.csv"
    f.write_text("date,fund,amount,units\n2024-01-01,Gold ETF,10000,100\n")
    assert main(["report", str(f), "--nav", "Gold ETF=125", "--as-of", "2025-01-01"]) == 0
    assert "₹12,500" in capsys.readouterr().out
    assert main(["report", str(f), "--as-of", "2025-01-01"]) == 1
    assert "no NAV given" in capsys.readouterr().err
    assert main(["report", str(tmp_path / "missing.csv")]) == 1


def test_cli_xirr_cagr_sip_goal(capsys, tmp_path):
    flows = tmp_path / "flows.csv"
    flows.write_text("date,amount\n# a comment\n01-01-2008,-10000\n01-03-2008,2750\n30-10-2008,4250\n15-02-2009,3250\n01-04-2009,2750\n")
    assert main(["xirr", str(flows)]) == 0
    assert "XIRR: 37.34% a year over 5 cashflows" in capsys.readouterr().out
    assert main(["cagr", "1L", "2.5L", "7"]) == 0
    assert "13.99% a year" in capsys.readouterr().out
    assert main(["sip", "--monthly", "5000", "--years", "10", "--rate", "12%", "--inflation", "6"]) == 0
    out = capsys.readouterr().out
    assert "₹11,61,695" in out and "today's money" in out
    assert main(["goal", "--target", "1cr", "--years", "15", "--rate", "12"]) == 0
    assert "invest ₹19,819 a month" in capsys.readouterr().out
    with pytest.raises(SystemExit):
        main(["sip", "--monthly", "lots", "--years", "1", "--rate", "1"])
