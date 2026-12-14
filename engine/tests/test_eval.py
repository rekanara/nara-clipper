# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import pytest

from naraclipper.eval import cut_mid_sentence, precision_at_k, wer, word_timing_delta


def test_wer() -> None:
    assert wer("Jadi gaji naik terus", "jadi gaji naik terus!") == 0
    assert wer("jadi gaji naik terus", "jadi naik terus") == 0.25
    assert wer("a b", "a x b y") == 1.0
    assert wer("", "") == 0


def test_word_timing_delta() -> None:
    d = word_timing_delta([0, 100, 200, 300], [10, 100, 260, 300])
    assert d.median_ms == 5
    assert d.p90_ms == 60
    with pytest.raises(ValueError):
        word_timing_delta([0], [])


def test_precision_at_k() -> None:
    chosen = [(0, 30_000), (60_000, 90_000)]
    assert precision_at_k([(1_000, 31_000), (61_000, 91_000), (200_000, 230_000), (300_000, 330_000)], chosen) == 0.5
    assert precision_at_k([], chosen) == 0


def test_cut_mid_sentence() -> None:
    bounds = [0, 5_000, 12_000, 20_000]
    assert cut_mid_sentence([(0, 12_050)], bounds) == 0
    assert cut_mid_sentence([(5_000, 15_000)], bounds) == 1
