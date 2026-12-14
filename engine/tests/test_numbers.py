# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
from pathlib import Path

import pytest

from naraclipper.core.transcribe.numbers import Word, normalize_words, parse

CASES = json.loads((Path(__file__).resolve().parents[2] / "fixtures/id-testset/normalization.json").read_text())[
    "cases"
]


@pytest.mark.parametrize("case", CASES, ids=lambda c: c["text"])
def test_fixture_cases(case: dict[str, object]) -> None:
    n = parse(str(case["text"]))
    assert n is not None
    assert n.value == case["value"]
    assert n.unit == case.get("unit", "IDR" if str(case["text"]).lower().startswith("rp") else None)


@pytest.mark.parametrize("text", ["satu", "hal", "3m", "abc", "1,2,3", ""])
def test_not_numbers(text: str) -> None:
    assert parse(text) is None


def test_normalize_words_merges_and_keeps_raw() -> None:
    words = [
        Word(0, 300, "gaji"),
        Word(300, 600, "naik"),
        Word(600, 900, "dua"),
        Word(900, 1200, "puluh"),
        Word(1200, 1500, "lima"),
        Word(1500, 1800, "ribu,"),
        Word(1800, 2100, "satu"),
        Word(2100, 2400, "hal"),
    ]
    out = normalize_words(words)
    assert [w.text for w in out] == ["gaji", "naik", "25.000,", "satu", "hal"]
    assert out[2].raw == "dua puluh lima ribu," and (out[2].t0_ms, out[2].t1_ms) == (600, 1800)


def test_plain_digits_untouched() -> None:
    assert [w.text for w in normalize_words([Word(0, 1, "2026")])] == ["2026"]
