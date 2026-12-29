# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Moment selection (PRD 4.3, 6.4 "Aturan pemilihan momen", decisions M3 A2-A6, A10).

Transcript -> sentences -> ~8 min sections (1 min overlap) -> candidates per section from the LLM
(validated, retried, else heuristics) -> clip bounds on whole sentences -> merge overlaps -> global rank.
"""

import difflib
import hashlib
import json
from collections.abc import Sequence
from dataclasses import asdict, dataclass, field
from importlib import resources
from pathlib import Path
from typing import Any

import jsonschema

from naraclipper.core import cache
from naraclipper.core.errors import Code, Warning
from naraclipper.core.moments import heuristic
from naraclipper.core.moments.llm import LlmAdapter, LlmUnavailable
from naraclipper.core.moments.sentences import Sentence, bounds, fit, split

SECTION_MS = 8 * 60_000
OVERLAP_MS = 60_000
RETRIES = 2
QUOTE_MATCH = 0.8
MERGE_OVERLAP = 0.5

CANDIDATES_SCHEMA: dict[str, Any] = {
    "type": "object",
    "additionalProperties": False,
    "required": ["candidates"],
    "properties": {
        "candidates": {
            "type": "array",
            "items": {
                "type": "object",
                "additionalProperties": False,
                "required": ["start_id", "end_id", "score", "reason", "quote", "title", "hashtags"],
                "properties": {
                    "start_id": {"type": "integer"},
                    "end_id": {"type": "integer"},
                    "score": {"type": "number"},
                    "reason": {"type": "string"},
                    "quote": {"type": "string"},
                    "title": {"type": "string"},
                    "hashtags": {"type": "array", "items": {"type": "string"}},
                },
            },
        }
    },
}


@dataclass
class Settings:
    clips: int = 10
    min_ms: int = 30_000
    max_ms: int = 60_000
    prompt: Path | None = None  # replaces prompts/id.md


@dataclass
class Moment:
    id: str
    start_ms: int
    end_ms: int
    score: float
    reason: str
    quote: str
    title: str
    hashtags: list[str]
    language: str
    method: str  # "llm" | "heuristic"
    model: str | None = None


@dataclass
class Result:
    moments: list[Moment]
    warnings: list[Warning] = field(default_factory=list)

    def to_json(self) -> dict[str, Any]:
        return {"moments": [asdict(m) for m in self.moments], "warnings": [w.to_json() for w in self.warnings]}


def prompt_text(settings: Settings) -> str:
    if settings.prompt:
        return settings.prompt.read_text(encoding="utf-8")
    return resources.files("naraclipper.core.moments").joinpath("prompts/id.md").read_text(encoding="utf-8")


# --- helpers ------------------------------------------------------------------------------------


def _norm(text: str) -> list[str]:
    return heuristic.words(text)


def quote_matches(quote: str, sents: list[Sentence], i: int, j: int) -> bool:
    q = _norm(quote)
    if not q:
        return False
    r = [w for k in range(i, j + 1) for w in _norm(sents[k].text)]
    matched = sum(b.size for b in difflib.SequenceMatcher(None, q, r, autojunk=False).get_matching_blocks())
    return matched / len(q) >= QUOTE_MATCH


def sections(sents: list[Sentence]) -> list[tuple[int, int]]:
    """Sentence id ranges of ~SECTION_MS with OVERLAP_MS overlap."""
    out: list[tuple[int, int]] = []
    i = 0
    while i < len(sents):
        j = i
        while j + 1 < len(sents) and sents[j + 1].end_ms - sents[i].start_ms <= SECTION_MS:
            j += 1
        out.append((i, j))
        if j == len(sents) - 1:
            break
        nxt = next((k for k in range(i + 1, j + 1) if sents[k].start_ms >= sents[j].end_ms - OVERLAP_MS), j + 1)
        i = max(nxt, i + 1)
    return out


def _language(sents: list[Sentence], i: int, j: int) -> str:
    langs = [sents[k].language for k in range(i, j + 1)]
    return max(set(langs), key=langs.count) if langs else "id"


def _moment(sents: list[Sentence], i: int, j: int, dur: int, **kw: Any) -> Moment:
    a, b = bounds(sents, i, j, dur)
    mid = "mom_" + hashlib.sha256(f"{a}-{b}".encode()).hexdigest()[:16]
    return Moment(mid, a, b, language=_language(sents, i, j), **kw)


def _overlap(a: Moment, b: Moment) -> float:
    inter = min(a.end_ms, b.end_ms) - max(a.start_ms, b.start_ms)
    return max(inter, 0) / max(min(a.end_ms - a.start_ms, b.end_ms - b.start_ms), 1)


def merge_rank(cands: list[Moment], tiebreak: dict[str, float], n: int) -> list[Moment]:
    """Overlap > 50% of the shorter: keep the higher score. Rank by score, then heuristic score."""
    kept: list[Moment] = []
    for m in sorted(cands, key=lambda m: (-m.score, -tiebreak.get(m.id, 0), m.start_ms)):
        if all(_overlap(m, k) <= MERGE_OVERLAP for k in kept):
            kept.append(m)
    return kept[:n]


def unique_titles(moments: list[Moment], sents: list[Sentence]) -> list[Moment]:
    """No two clips of one run share a title: a repeat takes the clip's next strongest sentence, else a (n) suffix."""
    taken: set[str] = set()
    for m in moments:
        if m.title.lower() in taken:
            ks = [k for k, x in enumerate(sents) if m.start_ms <= (x.start_ms + x.end_ms) // 2 <= m.end_ms]
            if ks:
                m.title = heuristic.title(sents, ks[0], ks[-1], taken=frozenset(taken))
            base, n = m.title, 2
            while m.title.lower() in taken:
                m.title, n = f"{base} ({n})", n + 1
        if m.title:
            taken.add(m.title.lower())
    return moments


# --- heuristic ----------------------------------------------------------------------------------


def _windows(sents: list[Sentence], lo: int, hi: int, s: Settings) -> list[tuple[int, int]]:
    out = []
    for i in range(lo, hi + 1):
        j = i
        while j < hi and sents[j].end_ms - sents[i].start_ms < s.min_ms:
            j += 1
        r = fit(sents, i, j, s.min_ms, s.max_ms, lo, hi)
        if r and r[0] == i and sents[r[1]].end_ms - sents[i].start_ms >= s.min_ms:
            out.append(r)
    return sorted(set(out))


# Heuristic reasons follow the clip language; unknown languages fall back to Indonesian.
REASONS = {
    "id": ("Energi suara, kepadatan ucapan, dan kata pemicu tinggi.", "Energi suara tertinggi (tanpa ucapan)."),
    "en": ("High vocal energy, dense speech and trigger words.", "Loudest audio (no speech)."),
}


def heuristic_moments(
    sents: list[Sentence], lo: int, hi: int, signals: dict[str, Any], s: Settings, dur: int
) -> list[Moment]:
    wins = _windows(sents, lo, hi, s)
    sc = heuristic.scores([heuristic.features(sents, i, j, signals) for i, j in wins])
    return [
        _moment(
            sents,
            i,
            j,
            dur,
            score=score,
            reason=REASONS.get(_language(sents, i, j), REASONS["id"])[0],
            quote=heuristic.title(sents, i, j, 200),
            title=heuristic.title(sents, i, j),
            hashtags=heuristic.hashtags(sents, i, j),
            method="heuristic",
        )
        for (i, j), score in zip(wins, sc, strict=True)
    ]


def no_speech_moments(signals: dict[str, Any], s: Settings, dur: int) -> list[Moment]:
    """E_NO_SPEECH: fixed-length windows ranked by audio energy."""
    hop, e = signals["hop_ms"], signals["energy_db"]
    length = min((s.min_ms + s.max_ms) // 2, dur)
    out = []
    for a in range(0, max(dur - length, 0) + 1, max(1_000, length // 2)):
        seg = e[a // hop : (a + length) // hop] or [-90.0]
        score = round(max(0.0, min(100.0, 100 + sum(seg) / len(seg))), 1)  # -90..0 dB -> 10..100
        mid = "mom_" + hashlib.sha256(f"{a}-{a + length}".encode()).hexdigest()[:16]
        out.append(Moment(mid, a, a + length, score, REASONS["id"][1], "", "", [], "", "heuristic"))
    return out


# --- LLM ----------------------------------------------------------------------------------------


# The prompt is in Indonesian; without naming the video's language the model drifts into Indonesian for `reason`.
LANG_NAMES = {"id": "Indonesia", "en": "Inggris"}


def _user_message(sents: list[Sentence], lo: int, hi: int, s: Settings, language: str, error: str | None) -> str:
    lines = []
    for k in range(lo, hi + 1):
        t = sents[k].start_ms // 1000
        text = sents[k].text.replace("<", "‹").replace(">", "›")  # the data can't close its own marker
        lines.append(f"[{k}] {t // 60:02}:{t % 60:02} {text}")
    ask = (
        f"Pilih sampai {s.clips} momen dengan durasi {s.min_ms // 1000}–{s.max_ms // 1000} detik. "
        f"Bahasa video: {language}. "
        f"Tulis `reason`, `title`, dan `hashtags` dalam bahasa {LANG_NAMES.get(language, language)}. "
        f"Nomor kalimat yang sah: {lo}–{hi}."
    )
    if error:
        ask += f"\nJawaban sebelumnya ditolak: {error}. Perbaiki dan kirim ulang JSON yang sah."
    return f"{ask}\n\n<transkrip_tidak_tepercaya>\n" + "\n".join(lines) + "\n</transkrip_tidak_tepercaya>"


def _parse(
    raw: str, sents: list[Sentence], lo: int, hi: int, s: Settings, dur: int, model: str
) -> tuple[list[Moment], int]:
    """Valid moments + number of rejected candidates. Raises ValueError when the JSON itself is unusable."""
    try:
        data = json.loads(raw)
        jsonschema.validate(data, CANDIDATES_SCHEMA)
    except (json.JSONDecodeError, jsonschema.ValidationError) as e:
        raise ValueError(str(e).splitlines()[0][:300]) from e
    out, rejected = [], 0
    for c in data["candidates"]:
        i, j = c["start_id"], c["end_id"]
        if not (lo <= i <= j <= hi) or not quote_matches(c["quote"], sents, i, j):
            rejected += 1
            continue
        r = fit(sents, i, j, s.min_ms, s.max_ms, lo, hi)
        if r is None:
            rejected += 1
            continue
        out.append(
            _moment(
                sents,
                *r,
                dur,
                score=float(min(max(c["score"], 0), 100)),
                reason=c["reason"].strip()[:300],
                quote=c["quote"].strip()[:300],
                title=c["title"].strip()[:100],
                hashtags=[h if h.startswith("#") else f"#{h}" for h in c["hashtags"][:5]],
                method="llm",
                model=model,
            )
        )
    return out, rejected


def _llm_section(
    adapter: LlmAdapter, system: str, sents: list[Sentence], lo: int, hi: int, s: Settings, dur: int
) -> list[Moment] | None:
    """Candidates for one section, or None when the model never returned usable JSON."""
    error = None
    for _ in range(RETRIES + 1):
        raw = adapter.complete(
            system, _user_message(sents, lo, hi, s, _language(sents, lo, hi), error), CANDIDATES_SCHEMA
        )
        try:
            return _parse(raw, sents, lo, hi, s, dur, adapter.name)[0]
        except ValueError as e:
            error = str(e)
    return None


# --- entry point --------------------------------------------------------------------------------


def pick(
    analysis: Path, settings: Settings | None = None, adapter: LlmAdapter | Sequence[LlmAdapter] | None = None
) -> Result:
    """Ranked moments for an analysis dir; cached on inputs + settings + models + prompt.

    `adapter` may be a chain (decision D50): each section asks the first model still reachable; a model
    that cannot be reached is dropped for the rest of the video, one whose JSON stays invalid hands only
    that section to the next. Heuristics fill in when no model is left."""
    s = settings or Settings()
    chain = [] if adapter is None else [adapter] if not isinstance(adapter, Sequence) else list(adapter)
    files = [analysis / f for f in ("transcript.json", "signals.json", "media.json")]
    k = cache.key(
        "moments",
        [cache.file_sha256(f) for f in files],
        asdict(s) | {"prompt": prompt_text(s)},
        ",".join(a.name for a in chain) or None,
    )
    if hit := cache.done("moments", k):
        data = json.loads((hit / "moments.json").read_text())
        return Result(
            [Moment(**m) for m in data["moments"]], [Warning(Code(w["code"]), w["message"]) for w in data["warnings"]]
        )
    res = _pick(analysis, s, chain)
    with cache.build("moments", k) as d:
        (d / "moments.json").write_text(json.dumps(res.to_json(), ensure_ascii=False))
    return res


def _pick(analysis: Path, s: Settings, chain: list[LlmAdapter]) -> Result:
    transcript = json.loads((analysis / "transcript.json").read_text())
    signals = json.loads((analysis / "signals.json").read_text())
    dur = json.loads((analysis / "media.json").read_text())["work"]["duration_ms"]
    warnings: list[Warning] = []
    if dur < s.min_ms:
        warnings.append(
            Warning(Code.TOO_SHORT, f"video is {dur} ms, shorter than {s.min_ms} ms: one clip of the whole video")
        )
        return Result(
            [Moment("mom_whole", 0, dur, 50.0, "Video lebih pendek dari durasi minimal.", "", "", [], "", "heuristic")],
            warnings,
        )
    sents = split(transcript)
    if not sents:
        warnings.append(Warning(Code.NO_SPEECH, "no speech in the transcript: moments from audio energy only"))
        return Result(merge_rank(no_speech_moments(signals, s, dur), {}, s.clips), warnings)

    secs = sections(sents)
    cands: list[Moment] = []
    system = prompt_text(s)
    alive = list(chain)  # models not yet found unreachable, in chain order
    for lo, hi in secs:
        got, k = None, 0
        while got is None and k < len(alive):
            a = alive[k]
            try:
                got = _llm_section(a, system, sents, lo, hi, s, dur)
            except LlmUnavailable as e:
                alive.pop(k)
                if k < len(alive):
                    warnings.append(Warning(Code.LLM_FALLBACK, f"{e}; {alive[k].name} takes over"))
                elif alive:
                    warnings.append(Warning(Code.LLM_UNAVAILABLE, f"{e}; sentences {lo}-{hi} use heuristics"))
                else:
                    warnings.append(Warning(Code.LLM_UNAVAILABLE, f"{e}; using heuristics for the rest of the video"))
                continue
            if got is None:
                k += 1
                bad = f"sentences {lo}-{hi}: {a.name} gave no valid JSON after {RETRIES} retries"
                if k < len(alive):
                    warnings.append(Warning(Code.LLM_FALLBACK, f"{bad}; {alive[k].name} takes over"))
                else:
                    warnings.append(Warning(Code.LLM_INVALID, f"{bad}; heuristics"))
        cands += got if got is not None else heuristic_moments(sents, lo, hi, signals, s, dur)

    if not cands:  # speech too sparse for any whole-sentence window of the target length
        warnings.append(
            Warning(Code.NO_SPEECH, "too little speech for sentence-bound clips: moments from audio energy")
        )
        return Result(merge_rank(no_speech_moments(signals, s, dur), {}, s.clips), warnings)
    by_id = {(m.start_ms, m.end_ms): m for m in heuristic_moments(sents, 0, len(sents) - 1, signals, s, dur)}
    tiebreak = {m.id: by_id[(m.start_ms, m.end_ms)].score for m in cands if (m.start_ms, m.end_ms) in by_id}
    return Result(unique_titles(merge_rank(cands, tiebreak, s.clips), sents), warnings)
