"""Command line: folio report | xirr | cagr | sip | goal."""

from __future__ import annotations

import argparse
import sys
from datetime import date

from .money import AmountError, inr, parse_amount, pct, short_inr
from .portfolio import PortfolioError, build, parse_date, read_navs, read_transactions
from .returns import ReturnsError, cagr, xirr
from .sip import PlanError, inflate, lumpsum, monthly_for_goal, sip


def rate(text: str) -> float:
    """"12" or "12%" → 0.12."""
    try:
        return float(text.strip().rstrip("%")) / 100
    except ValueError:
        raise argparse.ArgumentTypeError(f"not a percentage: {text!r} (e.g. 12 or 12%)") from None


def amount(text: str) -> float:
    try:
        return parse_amount(text)
    except AmountError as e:
        raise argparse.ArgumentTypeError(str(e)) from None


def cmd_report(args) -> int:
    with open(args.transactions, newline="", encoding="utf-8-sig") as f:
        txns = read_transactions(f)
    navs = {}
    if args.navs:
        with open(args.navs, newline="", encoding="utf-8-sig") as f:
            navs.update(read_navs(f))
    for item in args.nav:
        fund, _, value = item.rpartition("=")
        if not fund:
            raise PortfolioError(f"--nav needs FUND=NAV, got {item!r}")
        navs[fund.strip()] = float(value)
    as_of = parse_date(args.as_of) if args.as_of else date.today()
    holdings, total = build(txns, navs, as_of)

    print(f"Portfolio value on {as_of:%d %b %Y}\n")
    name_w = max(len(h.fund) for h in holdings + [total])
    header = f"{'Fund':<{name_w}}  {'Invested':>12}  {'Redeemed':>11}  {'Value':>12}  {'Gain':>11}  {'Abs.':>8}  {'XIRR':>8}"
    print(header)
    print("-" * len(header))
    for h in holdings + [total]:
        if h is total:
            print("-" * len(header))
        absolute = pct(h.absolute) if h.absolute is not None else "—"
        yearly = pct(h.xirr) if h.xirr is not None else "—"
        print(f"{h.fund:<{name_w}}  {inr(h.invested):>12}  {inr(h.received):>11}  {inr(h.value):>12}  "
              f"{inr(h.gain):>11}  {absolute:>8}  {yearly:>8}")
    print("\nAbs. = total gain ÷ amount invested.  XIRR = the yearly return, taking into account when each rupee went in.")
    return 0


def cmd_xirr(args) -> int:
    flows = []
    with open(args.cashflows, encoding="utf-8-sig") as f:
        for line, text in enumerate(f, start=1):
            text = text.strip()
            if not text or text.startswith("#") or text.lower().startswith("date"):
                continue
            d, _, a = text.partition(",")
            try:
                flows.append((parse_date(d), parse_amount(a)))
            except (PortfolioError, AmountError) as e:
                raise PortfolioError(f"line {line}: {e}") from None
    r = xirr(flows)
    print(f"XIRR: {pct(r)} a year over {len(flows)} cashflows")
    return 0


def cmd_cagr(args) -> int:
    r = cagr(args.start, args.end, args.years)
    print(f"{inr(args.start)} → {inr(args.end)} in {args.years:g} years = {pct(r)} a year (CAGR)")
    return 0


def cmd_sip(args) -> int:
    res = sip(args.monthly, args.years, args.rate, args.step_up)
    step = f", stepped up {pct(args.step_up)} every year" if args.step_up else ""
    print(f"SIP of {inr(args.monthly)} a month for {args.years} years at {pct(args.rate)}{step}\n")
    print(f"{'Year':>4}  {'Invested':>14}  {'Value':>14}")
    for year, invested, value in res.yearly:
        if year <= 3 or year == args.years or year % 5 == 0:
            print(f"{year:>4}  {inr(invested):>14}  {inr(value):>14}")
    print(f"\nYou invest {inr(res.invested)} ({short_inr(res.invested)}); it grows to {inr(res.value)} ({short_inr(res.value)}).")
    print(f"Gain: {inr(res.gain)}, {res.value / res.invested:.2f}× your money.")
    if args.inflation:
        real = res.value / inflate(1, args.years, args.inflation)
        print(f"In today's money, at {pct(args.inflation)} inflation, that is worth about {inr(real)} ({short_inr(real)}).")
    lump = lumpsum(res.invested, args.years, args.rate)
    print(f"(The same total invested as a lump sum on day one would grow to {short_inr(lump)}.)")
    return 0


def cmd_goal(args) -> int:
    target = args.target
    if args.inflation:
        target = inflate(args.target, args.years, args.inflation)
        print(f"{short_inr(args.target)} in today's money is {short_inr(target)} after {args.years} years at {pct(args.inflation)} inflation.")
    monthly = monthly_for_goal(target, args.years, args.rate, args.step_up)
    step = f", increased by {pct(args.step_up)} every year" if args.step_up else ""
    print(f"To reach {inr(target)} ({short_inr(target)}) in {args.years} years at {pct(args.rate)} a year,")
    print(f"invest {inr(monthly)} a month{step}.")
    if not args.step_up:
        stepped = monthly_for_goal(target, args.years, args.rate, 0.10)
        print(f"With a 10% yearly step-up you could start at {inr(stepped)} a month instead.")
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="folio", description="Mutual fund and SIP returns: XIRR, CAGR and goal planning.")
    sub = p.add_subparsers(dest="command", required=True, metavar="command")

    c = sub.add_parser("report", help="value and XIRR of a portfolio from its transactions")
    c.add_argument("transactions", help="CSV with date,fund,amount,units")
    c.add_argument("--navs", help="CSV with fund,nav: today's NAV of each fund")
    c.add_argument("--nav", action="append", default=[], metavar="FUND=NAV", help="a NAV on the command line (repeatable)")
    c.add_argument("--as-of", help="valuation date (default today)")
    c.set_defaults(func=cmd_report)

    c = sub.add_parser("xirr", help="XIRR of dated cashflows (date,amount per line; money in is negative)")
    c.add_argument("cashflows")
    c.set_defaults(func=cmd_xirr)

    c = sub.add_parser("cagr", help="yearly growth rate of a lump sum")
    c.add_argument("start", type=amount)
    c.add_argument("end", type=amount)
    c.add_argument("years", type=float)
    c.set_defaults(func=cmd_cagr)

    c = sub.add_parser("sip", help="what a monthly SIP grows to")
    c.add_argument("--monthly", type=amount, required=True)
    c.add_argument("--years", type=int, required=True)
    c.add_argument("--rate", type=rate, required=True, help="expected yearly return, e.g. 12")
    c.add_argument("--step-up", type=rate, default=0.0, help="yearly increase in the SIP, e.g. 10")
    c.add_argument("--inflation", type=rate, default=0.0, help="also show the value in today's money")
    c.set_defaults(func=cmd_sip)

    c = sub.add_parser("goal", help="monthly SIP needed to reach a target")
    c.add_argument("--target", type=amount, required=True, help="e.g. 1cr or 50L")
    c.add_argument("--years", type=int, required=True)
    c.add_argument("--rate", type=rate, required=True)
    c.add_argument("--step-up", type=rate, default=0.0)
    c.add_argument("--inflation", type=rate, default=0.0, help="treat the target as today's money")
    c.set_defaults(func=cmd_goal)
    return p


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        return args.func(args)
    except (PortfolioError, ReturnsError, PlanError, AmountError, OSError) as e:
        print(f"folio: {e}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
