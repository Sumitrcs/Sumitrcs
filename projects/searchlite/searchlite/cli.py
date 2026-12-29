"""Command-line interface: searchlite index | search | stats | stem."""

import argparse
import json
import sys
from pathlib import Path

from .analyzer import analyze, tokenize
from .index import Index
from .porter import stem
from .search import search, snippet

EXTENSIONS = {".txt", ".md", ".rst"}


def _title(text: str, fallback: str) -> str:
    for line in text.splitlines():
        line = line.strip().lstrip("#").strip()
        if line:
            return line[:80]
    return fallback


def cmd_index(args) -> int:
    index = Index()
    for root in map(Path, args.paths):
        files = [root] if root.is_file() else sorted(p for p in root.rglob("*") if p.suffix in EXTENSIONS)
        base = root.parent if root.is_file() else root
        for path in files:
            text = path.read_text(encoding="utf-8", errors="replace")
            index.add(path.relative_to(base).as_posix(), text, _title(text, path.name))
    index.save(args.output)
    print(f"indexed {len(index)} documents, {len(index.postings)} terms -> {args.output}")
    return 0


def cmd_search(args) -> int:
    index = Index.load(args.index)
    hits = search(index, args.query, limit=args.limit)
    if args.json:
        out = [{"id": h.doc_id, "title": h.title, "score": round(h.score, 4)} for h in hits]
        print(json.dumps(out, indent=2, ensure_ascii=False))
        return 0 if hits else 1
    if not hits:
        print("no matches", file=sys.stderr)
        return 1
    bold = sys.stdout.isatty() and not args.plain
    mark = ("\033[1;33m", "\033[0m") if bold else ("[", "]")
    for rank, h in enumerate(hits, 1):
        print(f"{rank}. {h.title}  ({h.doc_id}, score {h.score:.3f})")
        print(f"   {snippet(index, h, args.query, mark=mark)}")
        if args.explain:
            for label, tf, score in h.explain:
                print(f"     {label:<20} tf={tf:<3} bm25={score:.3f}")
    return 0


def cmd_stats(args) -> int:
    index = Index.load(args.index)
    print(f"documents   {len(index)}")
    print(f"terms       {len(index.postings)}")
    print(f"avg length  {index.avg_length:.1f} terms")
    common = sorted(index.postings, key=lambda t: (-index.doc_freq(t), t))[: args.top]
    print(f"most common terms (documents containing them):")
    for term in common:
        print(f"  {term:<16} {index.doc_freq(term)}")
    return 0


def cmd_stem(args) -> int:
    text = " ".join(args.words)
    terms = dict((pos, term) for term, pos in analyze(text))
    for tok in tokenize(text):
        result = terms.get(tok.position, "(stopword, not indexed)")
        print(f"{tok.text:<18} -> {result}")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="searchlite", description="A small full-text search engine.")
    sub = parser.add_subparsers(dest="command", required=True)

    p = sub.add_parser("index", help="index .txt/.md/.rst files")
    p.add_argument("paths", nargs="+")
    p.add_argument("-o", "--output", default="searchlite.json")
    p.set_defaults(func=cmd_index)

    p = sub.add_parser("search", help="search an index")
    p.add_argument("index")
    p.add_argument("query")
    p.add_argument("-n", "--limit", type=int, default=10)
    p.add_argument("--explain", action="store_true", help="show each term's BM25 score")
    p.add_argument("--json", action="store_true")
    p.add_argument("--plain", action="store_true", help="mark matches with [ ] even on a terminal")
    p.set_defaults(func=cmd_search)

    p = sub.add_parser("stats", help="summarise an index")
    p.add_argument("index")
    p.add_argument("--top", type=int, default=10)
    p.set_defaults(func=cmd_stats)

    p = sub.add_parser("stem", help="show how words are turned into terms")
    p.add_argument("words", nargs="+")
    p.set_defaults(func=cmd_stem)

    args = parser.parse_args(argv)
    try:
        return args.func(args)
    except (OSError, ValueError) as e:
        print(f"searchlite: {e}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
