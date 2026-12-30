# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Pauses and filler words a clip can do without (plan M15, decision D63).

Whisper leaves out laughter and often an "eee", so a gap between words is not silence by itself: only
gaps that are quiet in the audio, and fillers it did write down, are cut. Gaps with sound in them are
reported as `sound` for the user to judge. fe/apps/admin/src/features/editor/tighten.ts is the same
code for the editor; both are tested with schema/recipe/examples/tighten.json.
"""

import re
import statistics
from dataclasses import dataclass
from typing import Any

MIN_MS = 600  # a shorter pause is rhythm, not dead air
PAD_MS = 125  # left on each side of a cut
QUIET_DB = 15  # this far below the clip's own speech level
FILLER = re.compile(r"(u+m+|u+h+m*|e{2,}h?|e+m+|e+r+m*|h+m+)[.,?!…]*", re.IGNORECASE)  # not "mm-hmm": a yes


@dataclass(frozen=True)
class Cut:
    start_ms: int
    end_ms: int
    kind: str  # pause | filler | sound


def find(words: list[dict[str, Any]], energy: list[float], hop: int, segs: list[dict[str, int]]) -> list[Cut]:
    """Cuts inside the segments, in source time; `words` are source time too."""
    out: list[Cut] = []
    inside = [
        [w for w in words if s["start_ms"] <= w["t0_ms"] and w["t1_ms"] <= s["end_ms"] and w["text"].strip()]
        for s in segs
    ]
    speech = [e for ws in inside for w in ws for e in energy[w["t0_ms"] // hop : w["t1_ms"] // hop + 1]]
    if not speech:
        return out
    limit = statistics.median_low(speech) - QUIET_DB
    for ws in inside:
        real = [w for w in ws if not FILLER.fullmatch(w["text"].strip())]
        for x, y in zip(real, real[1:], strict=False):
            lo, hi = x["t1_ms"], y["t0_ms"]
            fillers = [w for w in ws if w["t0_ms"] >= lo and w["t1_ms"] <= hi and w not in (x, y)]
            if hi - lo > MIN_MS or fillers:
                out += _gap(lo, hi, fillers, energy, hop, limit)
    return out


def _gap(lo: int, hi: int, fillers: list[dict[str, Any]], energy: list[float], hop: int, limit: float) -> list[Cut]:
    runs: list[list[int]] = []  # stretches that are quiet or a filler
    for h in range(lo // hop, -(-hi // hop)):
        a, b = max(lo, h * hop), min(hi, (h + 1) * hop)
        quiet = h >= len(energy) or energy[h] < limit
        if quiet or any(w["t0_ms"] < b and w["t1_ms"] > a for w in fillers):
            if runs and runs[-1][1] == a:
                runs[-1][1] = b
            else:
                runs.append([a, b])
    out = []
    for a, b in runs:
        said = [w for w in fillers if w["t0_ms"] < b and w["t1_ms"] > a]
        if said:
            start, end = min(a + PAD_MS, said[0]["t0_ms"]), max(b - PAD_MS, said[-1]["t1_ms"])
            out.append(Cut(start, end, "filler"))
        elif b - a > MIN_MS:
            out.append(Cut(a + PAD_MS, b - PAD_MS, "pause"))
    if not out and hi - lo > MIN_MS:
        out.append(Cut(lo + PAD_MS, hi - PAD_MS, "sound"))
    return out


def keep(segs: list[dict[str, int]], cuts: list[Cut]) -> list[dict[str, int]]:
    """The segments without the pauses and fillers; what has sound in it stays."""
    out = [dict(s) for s in segs]
    for c in cuts:
        if c.kind != "sound":
            out = [
                {"start_ms": a, "end_ms": b}
                for s in out
                for a, b in (
                    (s["start_ms"], min(s["end_ms"], c.start_ms)),
                    (max(s["start_ms"], c.end_ms), s["end_ms"]),
                )
                if b > a
            ]
    return out


def tighten(
    recipe: dict[str, Any], transcript: dict[str, Any], signals: dict[str, Any], min_ms: int = 0
) -> dict[str, Any]:
    """The recipe without its pauses, the longest first and never under `min_ms`: some platforms only pay
    for videos over a minute."""
    from naraclipper.core.recipe.retime import retime

    words = [w for s in transcript["segments"] for w in s["words"]]
    cuts = find(words, signals["energy_db"], signals["hop_ms"], recipe["segments"])
    spare = sum(s["end_ms"] - s["start_ms"] for s in recipe["segments"]) - min_ms
    chosen = []
    for c in sorted((c for c in cuts if c.kind != "sound"), key=lambda c: c.start_ms - c.end_ms):
        if (ms := c.end_ms - c.start_ms) <= spare:
            chosen.append(c)
            spare -= ms
    segs = keep(recipe["segments"], chosen)
    return recipe if segs == recipe["segments"] else retime(recipe, segs)
