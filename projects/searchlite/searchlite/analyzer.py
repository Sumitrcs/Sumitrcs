"""Turning text into index terms.

Search engines never compare raw text. Both documents and queries go
through the same *analyzer*: split into words, lowercase, drop words too
common to help, and stem what's left. "The Runners were running!" becomes
the terms runner, run (at positions 1 and 3), so a search for "run" finds it.
"""

import unicodedata
from dataclasses import dataclass

from .porter import stem

# Words so common that they say nothing about what a document is about.
STOPWORDS = frozenset(
    """a an and are as at be but by for from has have he her his i if in into is it its
    me my no not of on or our she so than that the their them then there these they this
    to was we were what when where which who will with you your""".split()
)


@dataclass(frozen=True)
class Token:
    text: str  # the word as it appears, lowercased
    position: int  # 0 for the first word, 1 for the next...
    start: int  # character offsets in the original text, for highlighting
    end: int


def _is_word_char(ch: str) -> bool:
    # Letters and digits, plus combining marks: Hindi vowel signs like the
    # "ि" in "हिंदी" are marks, and a word would break apart without them.
    return ch.isalnum() or unicodedata.category(ch).startswith("M")


def tokenize(text: str) -> list[Token]:
    """Split text into lowercase words, keeping where each one was.

    An apostrophe inside a word is dropped, so "don't" is one word, "dont".
    """
    tokens = []
    i, n = 0, len(text)
    while i < n:
        if not _is_word_char(text[i]):
            i += 1
            continue
        start = i
        chars = []
        while i < n:
            ch = text[i]
            if _is_word_char(ch):
                chars.append(ch)
            elif ch in "'\u2019" and chars and i + 1 < n and _is_word_char(text[i + 1]):
                pass  # skip the apostrophe, keep going
            else:
                break
            i += 1
        tokens.append(Token("".join(chars).lower(), len(tokens), start, i))
    return tokens


def normalize(word: str) -> str | None:
    """The index term for one lowercase word, or None for a stopword."""
    if word in STOPWORDS:
        return None
    if word.isascii() and word.isalpha():
        return stem(word)  # Porter's rules are for English only
    return word


def analyze(text: str) -> list[tuple[str, int]]:
    """(term, position) pairs. Stopwords are dropped but still take up a
    position, so the phrase "state of the art" still needs "art" exactly
    three words after "state"."""
    out = []
    for tok in tokenize(text):
        term = normalize(tok.text)
        if term is not None:
            out.append((term, tok.position))
    return out
