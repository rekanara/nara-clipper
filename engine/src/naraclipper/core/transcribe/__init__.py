# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Transcription stages: VAD, chunking, per-chunk transcription, merge, hallucination filter (PRD 6.4).

Times are integer milliseconds from the start of the working copy.
"""

import re
from dataclasses import asdict, dataclass, field, replace
from pathlib import Path
from typing import Any, Protocol

import numpy as np
import numpy.typing as npt

from naraclipper.core.media import SAMPLE_RATE

Span = tuple[int, int]
Audio = npt.NDArray[np.float32]


@dataclass
class TWord:
    t0_ms: int
    t1_ms: int
    text: str
    prob: float = 1.0
    raw: str | None = None
    aligned: bool = False  # True once a forced aligner re-timed it (A5: not yet in M1)


# A piece whisper split off a word: "-time", ",000", "'s" (a lone "-" is a dash, not a piece).
_PIECE = re.compile(r"^(?:-\w|[,.]\d|'\w)")


def join_parts(words: list[TWord], starts: list[bool] | None = None) -> list[TWord]:
    """Glue pieces back onto the word before them ("part" "-time" -> "part-time", "14" ",000" -> "14,000").

    `starts` marks the tokens that begin a word (faster-whisper's leading space). Without it (older cached
    transcripts, other providers) pieces are recognised by their shape.
    """
    out: list[TWord] = []
    for i, w in enumerate(words):
        piece = not starts[i] if starts is not None else bool(_PIECE.match(w.text))
        if out and piece:
            p = out[-1]
            out[-1] = replace(p, t1_ms=w.t1_ms, text=p.text + w.text, prob=min(p.prob, w.prob))
        else:
            out.append(w)
    return out


@dataclass
class TSegment:
    start_ms: int
    end_ms: int
    text: str
    language: str
    words: list[TWord] = field(default_factory=list)
    avg_logprob: float = 0.0
    compression_ratio: float = 1.0
    no_speech_prob: float = 0.0

    def to_json(self) -> dict[str, Any]:
        d = asdict(self)
        for w in d["words"]:
            if w["raw"] is None:
                del w["raw"]
        return d


class TranscriberAdapter(Protocol):
    name: str
    model: str

    def transcribe(self, audio: Audio, language: str | None) -> list[TSegment]:
        """Transcribe 16 kHz mono audio; times relative to the start of `audio`."""
        ...


# --- VAD -----------------------------------------------------------------------------------------


def speech_map(audio: Audio, min_silence_ms: int = 500) -> list[Span]:
    """Speech regions from Silero VAD (bundled with faster-whisper)."""
    from faster_whisper.vad import VadOptions, get_speech_timestamps

    if audio.size == 0:
        return []
    opts = VadOptions(min_silence_duration_ms=min_silence_ms, speech_pad_ms=200)
    return [
        (s["start"] * 1000 // SAMPLE_RATE, s["end"] * 1000 // SAMPLE_RATE) for s in get_speech_timestamps(audio, opts)
    ]


def speech_ms(audio: Audio) -> int:
    return sum(e - s for s, e in speech_map(audio))


def plan_chunks(duration_ms: int, speech: list[Span], target_ms: int = 600_000, overlap_ms: int = 5_000) -> list[Span]:
    """Split into ~target_ms chunks, cutting at the pause nearest each boundary, with overlap on both sides."""
    if duration_ms <= target_ms + overlap_ms:
        return [(0, duration_ms)]
    gaps = [(a[1] + b[0]) // 2 for a, b in zip(speech, speech[1:], strict=False)] or [duration_ms // 2]
    cuts: list[int] = []
    t = target_ms
    while t < duration_ms - target_ms // 4:
        cut = min(gaps, key=lambda g: abs(g - t))
        if abs(cut - t) > target_ms // 4:  # no pause near: cut blind, overlap absorbs the split word
            cut = t
        if not cuts or cut > cuts[-1] + target_ms // 4:
            cuts.append(cut)
        t = (cuts[-1] if cuts else t) + target_ms
    bounds = [0, *cuts, duration_ms]
    return [
        (max(0, a - overlap_ms), min(duration_ms, b + overlap_ms)) for a, b in zip(bounds, bounds[1:], strict=False)
    ]


def chunk_cuts(chunks: list[Span]) -> list[Span]:
    """The non-overlapping part each chunk owns: from the middle of one overlap to the middle of the next."""
    owned = []
    for i, (a, b) in enumerate(chunks):
        lo = 0 if i == 0 else (a + chunks[i - 1][1]) // 2
        hi = b if i == len(chunks) - 1 else (chunks[i + 1][0] + b) // 2
        owned.append((lo, hi))
    return owned


def merge(chunks: list[Span], results: list[list[TSegment]]) -> list[TSegment]:
    """Shift chunk-relative times to absolute and drop the duplicate words in overlaps."""
    out: list[TSegment] = []
    for (start, _), (lo, hi), segs in zip(chunks, chunk_cuts(chunks), results, strict=True):
        for seg in segs:
            words = [replace(w, t0_ms=w.t0_ms + start, t1_ms=w.t1_ms + start) for w in seg.words]
            words = [w for w in words if lo <= w.t0_ms < hi]
            s0, s1 = seg.start_ms + start, seg.end_ms + start
            if not words and not (lo <= s0 < hi):
                continue
            text = " ".join(w.text for w in words) if words else seg.text
            out.append(
                replace(
                    seg,
                    start_ms=words[0].t0_ms if words else s0,
                    end_ms=words[-1].t1_ms if words else s1,
                    text=text,
                    words=words,
                )
            )
    return out


# --- hallucination filter ------------------------------------------------------------------------


@dataclass(frozen=True)
class FilterOptions:
    max_compression_ratio: float = 2.4
    min_avg_logprob: float = -1.0
    max_no_speech_prob: float = 0.6
    min_speech_overlap: float = 0.3  # share of the segment that must fall inside VAD speech
    max_repeats: int = 2  # a segment text seen more than this many times in a row is dropped


def _phrases() -> set[str]:
    lines = (Path(__file__).parent / "hallucinations.txt").read_text().splitlines()
    return {line.strip().lower() for line in lines if line.strip() and not line.startswith("#")}


def _norm(text: str) -> str:
    return re.sub(r"[^\w ]+", "", text.lower()).strip()


def _overlap(seg: Span, speech: list[Span]) -> float:
    inside = sum(max(0, min(seg[1], e) - max(seg[0], s)) for s, e in speech)
    return inside / max(1, seg[1] - seg[0])


def filter_hallucinations(
    segs: list[TSegment], speech: list[Span], opts: FilterOptions = FilterOptions()
) -> list[TSegment]:
    phrases = {_norm(p) for p in _phrases()}
    out: list[TSegment] = []
    run, prev = 0, ""
    for s in segs:
        key = _norm(s.text)
        run = run + 1 if key == prev else 1
        prev = key
        if (
            not key
            or key in phrases
            or run > opts.max_repeats
            or s.compression_ratio > opts.max_compression_ratio
            or (s.avg_logprob < opts.min_avg_logprob and s.no_speech_prob > opts.max_no_speech_prob / 2)
            or s.no_speech_prob > opts.max_no_speech_prob
            or _overlap((s.start_ms, s.end_ms), speech) < opts.min_speech_overlap
        ):
            continue
        out.append(s)
    return out
