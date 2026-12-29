import json
from pathlib import Path

import pytest

from searchlite.cli import main

DOCS = Path(__file__).parent.parent / "examples" / "docs"


@pytest.fixture
def idx(tmp_path, capsys):
    path = tmp_path / "idx.json"
    assert main(["index", str(DOCS), "-o", str(path)]) == 0
    assert "indexed 10 documents" in capsys.readouterr().out
    return str(path)


def test_search_prints_ranked_hits_with_snippets(idx, capsys):
    assert main(["search", idx, "sorted search", "-n", "2"]) == 0
    out = capsys.readouterr().out.splitlines()
    assert out[0].startswith("1. Binary search  (binary-search.md, score ")
    assert "[sorted]" in out[1] and "[search]" in out[1]
    assert out[2].startswith("2. Sorting algorithms")
    assert len(out) == 4


def test_explain_and_json(idx, capsys):
    main(["search", idx, "stemming connections", "-n", "1", "--explain"])
    out = capsys.readouterr().out
    assert "stemming" in out and "tf=5" in out and "bm25=" in out
    main(["search", idx, '"hash table"', "--json"])
    data = json.loads(capsys.readouterr().out)
    assert [d["id"] for d in data] == ["hash-tables.md", "caching.md"]  # the title says "tables", stemmed alike


def test_no_matches_and_errors(idx, tmp_path, capsys):
    assert main(["search", idx, "zebra"]) == 1
    assert main(["search", str(tmp_path / "missing.json"), "x"]) == 2
    assert "searchlite:" in capsys.readouterr().err


def test_stats_and_stem(idx, capsys):
    main(["stats", idx, "--top", "3"])
    out = capsys.readouterr().out
    assert "documents   10" in out and "search           7" in out
    main(["stem", "The", "connections", "ran"])
    assert capsys.readouterr().out.splitlines() == [
        "the                -> (stopword, not indexed)",
        "connections        -> connect",
        "ran                -> ran",
    ]


def test_index_a_single_file(tmp_path, capsys):
    f = tmp_path / "note.txt"
    f.write_text("\n\n# My note\nbody text")
    main(["index", str(f), "-o", str(tmp_path / "i.json")])
    main(["search", str(tmp_path / "i.json"), "body", "--json"])
    assert json.loads(capsys.readouterr().out.split("\n", 1)[1])[0] == {"id": "note.txt", "title": "My note", "score": pytest.approx(0.2877, abs=1e-3)}
