import math
import random

import pytest

from searchlite import Index, parse_query, search, snippet
from searchlite.search import B, K1, bm25, idf


@pytest.fixture
def index():
    ix = Index()
    ix.add("a", "the quick brown fox jumps over the lazy dog")
    ix.add("b", "a quick brown dog")
    ix.add("c", "foxes are quick; a fox is quicker than a dog. fox fox fox")
    ix.add("d", "nothing relevant here at all")
    return ix


def test_postings_have_positions(index):
    # c: foxes(0) are(1) quick(2) a(3) fox(4) is(5) quicker(6) than(7) a(8) dog(9) fox(10) fox(11) fox(12)
    assert index.postings["fox"] == {"a": [3], "c": [0, 4, 10, 11, 12]}  # foxes -> fox too
    assert index.postings["quick"]["a"] == [1]
    assert "the" not in index.postings


def test_bm25_matches_a_hand_calculation(index):
    # "brown" is in two of the four documents. Work its score in b out by hand:
    n, df = 4, 2
    expected_idf = math.log(1 + (n - df + 0.5) / (df + 0.5))
    assert idf(n, df) == pytest.approx(expected_idf)
    doc_len = index.docs["b"].length  # quick brown dog -> 3 terms
    assert doc_len == 3
    avg = index.avg_length
    assert avg == (7 + 3 + 8 + 4) / 4
    tf = 1
    want = expected_idf * tf * (K1 + 1) / (tf + K1 * (1 - B + B * doc_len / avg))
    hit = next(h for h in search(index, "brown") if h.doc_id == "b")
    assert hit.score == pytest.approx(want)


def test_document_lengths_skip_stopwords(index):
    assert index.docs["a"].length == 7  # both "the"s dropped
    assert index.docs["c"].length == 8  # are, a, is, than, a dropped
    assert index.docs["d"].length == 4  # "at" dropped


def test_ranking_prefers_frequent_and_short(index):
    hits = search(index, "fox")
    assert [h.doc_id for h in hits] == ["c", "a"]  # five mentions beats one
    hits = search(index, "dog")
    assert hits[0].doc_id == "b"  # same tf, shortest document wins


def test_bm25_saturates_and_penalises_length():
    i = idf(100, 5)
    one, two, twenty, twentyone = (bm25(tf, 10, 10, i) for tf in (1, 2, 20, 21))
    assert two - one > 10 * (twentyone - twenty)
    assert twentyone < i * (K1 + 1)  # never above the ceiling
    assert bm25(3, 100, 10, i) < bm25(3, 10, 10, i)
    assert idf(100, 1) > idf(100, 50) > idf(100, 100) > 0


def test_or_semantics_rank_documents_with_more_terms_first(index):
    hits = search(index, "lazy foxes")
    assert hits[0].doc_id == "a"  # the only one with both terms
    assert {h.doc_id for h in hits} == {"a", "c"}


def test_must_and_must_not(index):
    assert {h.doc_id for h in search(index, "+dog")} == {"a", "b", "c"}
    assert {h.doc_id for h in search(index, "+dog -fox")} == {"b"}
    assert {h.doc_id for h in search(index, "dog +lazy")} == {"a"}
    assert search(index, "-dog") == []  # nothing positive to look for


def test_phrases(index):
    assert [h.doc_id for h in search(index, '"quick brown"')] == ["b", "a"]
    assert search(index, '"brown quick"') == []
    assert [h.doc_id for h in search(index, '"fox fox fox"')] == ["c"]
    assert [h.doc_id for h in search(index, '"lazy dog" -"brown dog"')] == ["a"]
    # Stopwords keep their place: "jumps over the lazy" still has to line up.
    assert [h.doc_id for h in search(index, '"jumps over the lazy"')] == ["a"]
    assert search(index, '"jumps the lazy"') == []


def test_phrase_frequency_is_its_tf(index):
    hit = search(index, '"fox fox"')[0]
    assert hit.explain[0][1] == 2  # positions 10-11 and 11-12


