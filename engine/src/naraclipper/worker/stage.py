# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""One job's work, run in its own process group so a cancel can kill it (and its FFmpeg) at once.

`python -m naraclipper.worker.stage WORKDIR` reads WORKDIR/job.json ({kind, params}), takes inputs from
WORKDIR/in, writes outputs to WORKDIR/out, and the outcome to WORKDIR/result.json:
{"result": {...}} or {"error": {"code", "message", "retryable"}}. No network except yt-dlp's download.
"""

import contextlib
import json
import shutil
import sys
from collections.abc import Callable
from pathlib import Path
from typing import Any

from naraclipper.core import cache, progress
from naraclipper.core.errors import Code, EngineError, Warning

KINDS = [
    "source.download",
    "media.prepare",
    "analysis.transcribe",
    "analysis.vision",
    "analysis.align",
    "moments.suggest",
    "render.final",
    "bundle.zip",
    "llm.ping",
    "recipe.refit",
    "llm.write",
]
FATAL = {Code.MEDIA_UNSUPPORTED, Code.TOO_SHORT}  # retrying cannot help (PRD 6.4)


def _ws(warnings: list[Warning]) -> list[dict[str, Any]]:
    return [w.to_json() for w in warnings]


def download(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core.sources import YtDlp

    d = YtDlp().fetch(p["url"], i.parent / "dl", int(p["max_duration_s"]), int(p["max_bytes"]))
    shutil.move(d.path, o / "source")
    size = (o / "source").stat().st_size
    sha = cache.file_sha256(o / "source")
    return {"sha256": sha, "size_bytes": size, "duration_ms": d.duration_ms, "filename": d.filename, "title": d.title}


def prepare(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import analyze

    opts = analyze.Options(chunk_ms=int(p.get("chunk_ms", 600_000)), overlap_ms=int(p.get("overlap_ms", 5_000)))
    chunks, dur, ws = analyze.prepare(i / "source", o, opts)
    spans = [list(c) for c in chunks]
    return {"chunks": len(chunks), "spans": spans, "duration_ms": dur, "warnings": _ws(ws)}


def transcribe(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import analyze

    n = int(p["index"])
    model = analyze.transcribe_chunk(i / f"audio-{n:03}.npy", o / f"segments-{n:03}.json", p.get("model"),
                                     p.get("language"))  # fmt: skip
    return {"model": model}


def vision(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import analyze

    ws = analyze.vision(i / "work.mp4", i / "media.json", o, float(p.get("scene_threshold", 10.0)))
    return {"warnings": _ws(ws)}


def align(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import analyze

    model = p.get("model")
    if not model:
        from naraclipper.core.transcribe.adapters import default_model

        model = default_model()[0]
    segs = sorted(i.glob("segments-*.json"))
    language, ws = analyze.align(i / "chunks.json", segs, o / "transcript.json", model)
    return {"language": language, "warnings": _ws(ws)}


def llm(spec: dict[str, Any]) -> Any:
    from naraclipper.core.moments.llm import CLAUDE_MODEL, OLLAMA_URL, Claude, OpenAICompatible

    if spec.get("protocol") == "openai":
        return OpenAICompatible(spec["model"], spec.get("base_url") or OLLAMA_URL, spec.get("api_key"))
    return Claude(spec.get("model") or CLAUDE_MODEL, spec.get("base_url"), api_key=spec.get("api_key"))


def _ping(p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core.moments.llm import ping

    return ping(llm(p["llm"]))


def write(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    """Titles, caption and hashtags to post the clips with (plan M14)."""
    from naraclipper.core.moments.texts import write as run

    return {"clips": run(p["clips"], p.get("video") or "", [llm(x) for x in p.get("llms") or []])}


def _kept(c: dict[str, Any], language: str) -> Any:
    from naraclipper.core import moments

    start, end = int(c["start_ms"]), int(c["end_ms"])
    return moments.Moment(
        id=f"m-{start}-{end}", start_ms=start, end_ms=end, score=float(c.get("score", 0)), reason=c.get("reason", ""),
        quote="", title=c.get("title", ""), hashtags=list(c.get("hashtags") or []), language=language,
        method=c.get("method", "heuristic"), model=c.get("model"),
    )  # fmt: skip


def suggest(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import moments
    from naraclipper.core.moments import hook, sentences
    from naraclipper.core.recipe.build import build
    from naraclipper.core.tighten import tighten

    settings = moments.Settings(int(p.get("clips", 10)), int(p.get("min_ms", 30_000)), int(p.get("max_ms", 60_000)))
    if p.get("candidates"):  # rerun with only a new aspect or style: keep the moments (decision M6 A7)
        picked = moments.Result([_kept(c, p.get("language") or "") for c in p["candidates"]])
    else:
        # The model chain in order (decision D50); none = offline heuristics (decision M3 A2).
        picked = moments.pick(i, settings, [llm(x) for x in p.get("llms") or []])
    transcript, signals = (json.loads((i / f).read_text()) for f in ("transcript.json", "signals.json"))
    sents = sentences.split(transcript)
    given = {(int(c["start_ms"]), int(c["end_ms"])): c.get("hook") for c in p.get("candidates") or []}
    clips = []
    for rank, m in enumerate(picked.moments, 1):
        recipe, warns = build(
            i,
            [{"start_ms": m.start_ms, "end_ms": m.end_ms}],
            p.get("aspect", "9:16"),
            p.get("style", "karaoke-tebal"),
            auto_frame=True,
            title=m.title,
            hashtags=m.hashtags,
            language=m.language or p.get("language") or None,
            moment_id=m.id,
            layout=p.get("layout") or "auto",
        )
        opening = given.get((m.start_ms, m.end_ms)) or hook.suggest(sents, m.start_ms, m.end_ms, m.quote)
        if p.get("hook") and opening:
            recipe["hook"] = {k: opening[k] for k in ("start_ms", "end_ms")}
        if p.get("tighten"):
            recipe = tighten(recipe, transcript, signals, settings.min_ms)
        clips.append(
            {"rank": rank, "start_ms": m.start_ms, "end_ms": m.end_ms, "score": m.score, "title": m.title,
             "reason": m.reason, "hashtags": m.hashtags, "method": m.method, "model": m.model, "recipe": recipe,
             "hook": opening, "warnings": _ws(warns)}
        )  # fmt: skip
    return {"clips": clips, "warnings": _ws(picked.warnings)}


def render(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    from naraclipper.core import media
    from naraclipper.core.render import render as run

    marks = {f.name.removeprefix("watermark-"): f for f in i.glob("watermark-*")}
    r = run(p["recipe"], i / "work.mp4", o / "clip.mp4", encoder=p.get("encoder"), assets=marks)
    if r.video != o / "clip.mp4":
        shutil.move(r.video, o / "clip.mp4")
    if r.srt != o / "clip.srt":
        shutil.move(r.srt, o / "clip.srt")
    dur = media.probe(o / "clip.mp4").duration_ms
    return {"duration_ms": dur, "size_bytes": (o / "clip.mp4").stat().st_size, "warnings": _ws(r.warnings)}


def refit(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    """Editor save with changed segments (plan M11 A5): camera, layout and words for the new parts."""
    from naraclipper.core.recipe.refit import refit as run

    recipe, warns = run(i, p["recipe"], p["base"], p.get("layout") or "auto")
    return {"recipe": recipe, "warnings": _ws(warns)}


def bundle(i: Path, o: Path, p: dict[str, Any]) -> dict[str, Any]:
    """ZIP of every ready clip: MP4 + SRT from the inputs, recipe JSON from the params (PRD 6.5)."""
    import zipfile

    recipes: dict[str, Any] = p.get("recipes") or {}
    names = sorted(f.name for f in i.iterdir() if f.suffix in (".mp4", ".srt"))
    if not names:
        raise EngineError(Code.RENDER_FAILED, "no clips to bundle", retryable=False)
    with zipfile.ZipFile(o / "bundle.zip", "w") as z:
        for n in names:  # video is already compressed
            z.write(i / n, n, compress_type=zipfile.ZIP_STORED)
        for n, r in sorted(recipes.items()):
            z.writestr(Path(n).name, json.dumps(r, ensure_ascii=False, indent=2), compress_type=zipfile.ZIP_DEFLATED)
    return {"files": len(names) + len(recipes), "size_bytes": (o / "bundle.zip").stat().st_size}


HANDLERS: dict[str, Callable[[Path, Path, dict[str, Any]], dict[str, Any]]] = {
    "source.download": download,
    "media.prepare": prepare,
    "analysis.transcribe": transcribe,
    "analysis.vision": vision,
    "analysis.align": align,
    "moments.suggest": suggest,
    "render.final": render,
    "bundle.zip": bundle,
    "llm.ping": lambda i, o, p: _ping(p),
    "recipe.refit": refit,
    "llm.write": write,
}


def run(workdir: Path) -> dict[str, Any]:
    from naraclipper.core.recipe import RecipeInvalid

    job = json.loads((workdir / "job.json").read_text())
    i, o = workdir / "in", workdir / "out"
    o.mkdir(parents=True, exist_ok=True)
    try:
        return {"result": HANDLERS[job["kind"]](i, o, job.get("params") or {})}
    except EngineError as e:
        retry = e.retryable and e.code not in FATAL
        return {"error": {"code": str(e.code), "message": e.message, "retryable": retry}}
    except RecipeInvalid as e:
        return {"error": {"code": "RECIPE_INVALID", "message": str(e)[:500], "retryable": False}}
    except Exception as e:  # noqa: BLE001 - every failure must reach the server as a job error
        return {"error": {"code": "INTERNAL", "message": f"{type(e).__name__}: {e}"[:500], "retryable": True}}


def _write_progress(path: Path, done: float) -> None:
    with contextlib.suppress(OSError):  # Windows: the worker may be reading it
        path.write_text(f"{done:.4f}")


def main() -> None:
    workdir = Path(sys.argv[1])
    progress.listen(lambda x: _write_progress(workdir / "progress", x))
    cache._limit_memory()  # noqa: SLF001 - same limits as the CLI's isolated stages
    (workdir / "result.json").write_text(json.dumps(run(workdir), ensure_ascii=False))


if __name__ == "__main__":
    main()
