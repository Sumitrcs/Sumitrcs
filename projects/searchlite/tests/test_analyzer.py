from searchlite.analyzer import analyze, tokenize


def test_tokenize_keeps_offsets_and_positions():
    text = "Hello, World! It's 2026."
    toks = tokenize(text)
    assert [t.text for t in toks] == ["hello", "world", "its", "2026"]
    assert [t.position for t in toks] == [0, 1, 2, 3]
    assert [text[t.start : t.end] for t in toks] == ["Hello", "World", "It's", "2026"]


def test_apostrophes_only_join_inside_words():
    assert [t.text for t in tokenize("don't 'quoted' rock'n'roll it\u2019s")] == ["dont", "quoted", "rocknroll", "its"]


def test_hindi_words_stay_whole():
    # The vowel signs in these words are combining marks, not letters.
    toks = tokenize("नमस्ते दुनिया, हिंदी!")
    assert [t.text for t in toks] == ["नमस्ते", "दुनिया", "हिंदी"]
    assert analyze("हिंदी") == [("हिंदी", 0)]  # not stemmed: Porter is for English


def test_stopwords_keep_their_positions():
    assert analyze("The state of the art") == [("state", 1), ("art", 4)]


def test_stemming_and_lowercasing():
    assert analyze("Running RUNS run") == [("run", 0), ("run", 1), ("run", 2)]
    assert analyze("abc123 x86") == [("abc123", 0), ("x86", 1)]  # mixed words aren't stemmed


def test_empty_and_punctuation_only():
    assert tokenize("") == [] and tokenize("... !!! ---") == []
