# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Evaluation metrics from PRD 6.4 ("Kerangka evaluasi")."""

import re
import statistics
from collections.abc import Sequence
from dataclasses import dataclass


def _words(text: str) -> list[str]:
    return re.findall(r"[\w']+", text.lower())


def wer(reference: str, hypothesis: str) -> float:
    """Word error rate: word-level edit distance / reference length. Case and punctuation are ignored."""
    ref, hyp = _words(reference), _words(hypothesis)
    if not ref:
        return 0.0 if not hyp else 1.0
    prev = list(range(len(hyp) + 1))
    for i, r in enumerate(ref, 1):
        cur = [i]
        for j, h in enumerate(hyp, 1):
            cur.append(min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (r != h)))
        prev = cur
    return prev[-1] / len(ref)


@dataclass(frozen=True)
class TimingDelta:
    median_ms: float
    p90_ms: float


def word_timing_delta(reference_ms: Sequence[int], predicted_ms: Sequence[int]) -> TimingDelta:
    """Absolute start-time error of aligned word pairs (same index = same word)."""
    if len(reference_ms) != len(predicted_ms) or not reference_ms:
        raise ValueError("need two equal-length, non-empty timestamp lists")
    deltas = sorted(abs(a - b) for a, b in zip(reference_ms, predicted_ms, strict=True))
    p90 = deltas[min(len(deltas) - 1, int(0.9 * len(deltas)))]
    return TimingDelta(statistics.median(deltas), p90)


Span = tuple[int, int]


def _overlap(a: Span, b: Span) -> float:
    inter = max(0, min(a[1], b[1]) - max(a[0], b[0]))
    return inter / min(a[1] - a[0], b[1] - b[0])


def precision_at_k(predicted: Sequence[Span], chosen: Sequence[Span], k: int = 10, min_overlap: float = 0.5) -> float:
    """Share of the top-k predicted moments that overlap a human-chosen span by at least min_overlap."""
    top = predicted[:k]
    if not top:
        return 0.0
    return sum(any(_overlap(p, c) >= min_overlap for c in chosen) for p in top) / len(top)


def cut_mid_sentence(clips: Sequence[Span], sentence_bounds_ms: Sequence[int], tolerance_ms: int = 150) -> int:
    """Count clip edges that are not within tolerance of a sentence boundary. Target: 0."""
    return sum(not any(abs(edge - b) <= tolerance_ms for b in sentence_bounds_ms) for clip in clips for edge in clip)
