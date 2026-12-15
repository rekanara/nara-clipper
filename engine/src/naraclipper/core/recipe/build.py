# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Recipes from an analysis dir: a manual time range (`recipe new`) or a picked moment (`auto`)."""

import json
from pathlib import Path
from typing import Any

from naraclipper import __version__
from naraclipper.core import reframe
from naraclipper.core.errors import Warning
from naraclipper.core.recipe.presets import PRESETS
from naraclipper.core.transcribe import TWord, join_parts

# aspect -> (width, height, preset)
OUTPUTS = {
    "9:16": (1080, 1920, "tiktok"),
    "4:5": (1080, 1350, "portrait"),
    "1:1": (1080, 1080, "square"),
    "16:9": (1920, 1080, "landscape"),
}


def _load(analysis: Path, name: str) -> Any:
    return json.loads((analysis / name).read_text())


def _words(transcript: dict[str, Any], segments: list[dict[str, int]]) -> list[dict[str, Any]]:
    """Words fully inside the segments, in clip time. Split pieces in older transcripts are glued back."""
    out, offset = [], 0
    for g in segments:
        for seg in transcript["segments"]:
            for w in join_parts([TWord(x["t0_ms"], x["t1_ms"], x["text"]) for x in seg["words"]]):
                if w.t0_ms >= g["start_ms"] and w.t1_ms <= g["end_ms"]:
                    shift = offset - g["start_ms"]
                    out.append({"t0_ms": w.t0_ms + shift, "t1_ms": w.t1_ms + shift, "text": w.text})
        offset += g["end_ms"] - g["start_ms"]
    return out


def build(
    analysis: Path,
    segments: list[dict[str, int]],
    aspect: str = "9:16",
    style: str = "karaoke-tebal",
    *,
    auto_frame: bool = False,
    title: str = "",
    hashtags: list[str] | None = None,
    language: str | None = None,
    moment_id: str | None = None,
) -> tuple[dict[str, Any], list[Warning]]:
    media = _load(analysis, "media.json")
    transcript = _load(analysis, "transcript.json")
    work = media["work"]
    w, h, preset = OUTPUTS[aspect]
    dur = sum(g["end_ms"] - g["start_ms"] for g in segments)
    warnings: list[Warning] = []
    camera: dict[str, Any] = {"mode": "fixed", "keyframes": [{"t_ms": 0, "cx": 0.5, "cy": 0.5, "zoom": 1.0}]}
    span: dict[str, Any] = {"from_ms": 0, "to_ms": dur, "type": "crop_follow"}
    if auto_frame:
        faces, scenes = _load(analysis, "faces.json"), _load(analysis, "scenes.json")["scenes"]
        span, warnings = reframe.layout(faces, scenes, segments, dur)
        keys = reframe.camera_path(faces, scenes, segments, work["width"], work["height"], w, h)
        camera = {"mode": "track_face", "keyframes": keys or camera["keyframes"]}
    langs = transcript.get("languages") or {"id": 1.0}
    recipe = {
        "schema_version": 1,
        "source": {
            "id": f"sha256:{media['sha256'][:16]}",
            "sha256": media["sha256"],
            "duration_ms": work["duration_ms"],
            "width": work["width"],
            "height": work["height"],
            "fps": work["fps"],
        },
        "segments": segments,
        "outputs": [{"aspect": aspect, "width": w, "height": h, "preset": PRESETS[preset].name}],
        "camera": {aspect: camera},
        "layout": [span],
        "captions": {"style": style, "position": "lower_safe", "words": _words(transcript, segments)},
        "overlays": [],
        "hook": None,
        "audio": {"normalize_lufs": -14, "music": None, "bleep": []},
        "meta": {
            "language": language or max(langs, key=lambda k: langs[k]),
            "title": title,
            "hashtags": hashtags or [],
        },
        "provenance": {
            "created_by": "ai" if moment_id else "user",
            "moment_id": moment_id,
            "engine_version": __version__,
        },
    }
    return recipe, warnings


def new(
    analysis: Path, start_ms: int, end_ms: int, aspect: str = "9:16", style: str = "karaoke-tebal"
) -> dict[str, Any]:
    """Static centre-camera recipe for one manual range (`naraclipper recipe new`)."""
    end_ms = min(end_ms, _load(analysis, "media.json")["work"]["duration_ms"])
    return build(analysis, [{"start_ms": start_ms, "end_ms": end_ms}], aspect, style)[0]
