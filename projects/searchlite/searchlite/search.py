"""Parsing queries, ranking with BM25, and building snippets.

Query syntax:

    search engine        either word; documents with both rank higher
    +ranking             must contain "ranking"
    -python              must not contain "python"
    "inverted index"     must contain this exact phrase
    -"hash table"        must not contain this phrase
    tokeni*              any term starting with "tokeni"
"""

import math
from dataclasses import dataclass, field

from .analyzer import normalize, tokenize
from .index import Index

K1 = 1.2  # how quickly repeating a term stops adding to the score
B = 0.75  # how much long documents are penalised (0 = not at all, 1 = fully)


@dataclass
class Clause:
    terms: list[tuple[str, int]]  # (term, offset): one term, or a phrase
    kind: str = "should"  # "should", "must" or "must_not"
    prefix: bool = False
    label: str = ""  # what the user typed, for --explain

    @property
    def is_phrase(self) -> bool:
        return len(self.terms) > 1


@dataclass
class Query:
    clauses: list[Clause] = field(default_factory=list)


def parse_query(text: str) -> Query:
    query = Query()
    i, n = 0, len(text)
    while i < n:
        if text[i].isspace():
            i += 1
            continue
        kind = "should"
        if text[i] in "+-" and i + 1 < n and not text[i + 1].isspace():
            kind = "must" if text[i] == "+" else "must_not"
            i += 1
        if text[i] == '"':
            end = text.find('"', i + 1)
            end = n if end == -1 else end  # an unclosed quote runs to the end
            raw = text[i + 1 : end]
            i = end + 1
            if kind == "should":
                kind = "must"  # a phrase is a requirement
        else:
            end = i
            while end < n and not text[end].isspace():
                end += 1
            raw = text[i:end]
            i = end
        clause = _make_clause(raw, kind)
        if clause is not None:
            query.clauses.append(clause)
    return query


def _make_clause(raw: str, kind: str) -> Clause | None:
    if raw.endswith("*") and len(raw.strip("*")) >= 2 and " " not in raw:
        word = raw.rstrip("*").lower()
        return Clause([(word, 0)], kind, prefix=True, label=raw)
    terms = []
    tokens = tokenize(raw)
    for tok in tokens:
        term = normalize(tok.text)
        if term is not None:
            terms.append((term, tok.position - tokens[0].position))
    if not terms:
        return None  # only stopwords or punctuation
    label = f'"{raw}"' if len(tokens) > 1 else raw
    return Clause(terms, kind, label=label)


def phrase_positions(index: Index, terms: list[tuple[str, int]], doc_id: str) -> list[int]:
    """Where the phrase starts in the document: positions p such that every
    term (term, offset) occurs at p + offset."""
    first, first_off = terms[0]
    starts = {p - first_off for p in index.postings.get(first, {}).get(doc_id, ())}
    for term, off in terms[1:]:
        at = set(index.postings.get(term, {}).get(doc_id, ()))
        starts = {s for s in starts if s + off in at}
        if not starts:
            break
    return sorted(starts)


def _matches(index: Index, clause: Clause) -> dict[str, int]:
    """doc id -> how often the clause occurs in it (tf)."""
    if clause.prefix:
        out: dict[str, int] = {}
        for term in index.terms_with_prefix(clause.terms[0][0]):
            for doc_id, positions in index.postings[term].items():
                out[doc_id] = out.get(doc_id, 0) + len(positions)
        return out
    if not clause.is_phrase:
        return {d: len(p) for d, p in index.postings.get(clause.terms[0][0], {}).items()}
    # A phrase: only documents that have every term can match, so check
    # positions only in those.
    term_docs = [set(index.postings.get(t, ())) for t, _ in clause.terms]
    candidates = set.intersection(*term_docs)
    out = {}
    for doc_id in candidates:
        if hits := phrase_positions(index, clause.terms, doc_id):
            out[doc_id] = len(hits)
    return out


def idf(n_docs: int, doc_freq: int) -> float:
    """Inverse document frequency: rare terms are worth more. A term in every
    document scores near zero; a term in one document scores highest. The
    +1 inside the log keeps it positive (the form Lucene uses)."""
    return math.log(1 + (n_docs - doc_freq + 0.5) / (doc_freq + 0.5))


