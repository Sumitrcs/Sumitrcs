# searchlite

[![CI](https://github.com/Sumitrcs/searchlite/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/searchlite/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A full-text search engine from scratch in Python: tokenizer, Porter stemmer, positional inverted index, BM25 ranking, phrase / prefix / exclude queries and highlighted snippets.** It's under 700 lines using only the standard library. Every piece is the same idea Elasticsearch, Lucene and SQLite's FTS5 use, small enough to read in an evening.

```text
$ searchlite index examples/docs -o docs.json
indexed 10 documents, 358 terms -> docs.json

$ searchlite search docs.json "sorted search" -n 3
1. Binary search  (binary-search.md, score 3.150)
   … low + (high - low) / 2. Binary [search] only works on [sorted] data. [Sorting] first costs O(n log n), which pays off when you [search] …
2. Sorting algorithms  (sorting.md, score 2.812)
   … carefully. Python's [sorted] uses Timsort, a hybrid of merge [sort] and insertion [sort] that is very fast on data that is already partly [sorted]
3. Inverted indexes  (inverted-index.md, score 0.676)
   … id to each word's posting list. Storing positions as well allows phrase queries: "binary [search]" matches only when [search] comes right after binary. [Searching] …
```

A search for "sorted" also found "Sorting" and "sort", because all three stem to `sort`. `--explain` shows where each score comes from:

```text
$ searchlite search docs.json "cache invalidation" -n 1 --explain
1. Caching  (caching.md, score 5.653)
   … doubly linked list so every operation takes constant time. The hard part is [invalidation]: knowing when a [cached] result is stale. Search engines [cache] …
     cache                tf=6   bm25=3.656
     invalidation         tf=1   bm25=1.997

$ searchlite stem The runners were running connections happily
the                -> (stopword, not indexed)
runners            -> runner
were               -> (stopword, not indexed)
running            -> run
connections        -> connect
happily            -> happili
```

## Install and use

```bash
pip install -e .                          # or: python -m searchlite.cli ...
searchlite index notes/ docs/ -o my.json  # every .txt, .md and .rst file
searchlite search my.json "binary search"
searchlite search my.json '"inverted index" -python' --explain
searchlite search my.json 'tokeni*' --json
searchlite stats my.json
```

| Query | Means |
|---|---|
| `search engine` | either word; documents with both rank higher |
| `+ranking` | must contain *ranking* |
| `-python` | must not contain *python* |
| `"inverted index"` | must contain the exact phrase |
| `-"hash table"` | must not contain the phrase |
| `normalis*` | any term starting with *normalis* |

As a library:

```python
from searchlite import Index, search, snippet

ix = Index()
ix.add("1", "The quick brown fox", title="Fox")
ix.add("2", "A lazy brown dog")
for hit in search(ix, "brown -dog"):
    print(hit.title, round(hit.score, 3), snippet(ix, hit, "brown -dog"))
```

## How it works

```text
searchlite/analyzer.py   text -> terms: tokenize, lowercase, stopwords, stem
searchlite/porter.py     the Porter stemmer (1980), rule by rule
searchlite/index.py      the inverted index: term -> {document: [positions]}
searchlite/search.py     query parser, BM25 ranking, phrase matching, snippets
searchlite/cli.py        the command-line tool
```

### 1. Analysis: text becomes terms

Computers compare strings exactly: `Running`, `running` and `runs` are three different strings. So every document, and every query, goes through the same **analyzer**:

1. **Tokenize:** split into words and remember where each one was, both its word number (position) and its character offsets (for highlighting later). Letters, digits and combining marks count as word characters. The marks matter for Hindi: the vowel signs in हिंदी are combining marks, and without them the word would fall apart.
2. **Lowercase.**
3. **Drop stopwords** like *the*, *of* and *is*, which appear everywhere and say nothing. They still use up a position, so the phrase `"state of the art"` still needs *art* exactly three words after *state*.
4. **Stem:** `connections`, `connected` and `connecting` all become `connect`.

```text
"The Runners were running!"  ->  [("runner", 1), ("run", 3)]
```

### 2. The Porter stemmer

Martin Porter's 1980 algorithm strips suffixes in five steps of simple rules, with no dictionary. Its key idea is the **measure** *m* of a word: how many vowel→consonant changes it has.

```text
m=0: tree, by      m=1: trouble, oats      m=2: troubles, private
```

A rule like `(m>0) ATIONAL → ATE` only fires if enough word is left. So *relational* → *relate*, but a short word that merely happens to end in those letters isn't chopped to nothing. The steps are:

1. Plurals and -ed/-ing: *caresses* → *caress*, *hopping* → *hop*.
2. Double suffixes: *-ization* → *-ize*.
3. -ic-, -full and -ness: *goodness* → *good*.
4. Remove -ant, -ence, -ment and so on when *m*>1.
5. Tidy a final -e or -ll.

The stems aren't real words (*happy* → *happi*), and they don't need to be. The query goes through the same steps, so *happiness* and *happy* meet at *happi*.

This implementation gives the same stem as the reference implementation (NLTK in original-algorithm mode) on **all 101,081 distinct words** found in Python's documentation and source. The tests include all 77 examples from Porter's paper, plus 3,586 word/stem pairs from that comparison.

### 3. The inverted index

Instead of storing "document → words", store **"word → documents"**, plus where in each document:

```text
"fox"   -> {"a": [3], "c": [0, 4, 10, 11, 12]}
"quick" -> {"a": [1], "b": [1], "c": [2]}
```

That's the inverted index, and it's why search is fast. To answer `fox` you read one posting list rather than every document. Adding a document appends to a few lists; removing one deletes its entries and drops lists that become empty. The index is saved as JSON with each document's text, and rebuilt on load.

### 4. Ranking with BM25

Finding matches is easy. Putting the best one first is the hard part. BM25 (Stephen Robertson and colleagues, 1994), still the default in Lucene and Elasticsearch, scores each query term in each document:

```text
                         tf × (k1 + 1)
score = idf × ──────────────────────────────────────
               tf + k1 × (1 − b + b × doclen / avglen)

idf = ln(1 + (N − df + 0.5) / (df + 0.5))
```

Each part has a job:

- **tf** (term frequency): more mentions, higher score. It **saturates**, though: the 2nd mention adds a lot, the 21st almost nothing. Repeating a word fifty times doesn't win, and the score can never pass `idf × (k1 + 1)`.
- **idf** (inverse document frequency): rare words count for more. *search* is in 7 of the 10 example documents, so it's worth little. *invalidation* is in one, so it's worth a lot. You can see this in the `--explain` output above.
- **Length normalisation:** a long document mentions everything somewhere, so the score is divided by how long it is compared with the average. `b = 0.75` sets how much; `k1 = 1.2` sets how fast tf saturates.

A document's score is the sum over the query's terms, so a document matching more of them ranks higher. A phrase counts as one term, and its tf is the number of times the whole phrase occurs.

### 5. Queries: AND, NOT, phrases and prefixes

The query parser turns `"binary search" -sorting tokeni*` into clauses:

- **Plain words** may match (OR).
- **`+word`** and **phrases** must match (AND).
- **`-word`** must not match (NOT).

The engine works with sets of document ids:

1. Intersect the must-match sets, or union the may-match ones when there are none.
2. Subtract the must-not sets.
3. Score what's left.

**Phrases** use positions. For `"quick brown"` the engine takes every place *quick* occurs, and keeps the ones where *brown* is at position + 1. A brute-force test checks this against plain string search on 200 random documents.

**Prefixes** (`tokeni*`) expand to every indexed term that starts with those letters. They match *stems*, so `runn*` finds nothing (the stem of *running* is *run*), while `run*` works.

### 6. Snippets

To show *why* a document matched, a window of about 24 words slides over its text. The engine keeps the window with the most *different* matching terms; ties go to the most matches, then the earliest. Matched words are wrapped in `[ ]`, or shown in bold on a terminal. Because the tokenizer kept character offsets, the snippet shows the original text, with its capitals and punctuation intact.

## How it's tested

**109 tests**, run on Python 3.10–3.13 in CI:

- **Stemmer:**
  - every example in Porter's paper;
  - the measure function on the paper's examples;
  - 3,586 pairs checked against the reference implementation;
  - the "-ion only after s or t" rule.
- **Analyzer:** positions and offsets, apostrophes, Hindi words with combining marks, stopword positions, and mixed words.
- **Ranking:**
  - a BM25 score worked out by hand;
  - saturation and length normalisation;
  - idf order;
  - short and frequent documents ranking first.
- **Queries:** OR / AND / NOT, phrases (order, stopword gaps, phrase tf), prefixes, unclosed quotes, and empty queries.
- **Property tests:**
  - 300 random adds, replaces and removes give exactly the same index and rankings as building it fresh;
  - phrase search agrees with brute-force string matching on 200 random documents.
- **Index and CLI:** save/load round trip (Hindi included), rejecting a file that isn't an index, snippets, and every CLI command and exit code.
- **Mutation-checked:** the suite fails if any of these is broken:
  - `y` as a vowel;
  - the -ion rule;
  - undoubling;
  - length normalisation;
  - idf;
  - phrase order;
  - NOT;
  - stopword positions;
  - combining marks;
  - posting-list cleanup.

## What you'll learn

- How search engines really work: analysis, inverted indexes, ranking
- The Porter stemmer, a classic rule-based algorithm, and how to verify it against a reference implementation
- BM25 and the ideas behind it: tf saturation, inverse document frequency, length normalisation
- Positional indexes and phrase queries
- Query parsing, and set operations (intersection, union, difference) as query logic
- Unicode-aware tokenizing, and why `isalnum()` alone isn't enough for Hindi
- Property-based and mutation testing to make sure tests catch real bugs

## Try it yourself

1. **Respect sentences.** A phrase can match across a full stop: in the example docs, `"binary search"` also matches "…right after binary. Searching…". Add a position gap at the end of each sentence so phrases can't cross it.
2. **Fuzzy matching.** Suggest "did you mean *search*?" for `serach`, using edit distance against the index's vocabulary.
3. **Field boosts.** Index titles separately and make a title match worth twice a body match.
4. **Faster AND queries.** Keep posting lists sorted and intersect them by walking two lists at once, starting with the shortest, instead of building sets.
5. **Proximity.** Score `search engine` higher when the two words are close together, even without quotes.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)). The Porter stemming algorithm is described in M.F. Porter, "An algorithm for suffix stripping", *Program* 14(3), 1980.
