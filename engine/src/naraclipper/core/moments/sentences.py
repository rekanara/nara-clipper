# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Sentences from the word transcript and clip bounds that never cut a sentence (PRD 4.3, decision M3 A5)."""

import re
from dataclasses import dataclass
from typing import Any

END = re.compile(r"[.!?…]['\")\]]*$")
GAP_MS = 700  # a pause this long ends a sentence even without punctuation
PAD_MS = 150  # breathing room around the clip, never into the neighbouring word


@dataclass(frozen=True)
class Sentence:
    id: int
    start_ms: int
    end_ms: int
    text: str
    language: str


def split(transcript: dict[str, Any]) -> list[Sentence]:
    out: list[Sentence] = []
    for seg in transcript["segments"]:
        words = [w for w in seg["words"] if w["text"].strip()]
        cur: list[dict[str, Any]] = []
        for i, w in enumerate(words):
            cur.append(w)
            nxt = words[i + 1] if i + 1 < len(words) else None
            if nxt is None or END.search(w["text"]) or nxt["t0_ms"] - w["t1_ms"] > GAP_MS:
                text = " ".join(x["text"].strip() for x in cur)
                out.append(Sentence(len(out), cur[0]["t0_ms"], cur[-1]["t1_ms"], text, seg["language"]))
                cur = []
    return out


def bounds(s: list[Sentence], i: int, j: int, duration_ms: int) -> tuple[int, int]:
    """Clip range for sentences i..j with padding that stops at the neighbouring sentences."""
    prev_end = s[i - 1].end_ms if i > 0 else 0
    next_start = s[j + 1].start_ms if j + 1 < len(s) else duration_ms
    return max(s[i].start_ms - PAD_MS, prev_end, 0), min(s[j].end_ms + PAD_MS, next_start, duration_ms)


def fit(
    s: list[Sentence], i: int, j: int, min_ms: int, max_ms: int, lo: int = 0, hi: int | None = None
) -> tuple[int, int] | None:
    """Grow (right first, then left) or shrink (from the end) whole sentences until min <= length <= max.

    Stays within sentence ids lo..hi. None when no whole-sentence range fits (e.g. one sentence > max).
    """
    hi = len(s) - 1 if hi is None else hi

    def length(a: int, b: int) -> int:
        return s[b].end_ms - s[a].start_ms

    while length(i, j) > max_ms and j > i:
        j -= 1
    while length(i, j) < min_ms:
        if j < hi and length(i, j + 1) <= max_ms:
            j += 1
        elif i > lo and length(i - 1, j) <= max_ms:
            i -= 1
        else:
            break
    return (i, j) if length(i, j) <= max_ms else None
