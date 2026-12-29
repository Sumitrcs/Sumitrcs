"""The Porter stemming algorithm, exactly as published in 1980.

M.F. Porter, "An algorithm for suffix stripping", Program 14(3), 130-137.

A stemmer maps related words to one key, so a search for "connect" also
finds "connected", "connecting" and "connection" (all become "connect").
The result is a stem, not a dictionary word: "happy" becomes "happi" and
"relational" becomes "relat". That's fine, because the same rules run on
the documents and on the query, so both sides meet at the same key.

The algorithm works on the *measure* m of a word, which counts its
vowel-consonant sequences. Writing C for a run of consonants and V for a
run of vowels, every word has the form [C](VC)^m[V]:

    m=0  tree, by          m=1  trouble, oats, ivy      m=2  troubles, private

Rules like "(m>0) ATIONAL -> ATE" only fire when what's left is long
enough, which stops short words from being cut down to nothing.
"""

VOWELS = frozenset("aeiou")


def _is_consonant(word: str, i: int) -> bool:
    """y is a consonant at the start or after a vowel, a vowel after a consonant."""
    ch = word[i]
    if ch in VOWELS:
        return False
    if ch == "y":
        return i == 0 or not _is_consonant(word, i - 1)
    return True


def measure(stem: str) -> int:
    """The m in [C](VC)^m[V]: how many times a vowel run is followed by a consonant run."""
    m = 0
    previous_was_vowel = False
    for i in range(len(stem)):
        if _is_consonant(stem, i):
            if previous_was_vowel:
                m += 1
            previous_was_vowel = False
        else:
            previous_was_vowel = True
    return m


def _has_vowel(stem: str) -> bool:
    return any(not _is_consonant(stem, i) for i in range(len(stem)))


def _ends_double_consonant(word: str) -> bool:
    return len(word) >= 2 and word[-1] == word[-2] and _is_consonant(word, len(word) - 1)


def _ends_cvc(word: str) -> bool:
    """*o: consonant-vowel-consonant, where the last consonant isn't w, x or y (as in hop, not hoy)."""
    if len(word) < 3:
        return False
    return (
        _is_consonant(word, len(word) - 3)
        and not _is_consonant(word, len(word) - 2)
        and _is_consonant(word, len(word) - 1)
        and word[-1] not in "wxy"
    )


def _replace_longest(word: str, rules: list[tuple[str, str]], min_measure: int) -> str:
    """Steps 2-4: find the longest matching suffix. If its stem is too short, stop
    there: the rule matched, so no shorter suffix gets a chance."""
    for suffix, replacement in sorted(rules, key=lambda r: -len(r[0])):
        if word.endswith(suffix):
            stem = word[: len(word) - len(suffix)]
            if measure(stem) > min_measure:
                return stem + replacement
            return word
    return word


STEP2 = [
    ("ational", "ate"), ("tional", "tion"), ("enci", "ence"), ("anci", "ance"),
    ("izer", "ize"), ("abli", "able"), ("alli", "al"), ("entli", "ent"),
    ("eli", "e"), ("ousli", "ous"), ("ization", "ize"), ("ation", "ate"),
    ("ator", "ate"), ("alism", "al"), ("iveness", "ive"), ("fulness", "ful"),
    ("ousness", "ous"), ("aliti", "al"), ("iviti", "ive"), ("biliti", "ble"),
]  # fmt: skip

STEP3 = [
    ("icate", "ic"), ("ative", ""), ("alize", "al"), ("iciti", "ic"),
    ("ical", "ic"), ("ful", ""), ("ness", ""),
]  # fmt: skip

STEP4 = [
    "al", "ance", "ence", "er", "ic", "able", "ible", "ant", "ement", "ment",
    "ent", "ion", "ou", "ism", "ate", "iti", "ous", "ive", "ize",
]  # fmt: skip


def _step1ab(w: str) -> str:
    # Step 1a: plurals.
    if w.endswith("sses"):
        w = w[:-2]
    elif w.endswith("ies"):
        w = w[:-2]
    elif w.endswith("ss"):
        pass
    elif w.endswith("s"):
        w = w[:-1]

    # Step 1b: -ed and -ing.
    if w.endswith("eed"):
        if measure(w[:-3]) > 0:
            w = w[:-1]
        return w
    for suffix in ("ed", "ing"):
        if w.endswith(suffix) and _has_vowel(w[: -len(suffix)]):
            w = w[: -len(suffix)]
            # Tidy up what's left, so "conflat(ed)" and "conflat(ing)" both
            # become "conflate", and "hopp(ing)" becomes "hop".
            if w.endswith(("at", "bl", "iz")):
                w += "e"
            elif _ends_double_consonant(w) and w[-1] not in "lsz":
                w = w[:-1]
            elif measure(w) == 1 and _ends_cvc(w):
                w += "e"
            break
    return w


def stem(word: str) -> str:
    """Stem one lowercase English word."""
    if len(word) <= 2:
        return word  # too short to have a suffix worth removing
    w = _step1ab(word)

    # Step 1c: happy -> happi, but sky stays (no vowel before the y).
    if w.endswith("y") and _has_vowel(w[:-1]):
        w = w[:-1] + "i"

    w = _replace_longest(w, STEP2, 0)  # double suffixes: -ization -> -ize
    w = _replace_longest(w, STEP3, 0)  # -icate, -ful, -ness ...

    # Step 4: remove a final suffix if the stem stays long enough (m>1).
    for suffix in sorted(STEP4, key=len, reverse=True):
        if w.endswith(suffix):
            s = w[: -len(suffix)]
            if measure(s) > 1 and (suffix != "ion" or s.endswith(("s", "t"))):
                w = s
            break

    # Step 5a: drop a final e (probate -> probat, but rate stays).
    if w.endswith("e"):
        s = w[:-1]
        m = measure(s)
        if m > 1 or (m == 1 and not _ends_cvc(s)):
            w = s
    # Step 5b: controll -> control.
    if measure(w) > 1 and _ends_double_consonant(w) and w.endswith("l"):
        w = w[:-1]
    return w