def test_prefix(index):
    assert {h.doc_id for h in search(index, "qui*")} == {"a", "b", "c"}  # quick, quicker
    assert search(index, "zz*") == []
    q = parse_query("q*")  # one letter is too short to expand: treated as a word
    assert not q.clauses[0].prefix


def test_query_parsing_edge_cases(index):
    assert parse_query("the of and").clauses == []
    assert search(index, "") == [] and search(index, "   ") == []
    assert {h.doc_id for h in search(index, '"quick brown')} == {"a", "b"}  # unclosed quote
    assert [c.kind for c in parse_query('a - b + "x y" +z -"w v"').clauses] == ["should", "must", "must", "must_not"]
    assert search(Index(), "anything") == []


def test_add_replace_remove(index):
    index.add("b", "completely different words")
    assert "b" not in {h.doc_id for h in search(index, "brown")}
    assert [h.doc_id for h in search(index, "different")] == ["b"]
    index.remove("b")
    assert search(index, "different") == []
    assert "differ" not in index.postings  # no empty posting lists left behind
    assert index.total_length == sum(d.length for d in index.docs.values())


def test_save_and_load_round_trip(index, tmp_path):
    path = tmp_path / "idx.json"
    index.add("h", "हिंदी में खोज", "Hindi")
    index.save(path)
    loaded = Index.load(path)
    assert loaded.postings == index.postings and loaded.docs == index.docs
    assert search(loaded, "खोज")[0].title == "Hindi"
    (tmp_path / "bad.json").write_text('{"format": "other"}')
    with pytest.raises(ValueError):
        Index.load(tmp_path / "bad.json")


def test_incremental_index_equals_fresh_index():
    rng = random.Random(7)
    vocab = "alpha beta gamma delta epsilon zeta eta theta iota kappa running runner ran".split()
    docs = {f"d{i}": " ".join(rng.choices(vocab, k=rng.randint(1, 30))) for i in range(60)}
    live = Index()
    for _ in range(300):  # random adds, replacements and removals
        doc_id = rng.choice(list(docs))
        if doc_id in live.docs and rng.random() < 0.3:
            live.remove(doc_id)
        else:
            live.add(doc_id, docs[doc_id])
    fresh = Index()
    for doc_id in live.docs:
        fresh.add(doc_id, docs[doc_id])
    assert live.postings == fresh.postings
    assert live.total_length == fresh.total_length
    for q in ["alpha", "run* -beta", '"gamma delta"', "+eta theta"]:
        assert [(h.doc_id, round(h.score, 9)) for h in search(live, q)] == [
            (h.doc_id, round(h.score, 9)) for h in search(fresh, q)
        ]


def test_phrase_search_agrees_with_brute_force():
    rng = random.Random(3)
    words = ["red", "green", "blue", "the", "big", "cat"]
    ix = Index()
    texts = {}
    for i in range(200):
        texts[str(i)] = " ".join(rng.choices(words, k=rng.randint(2, 12)))
        ix.add(str(i), texts[str(i)])
    for _ in range(100):
        phrase = " ".join(rng.choices(["red", "green", "blue", "big", "cat"], k=rng.randint(2, 3)))
        expected = {i for i, t in texts.items() if f" {phrase} " in f" {t} "}
        assert {h.doc_id for h in search(ix, f'"{phrase}"', limit=1000)} == expected, phrase


def test_snippet_marks_matches(index):
    hit = search(index, "lazy dog")[0]
    assert snippet(index, hit, "lazy dog") == "the quick brown fox jumps over the [lazy] [dog]"
    long = Index()
    long.add("x", " ".join(["filler"] * 50) + " the needle is here " + " ".join(["filler"] * 50))
    h = search(long, "needle")[0]
    s = snippet(long, h, "needle", width=8)
    assert s.startswith("… ") and s.endswith(" …") and "[needle]" in s
    assert len(s.split()) <= 8 + 2
    h = search(index, '"quick brown" -nothing')[0]
    assert "[quick] [brown]" in snippet(index, h, '"quick brown" -nothing', mark=("<b>", "</b>")).replace("<b>", "[").replace("</b>", "]")
