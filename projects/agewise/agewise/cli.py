"""agewise: who owes you, who you owe, and how late.

  agewise ageing  sales.csv     --as-of 2026-03-31 [--parties parties.csv] [--detail]
  agewise msme    purchases.csv --parties parties.csv --bank-rate 5.75 [--as-of DATE]
  agewise 43bh    purchases.csv --parties parties.csv --year-end 2026-03-31 [--as-of DATE]
"""

from __future__ import annotations

import argparse
import json
import sys
from datetime import date
from decimal import Decimal, InvalidOperation

from .ageing import age, dso
from .ledger import LedgerError, allocate, parse_date, read_ledger, read_parties
from .msme import delays, section_43bh
from .report import ageing_report, msme_report, section_43bh_report


def _date(text: str) -> date:
    try:
        return parse_date(text)
    except ValueError as e:
        raise argparse.ArgumentTypeError(str(e)) from None


def _limits(text: str) -> tuple[int, ...]:
    try:
        return tuple(int(x) for x in text.split(","))
    except ValueError:
        raise argparse.ArgumentTypeError("buckets look like 30,60,90") from None


def _rate(text: str) -> Decimal:
    try:
        value = Decimal(text.rstrip("%"))
    except InvalidOperation:
        raise argparse.ArgumentTypeError(f"not a rate: {text!r}") from None
    if not value.is_finite() or value <= 0 or value > 50:
        raise argparse.ArgumentTypeError("the bank rate is a yearly percentage, e.g. 5.75")
    return value


def _default(o: object) -> object:
    if isinstance(o, Decimal):
        return str(o)
    if isinstance(o, date):
        return o.isoformat()
    raise TypeError(type(o))


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="agewise", description="Receivables and payables ageing, and the MSME 45-day rule.")
    sub = p.add_subparsers(dest="command", required=True)

    a = sub.add_parser("ageing", help="ageing report: what is owed, by how overdue")
    a.add_argument("ledger")
    a.add_argument("--as-of", type=_date, default=date.today(), help="report date (default: today)")
    a.add_argument("--parties", help="CSV of party, credit_days, msme: credit days set due dates")
    a.add_argument("--basis", choices=["due", "invoice"], default="due", help="age from the due date (default) or the invoice date")
    a.add_argument("--buckets", type=_limits, default=(30, 60, 90), help="bucket limits in days (default 30,60,90)")
    a.add_argument("--title", default="Ageing")
    a.add_argument("--detail", action="store_true", help="list every open invoice")
    a.add_argument("--json", action="store_true")

    m = sub.add_parser("msme", help="late payments to micro and small suppliers, with Section 16 interest")
    m.add_argument("ledger")
    m.add_argument("--parties", required=True)
    m.add_argument("--bank-rate", type=_rate, required=True, help="RBI bank rate in percent, e.g. 5.75 (interest is 3 times this)")
    m.add_argument("--as-of", type=_date, default=date.today())
    m.add_argument("--json", action="store_true")

    t = sub.add_parser("43bh", help="year-end check of MSME dues for Section 43B(h)")
    t.add_argument("ledger")
    t.add_argument("--parties", required=True)
    t.add_argument("--year-end", type=_date, required=True, help="last day of the financial year, e.g. 2026-03-31")
    t.add_argument("--as-of", type=_date, default=date.today(), help="how far to look at later payments (default: today)")
    t.add_argument("--json", action="store_true")
    return p


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        with open(args.ledger, newline="", encoding="utf-8-sig") as f:
            entries = read_ledger(f)
        parties = {}
        if args.parties:
            with open(args.parties, newline="", encoding="utf-8-sig") as f:
                parties = read_parties(f)
    except (OSError, LedgerError) as e:
        print(f"agewise: {e}", file=sys.stderr)
        return 2

    books = allocate(entries, args.as_of, parties)
    if args.command == "ageing":
        try:
            result = age(books, args.as_of, args.buckets, args.basis)
        except ValueError as e:
            print(f"agewise: {e}", file=sys.stderr)
            return 2
        days = dso(entries, books, args.as_of)
        if args.json:
            data = {
                "as_of": result.as_of, "basis": result.basis, "buckets": result.labels, "dso": days,
                "parties": [{"party": r.party, "buckets": dict(zip(result.labels, r.buckets)), "advance": r.advance,
                             "total": r.total, "oldest_days": r.oldest_days} for r in result.rows],
                "totals": dict(zip(result.labels, result.totals)), "total": result.total,
            }
            print(json.dumps(data, default=_default, indent=2))
        else:
            print(ageing_report(result, args.title, days, args.detail))
    elif args.command == "msme":
        items = delays(books, parties, args.as_of, args.bank_rate)
        if args.json:
            print(json.dumps([{**vars(d), "interest": d.interest} for d in items], default=_default, indent=2))
        else:
            print(msme_report(items, args.as_of, args.bank_rate))
    else:
        if args.as_of < args.year_end:
            print("agewise: --as-of must be on or after --year-end", file=sys.stderr)
            return 2
        books = allocate(entries, args.as_of, parties)
        items = section_43bh(books, parties, args.year_end, args.as_of)
        if args.json:
            print(json.dumps([vars(i) for i in items], default=_default, indent=2))
        else:
            print(section_43bh_report(items, args.year_end, args.as_of))
    return 0


if __name__ == "__main__":
    sys.exit(main())