def bm25(tf: int, doc_len: int, avg_len: float, term_idf: float) -> float:
    """Okapi BM25 for one term in one document.

    The tf part saturates: going from 1 to 2 mentions helps a lot, from 20
    to 21 hardly at all, so stuffing a word in doesn't win. Dividing by the
    relative length stops long documents winning just by being long."""
    norm = K1 * (1 - B + B * doc_len / avg_len)
    return term_idf * tf * (K1 + 1) / (tf + norm)


@dataclass
class Hit:
    doc_id: str
    title: str
    score: float
    explain: list[tuple[str, int, float]]  # (clause, tf, score)


def search(index: Index, query: str | Query, limit: int = 10) -> list[Hit]:
    q = parse_query(query) if isinstance(query, str) else query
    if not index.docs:
        return []
    matched = [(c, _matches(index, c)) for c in q.clauses]
    positive = [(c, m) for c, m in matched if c.kind != "must_not"]
    if not positive:
        return []  # "-foo" alone would mean "everything", which isn't useful

    musts = [set(m) for c, m in positive if c.kind == "must"]
    if musts:
        candidates = set.intersection(*musts)
    else:
        candidates = set().union(*(m for _, m in positive))
    for c, m in matched:
        if c.kind == "must_not":
            candidates -= set(m)

    n, avg = len(index.docs), index.avg_length
    hits = []
    for doc_id in candidates:
        doc = index.docs[doc_id]
        parts = []
        for c, m in positive:
            tf = m.get(doc_id, 0)
            if tf:
                parts.append((c.label, tf, bm25(tf, doc.length, avg, idf(n, len(m)))))
        hits.append(Hit(doc_id, doc.title, sum(p[2] for p in parts), parts))
    hits.sort(key=lambda h: (-h.score, h.doc_id))
    return hits[:limit]


def snippet(index: Index, hit: Hit, query: str | Query, width: int = 24, mark: tuple[str, str] = ("[", "]")) -> str:
    """The stretch of the document, about `width` words long, that contains
    the most different query terms, with each matching word marked."""
    q = parse_query(query) if isinstance(query, str) else query
    text = index.docs[hit.doc_id].text
    tokens = tokenize(text)
    if not tokens:
        return ""

    wanted: set[str] = set()
    prefixes: list[str] = []
    phrase_tokens: set[int] = set()
    for c in q.clauses:
        if c.kind == "must_not":
            continue
        if c.prefix:
            prefixes.append(c.terms[0][0])
        elif c.is_phrase:
            span = max(off for _, off in c.terms)
            for start in phrase_positions(index, c.terms, hit.doc_id):
                phrase_tokens.update(range(start, start + span + 1))
        else:
            wanted.add(c.terms[0][0])

    def label(tok):
        """A name for the query term this word matches, or None."""
        if tok.position in phrase_tokens:
            return "phrase:" + tok.text
        term = normalize(tok.text)
        if term is not None and (term in wanted or any(term.startswith(p) for p in prefixes)):
            return term
        return None

    labels = [label(t) for t in tokens]
    # Slide a window over the words and keep the one with the most distinct
    # matches (ties: the most matches, then the earliest).
    best_start, best_key = 0, (-1, -1)
    for start in range(max(1, len(tokens) - width + 1)):
        window = [x for x in labels[start : start + width] if x]
        key = (len(set(window)), len(window))
        if key > best_key:
            best_start, best_key = start, key
    end_tok = min(len(tokens), best_start + width) - 1

    out = []
    cursor = tokens[best_start].start
    for tok in tokens[best_start : end_tok + 1]:
        out.append(text[cursor : tok.start])
        word = text[tok.start : tok.end]
        out.append(f"{mark[0]}{word}{mark[1]}" if labels[tok.position] else word)
        cursor = tok.end
    body = " ".join("".join(out).split())  # flatten newlines and runs of spaces
    prefix = "… " if best_start > 0 else ""
    suffix = " …" if end_tok < len(tokens) - 1 else ""
    return prefix + body + suffix
