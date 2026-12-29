from pathlib import Path

import pytest

from searchlite.porter import measure, stem

# Every example given in Porter's 1980 paper, step by step.
PAPER = """
caresses caress  ponies poni  ties ti  caress caress  cats cat
feed feed  agreed agre  plastered plaster  bled bled  motoring motor  sing sing
conflated conflat  troubled troubl  sized size  hopping hop  tanned tan
falling fall  hissing hiss  fizzed fizz  failing fail  filing file
happy happi  sky sky
relational relat  conditional condit  rational ration  valenci valenc  hesitanci hesit
digitizer digit  conformabli conform  radicalli radic  differentli differ  vileli vile
analogousli analog  vietnamization vietnam  predication predic  operator oper
feudalism feudal  decisiveness decis  hopefulness hope  callousness callous
formaliti formal  sensitiviti sensit  sensibiliti sensibl
triplicate triplic  formative form  formalize formal  electriciti electr
electrical electr  hopeful hope  goodness good
revival reviv  allowance allow  inference infer  airliner airlin  gyroscopic gyroscop
adjustable adjust  defensible defens  irritant irrit  replacement replac
adjustment adjust  dependent depend  adoption adopt  homologou homolog
communism commun  activate activ  angulariti angular  homologous homolog
effective effect  bowdlerize bowdler
probate probat  rate rate  cease ceas  controll control  roll roll
generalizations gener  oscillators oscil
""".split()


@pytest.mark.parametrize("word,expected", list(zip(PAPER[::2], PAPER[1::2])))
def test_paper_examples(word, expected):
    assert stem(word) == expected


def test_measure_matches_the_paper():
    for word in ["tr", "ee", "tree", "y", "by"]:
        assert measure(word) == 0
    for word in ["trouble", "oats", "trees", "ivy"]:
        assert measure(word) == 1
    for word in ["troubles", "private", "oaten", "orrery"]:
        assert measure(word) == 2


def test_y_is_a_vowel_after_a_consonant():
    assert measure("syzygy") == 2  # s-y-z-y-g-y: y acts as a vowel each time
    assert stem("toy") == "toi" and stem("sky") == "sky"


def test_short_words_are_left_alone():
    assert stem("as") == "as" and stem("is") == "is" and stem("a") == "a"


def test_agrees_with_the_reference_implementation():
    lines = (Path(__file__).parent / "porter_vocab.txt").read_text().splitlines()
    pairs = [line.split() for line in lines if line and not line.startswith("#")]
    assert len(pairs) > 3000
    wrong = [(w, want, stem(w)) for w, want in pairs if stem(w) != want]
    assert wrong == []


def test_ion_is_removed_only_after_s_or_t():
    assert stem("adoption") == "adopt" and stem("decision") == "decis"
    assert stem("opinion") == "opinion" and stem("companion") == "companion"
