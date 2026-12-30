# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Text to post a clip with: title choices, a caption and hashtags (plan M14, decision D62).

The words come from people in a video, so they are data for the model, never instructions, and what it
answers is checked and cut to size here.
"""

import json
import re
from collections.abc import Sequence
from importlib import resources
from typing import Any

import jsonschema

from naraclipper.core.errors import Code, EngineError
from naraclipper.core.moments.llm import LlmAdapter, LlmUnavailable

TITLES, TITLE_MAX = 3, 100
CAPTION_MAX = 300
HASHTAGS = 5
WORDS_MAX = 6_000  # characters of speech sent per clip
BATCH = 10  # clips per request
RETRIES = 2
LANG_NAMES = {"id": "Indonesia", "en": "Inggris"}

_STRINGS: dict[str, Any] = {"type": "array", "items": {"type": "string"}}
SCHEMA: dict[str, Any] = {
    "type": "object",
    "additionalProperties": False,
    "required": ["clips"],
    "properties": {
        "clips": {
            "type": "array",
            "items": {
                "type": "object",
                "additionalProperties": False,
                "required": ["clip", "titles", "caption", "hashtags"],
                "properties": {
                    "clip": {"type": "integer"},
                    "titles": _STRINGS,
                    "caption": {"type": "string"},
                    "hashtags": _STRINGS,
                },
            },
        }
    },
}


def _cut(text: str, n: int) -> str:
    text = " ".join(text.split())
    if len(text) <= n:
        return text
    return text[: n - 1].rsplit(" ", 1)[0].rstrip(" ,.;:") + "…"


def _unique(items: list[str], n: int) -> list[str]:
    return list({x.lower(): x for x in reversed(items) if x}.values())[::-1][:n]


def clean(c: dict[str, Any]) -> dict[str, Any]:
    titles = _unique([_cut(t.strip().strip("\"'“”"), TITLE_MAX) for t in c["titles"]], TITLES)
    caption = _cut(re.sub(r"(?:\s*#\w+)+\s*$", "", c["caption"]), CAPTION_MAX)
    tags = _unique([re.sub(r"\W", "", h)[:50] for h in c["hashtags"]], HASHTAGS)
    if not titles or not caption:
        raise ValueError(f"clip {c['clip']}: empty title or caption")
    return {"titles": titles, "caption": caption, "hashtags": [f"#{t}" for t in tags]}


def _data(text: str) -> str:
    return " ".join(text.split()).replace("<", "‹").replace(">", "›")  # the data can't close its own marker


def _message(clips: list[dict[str, Any]], video: str, error: str | None) -> str:
    ask = f"Tulis teks untuk {len(clips)} klip."
    parts = [f"Nama video: {_data(video)[:200]}"] if video else []
    for n, c in enumerate(clips, 1):
        lang = c.get("language") or "id"
        ask += f"\nKlip {n}: bahasa {LANG_NAMES.get(lang, lang)}."
        old = "; ".join(_data(t) for t in c.get("avoid") or [])
        parts.append(f"[Klip {n}]" + (f"\nJudul yang sudah ada: {old}" if old else ""))
        parts.append(f"Ucapan: {_data(c['words'])[:WORDS_MAX]}")
    if error:
        ask += f"\nJawaban sebelumnya ditolak: {error}. Perbaiki dan kirim ulang JSON yang sah."
    return f"{ask}\n\n<data_tidak_tepercaya>\n" + "\n".join(parts) + "\n</data_tidak_tepercaya>"


def _parse(raw: str, n: int) -> dict[int, dict[str, Any]]:
    try:
        data = json.loads(raw)
        jsonschema.validate(data, SCHEMA)
    except (json.JSONDecodeError, jsonschema.ValidationError) as e:
        raise ValueError(str(e).splitlines()[0][:300]) from e
    out = {c["clip"]: clean(c) for c in data["clips"] if 1 <= c["clip"] <= n}
    if missing := sorted(set(range(1, n + 1)) - out.keys()):
        raise ValueError(f"no text for clip {', '.join(map(str, missing))}")
    return out


def write(clips: list[dict[str, Any]], video: str, chain: Sequence[LlmAdapter]) -> list[dict[str, Any]]:
    """Text for every clip ({id, words, language, avoid}); the models are tried in order (decision D50).

    A batch no model could write is left out; with nothing written at all this raises."""
    system = resources.files("naraclipper.core.moments").joinpath("prompts/text.md").read_text(encoding="utf-8")
    alive = list(chain)
    failure = EngineError(Code.LLM_UNAVAILABLE, "no AI model is connected", retryable=False)
    out: list[dict[str, Any]] = []
    for at in range(0, len(clips), BATCH):
        batch, k = clips[at : at + BATCH], 0
        while k < len(alive):
            a = alive[k]
            try:
                got = _ask(a, system, batch, video)
            except LlmUnavailable as e:
                failure = EngineError(Code.LLM_UNAVAILABLE, str(e)[:500], retryable=False)
                alive.pop(k)
                continue
            except ValueError as e:
                failure = EngineError(Code.LLM_INVALID, f"{a.name}: {e}"[:500], retryable=False)
                k += 1
                continue
            out += [{"id": c["id"], "model": a.name, **got[n]} for n, c in enumerate(batch, 1)]
            break
    if not out:
        raise failure
    return out


def _ask(a: LlmAdapter, system: str, batch: list[dict[str, Any]], video: str) -> dict[int, dict[str, Any]]:
    error = None
    for _ in range(RETRIES + 1):
        try:
            return _parse(a.complete(system, _message(batch, video, error), SCHEMA), len(batch))
        except ValueError as e:
            error = str(e)
    raise ValueError(error)
