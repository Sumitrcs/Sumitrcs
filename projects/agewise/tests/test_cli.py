import json
from pathlib import Path

import pytest

from agewise.cli import main

EX = Path(__file__).resolve().parent.parent / "examples"


def run(capsys, *args):
    code = main([str(a) for a in args])
    out = capsys.readouterr()
    return code, out.out, out.err


def test_ageing_report(capsys):
    code, out, _ = run(capsys, "ageing", EX / "sales.csv", "--parties", EX / "customers.csv", "--as-of", "2026-03-31", "--title", "Receivables")
    assert code == 0
    assert "Receivables as of 31-03-2026 (days past due date)" in out
    assert "Patel & Sons                 -  18,750.00          -          -  58,000.00          -    76,750.00" in out
    assert "Total              1,11,700.00  40,750.00  36,500.00  18,000.00  58,000.00  -5,200.00  2,59,750.00" in out
    assert "Overdue: 57.8% of the amount owed" in out
    assert "DSO: 72.2 days" in out
    assert "Oldest: Patel & Sons (119 days), Sharma Traders (86 days)" in out


def test_ageing_detail_and_json(capsys):
    code, out, _ = run(capsys, "ageing", EX / "sales.csv", "--parties", EX / "customers.csv", "--as-of", "2026-03-31", "--detail")
    assert "INV-101" in out and "86 days overdue" in out and "paid ahead" in out
    code, out, _ = run(capsys, "ageing", EX / "sales.csv", "--as-of", "2026-03-31", "--json", "--basis", "invoice", "--buckets", "45,90")
    data = json.loads(out)
    assert data["buckets"] == ["0-45", "46-90", "90+"]
    assert data["total"] == "259750.00"


def test_msme_report(capsys):
    code, out, _ = run(capsys, "msme", EX / "purchases.csv", "--parties", EX / "suppliers.csv", "--bank-rate", "5.75", "--as-of", "2026-05-15")
    assert code == 0
    assert "17.25%" in out
    assert "Laxmi Packaging  LP-201  04-02-2026    60,000.00  60,000.00          -    170.14   6 days late" in out
    assert "Laxmi Packaging LP-233: 45,000.00, 54 days late, interest so far 1,143.05" in out
    assert "Big Steel" not in out


def test_43bh_report(capsys):
    code, out, _ = run(capsys, "43bh", EX / "purchases.csv", "--parties", EX / "suppliers.csv", "--year-end", "2026-03-31", "--as-of", "2026-05-15")
    assert code == 0
    assert "Total                                2,03,000.00   1,58,000.00   45,000.00" in out
    code, out, err = run(capsys, "43bh", EX / "purchases.csv", "--parties", EX / "suppliers.csv", "--year-end", "2026-03-31", "--as-of", "2026-03-01")
    assert code == 2 and "--as-of must be on or after" in err


def test_errors(capsys, tmp_path):
    bad = tmp_path / "bad.csv"
    bad.write_text("date,party,type,amount\n2026-01-01,A,invoice,-5\n")
    code, _, err = run(capsys, "ageing", bad)
    assert code == 2 and "line 2: amounts must be positive" in err
    code, _, err = run(capsys, "ageing", tmp_path / "missing.csv")
    assert code == 2
    with pytest.raises(SystemExit):
        main(["msme", str(EX / "purchases.csv"), "--parties", str(EX / "suppliers.csv"), "--bank-rate", "abc"])
