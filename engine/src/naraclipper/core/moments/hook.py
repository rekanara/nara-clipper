# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""The sentence to play first (PRD 4.3, plan M15): short, strong, and not how the clip starts anyway."""

import difflib
from typing import Any

from naraclipper.core.moments import heuristic
from naraclipper.core.moments.sentences import Sentence

MIN_MS, MAX_MS = 1_200, 5_000
LEAD_MS = 4_000  # a sentence this close to the start needs no hook
PAD_MS = 100
QUOTE_MATCH = 0.6


def suggest(sents: list[Sentence], start_ms: int, end_ms: int, quote: str = "") -> dict[str, Any] | None:
    """The model's quote when it fits, else the sentence with the most trigger words. None: nothing fits."""
    fits = [
        s
        for s in sents
        if s.start_ms >= start_ms + LEAD_MS and s.end_ms <= end_ms and MIN_MS <= s.end_ms - s.start_ms <= MAX_MS
    ]
    if not fits:
        return None
    q = heuristic.words(quote)

    def match(s: Sentence) -> float:
        return difflib.SequenceMatcher(None, q, heuristic.words(s.text), autojunk=False).ratio() if q else 0.0

    def strength(s: Sentence) -> tuple[int, int]:
        return sum(w in heuristic.TRIGGERS for w in heuristic.words(s.text)) + ("?" in s.text), len(s.text)

    best = max(fits, key=match)
    if match(best) < QUOTE_MATCH:
        best = max(fits, key=strength)
        if strength(best)[0] == 0:
            return None
    # Room to breathe, but not into the neighbours' words.
    before = max((s.end_ms for s in sents if s.end_ms <= best.start_ms), default=0)
    after = min((s.start_ms for s in sents if s.start_ms >= best.end_ms), default=end_ms)
    return {
        "start_ms": max(best.start_ms - PAD_MS, before, start_ms),
        "end_ms": min(best.end_ms + PAD_MS, after, end_ms),
        "text": best.text,
    }
