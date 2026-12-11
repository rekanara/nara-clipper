# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

"""Recipe from an analysis dir + one time range (M2): static centre camera until M3 picks moments/faces."""

import json
from pathlib import Path
from typing import Any

from naraclipper import __version__
from naraclipper.core.recipe.presets import PRESETS

# aspect -> (width, height, preset)
OUTPUTS = {"9:16": (1080, 1920, "tiktok"), "1:1": (1080, 1080, "square"), "16:9": (1920, 1080, "landscape")}


def new(
    analysis: Path, start_ms: int, end_ms: int, aspect: str = "9:16", style: str = "karaoke-tebal"
) -> dict[str, Any]:
    media = json.loads((analysis / "media.json").read_text())
    transcript = json.loads((analysis / "transcript.json").read_text())
    work = media["work"]
    end_ms = min(end_ms, work["duration_ms"])
    w, h, preset = OUTPUTS[aspect]
    words = [
        {"t0_ms": wd["t0_ms"] - start_ms, "t1_ms": wd["t1_ms"] - start_ms, "text": wd["text"]}
        for seg in transcript["segments"]
        for wd in seg["words"]
        if wd["t0_ms"] >= start_ms and wd["t1_ms"] <= end_ms
    ]
    langs = transcript.get("languages") or {"id": 1.0}
    dur = end_ms - start_ms
    return {
        "schema_version": 1,
        "source": {
            "id": f"sha256:{media['sha256'][:16]}",
            "sha256": media["sha256"],
            "duration_ms": work["duration_ms"],
            "width": work["width"],
            "height": work["height"],
            "fps": work["fps"],
        },
        "segments": [{"start_ms": start_ms, "end_ms": end_ms}],
        "outputs": [{"aspect": aspect, "width": w, "height": h, "preset": PRESETS[preset].name}],
        "camera": {aspect: {"mode": "fixed", "keyframes": [{"t_ms": 0, "cx": 0.5, "cy": 0.5, "zoom": 1.0}]}},
        "layout": [{"from_ms": 0, "to_ms": dur, "type": "crop_follow"}],
        "captions": {"style": style, "position": "lower_safe", "words": words},
        "overlays": [],
        "hook": None,
        "audio": {"normalize_lufs": -14, "music": None, "bleep": []},
        "meta": {"language": max(langs, key=lambda k: langs[k]), "title": ""},
        "provenance": {"created_by": "user", "moment_id": None, "engine_version": __version__},
    }
