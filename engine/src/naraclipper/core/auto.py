# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""`naraclipper auto`: video -> analysis -> moments -> recipes -> rendered clips (PRD 4.0, decision M3 A9).

A clip that fails does not stop the others; each failed clip keeps its recipe and error code so it
can be rendered again on its own. Every stage is cached, so a rerun with other settings only redoes
what changed.
"""

import json
from collections.abc import Sequence
from dataclasses import asdict, dataclass, field
from pathlib import Path
from typing import Any

from naraclipper.core import analyze, moments, render
from naraclipper.core.errors import EngineError, Warning
from naraclipper.core.moments.llm import LlmAdapter
from naraclipper.core.recipe import RecipeInvalid, load
from naraclipper.core.recipe.build import build


@dataclass
class Options:
    clips: int = 10
    min_ms: int = 30_000
    max_ms: int = 60_000
    aspect: str = "9:16"
    style: str = "karaoke-tebal"
    layout: str = "auto"  # auto | speaker | stack | full (plan M8 A3)
    language: str | None = None
    whisper_model: str | None = None
    llm: LlmAdapter | Sequence[LlmAdapter] | None = None  # a list is a fallback chain (decision D50)
    prompt: Path | None = None
    encoder: str | None = None


@dataclass
class Clip:
    rank: int
    status: str  # READY | FAILED
    start_ms: int
    end_ms: int
    score: float
    title: str
    reason: str
    hashtags: list[str]
    method: str
    recipe: str
    video: str | None = None
    srt: str | None = None
    code: str | None = None
    message: str | None = None
    warnings: list[dict[str, Any]] = field(default_factory=list)


@dataclass
class Result:
    out_dir: Path
    clips: list[Clip]
    warnings: list[Warning]

    def to_json(self) -> dict[str, Any]:
        return {"clips": [asdict(c) for c in self.clips], "warnings": [w.to_json() for w in self.warnings]}


def run(video: Path, out_dir: Path, opts: Options | None = None) -> Result:
    o = opts or Options()
    out_dir.mkdir(parents=True, exist_ok=True)
    analysis = out_dir / "analysis"
    an = analyze.run(video, analysis, analyze.Options(language=o.language, whisper_model=o.whisper_model))
    picked = moments.pick(analysis, moments.Settings(o.clips, o.min_ms, o.max_ms, o.prompt), o.llm)
    clips = [_clip(analysis, out_dir, n, m, o) for n, m in enumerate(picked.moments, 1)]
    warnings = list({w.code: w for w in reversed([*an.warnings, *picked.warnings])}.values())[::-1]  # one per code
    res = Result(out_dir, clips, warnings)
    (out_dir / "result.json").write_text(json.dumps(res.to_json(), ensure_ascii=False, indent=1) + "\n")
    return res


def _clip(analysis: Path, out_dir: Path, n: int, m: moments.Moment, o: Options) -> Clip:
    stem = out_dir / f"clip-{n:02}"
    recipe, warns = build(
        analysis,
        [{"start_ms": m.start_ms, "end_ms": m.end_ms}],
        o.aspect,
        o.style,
        auto_frame=True,
        title=m.title,
        hashtags=m.hashtags,
        language=m.language or None,
        moment_id=m.id,
        layout=o.layout,
    )
    stem.with_suffix(".json").write_text(json.dumps(recipe, ensure_ascii=False, indent=1) + "\n")
    clip = Clip(
        n, "FAILED", m.start_ms, m.end_ms, m.score, m.title, m.reason, m.hashtags, m.method,
        stem.with_suffix(".json").name, warnings=[w.to_json() for w in warns],
    )  # fmt: skip
    try:
        load(recipe)
        r = render.render(recipe, analysis / "work.mp4", stem.with_suffix(".mp4"), encoder=o.encoder)
    except RecipeInvalid as e:
        clip.code, clip.message = "RECIPE_INVALID", str(e)
        return clip
    except EngineError as e:
        clip.code, clip.message = str(e.code), e.message
        return clip
    clip.status, clip.video, clip.srt = "READY", r.video.name, r.srt.name
    return clip
