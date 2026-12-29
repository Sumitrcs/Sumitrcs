"""A positional inverted index.

A book's index lists, for each word, the pages it's on. An inverted index
is the same idea: for each term, the documents that contain it, and where.

    "search" -> {"intro.md": [4, 19], "bm25.md": [0]}
    "rank"   -> {"bm25.md": [2, 7, 30]}

To answer a query you look up a handful of terms instead of reading every
document. Positions make phrase queries possible: "inverted index" matches
only where "index" comes right after "inverted".
"""

import json
from dataclasses import dataclass
from pathlib import Path

from .analyzer import analyze

FORMAT = "searchlite-1"


@dataclass
class Document:
    title: str
    text: str
    length: int  # number of terms (for BM25's length normalisation)


class Index:
    def __init__(self) -> None:
        self.docs: dict[str, Document] = {}
        self.postings: dict[str, dict[str, list[int]]] = {}
        self.total_length = 0

    def __len__(self) -> int:
        return len(self.docs)

    @property
    def avg_length(self) -> float:
        return self.total_length / len(self.docs) if self.docs else 0.0

    def add(self, doc_id: str, text: str, title: str | None = None) -> None:
        """Index a document. Adding an id that exists replaces it."""
        if doc_id in self.docs:
            self.remove(doc_id)
        terms = analyze(text)
        for term, position in terms:
            self.postings.setdefault(term, {}).setdefault(doc_id, []).append(position)
        self.docs[doc_id] = Document(title or doc_id, text, len(terms))
        self.total_length += len(terms)

    def remove(self, doc_id: str) -> None:
        doc = self.docs.pop(doc_id)
        self.total_length -= doc.length
        for term, _ in analyze(doc.text):
            plist = self.postings.get(term)
            if plist is not None:
                plist.pop(doc_id, None)
                if not plist:
                    del self.postings[term]

    def doc_freq(self, term: str) -> int:
        """How many documents contain the term."""
        return len(self.postings.get(term, ()))

    def terms_with_prefix(self, prefix: str) -> list[str]:
        return sorted(t for t in self.postings if t.startswith(prefix))

    # Saving and loading. The postings are rebuilt from the stored text on
    # load, which keeps the file simple and means it can never disagree
    # with the documents.
    def save(self, path: str | Path) -> None:
        data = {
            "format": FORMAT,
            "docs": [{"id": i, "title": d.title, "text": d.text} for i, d in self.docs.items()],
        }
        Path(path).write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")

    @classmethod
    def load(cls, path: str | Path) -> "Index":
        data = json.loads(Path(path).read_text(encoding="utf-8"))
        if data.get("format") != FORMAT:
            raise ValueError(f"{path}: not a searchlite index")
        index = cls()
        for d in data["docs"]:
            index.add(d["id"], d["text"], d["title"])
        return index
