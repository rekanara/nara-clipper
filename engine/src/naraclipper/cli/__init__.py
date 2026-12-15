# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""`naraclipper` command line.

Exit codes (PRD 6.5): 0 ok, 1 usage or environment problem, 2 ok with warnings, >= 10 per engine error code.
"""

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path
from typing import TYPE_CHECKING

from naraclipper import __version__
from naraclipper.core.errors import EngineError, ExitCode, exit_code

if TYPE_CHECKING:
    from naraclipper.core.moments.llm import LlmAdapter


def ffmpeg_major() -> int | None:
    """Major version of the ffmpeg on PATH, or None when missing or unreadable."""
    exe = shutil.which("ffmpeg")
    if exe is None:
        return None
    out = subprocess.run([exe, "-version"], capture_output=True, text=True, check=False).stdout
    m = re.match(r"ffmpeg version n?(\d+)", out)
    return int(m.group(1)) if m else None


def doctor(args: argparse.Namespace) -> int:
    from naraclipper.cli import checks

    return checks.run(ffmpeg_major(), args.server, args.llm or os.environ.get("NARACLIPPER_LLM"))


def analyze(args: argparse.Namespace) -> int:
    from naraclipper.core.analyze import Options, run

    try:
        res = run(args.source, args.out, Options(language=args.language, whisper_model=args.model))
    except EngineError as e:
        print(json.dumps({"ok": False, "code": e.code, "message": e.message}) if args.json else f"error: {e}")
        return exit_code(e.code)
    warnings = [w.to_json() for w in res.warnings]
    if args.json:
        print(json.dumps({"ok": True, "out": str(res.out_dir), "warnings": warnings}))
    else:
        print(f"analysis written to {res.out_dir}")
        for w in warnings:
            print(f"warning {w['code']}: {w['message']}")
    return ExitCode.WARNINGS if warnings else ExitCode.OK


def recipe_new(args: argparse.Namespace) -> int:
    from naraclipper.core.recipe import RecipeInvalid, load
    from naraclipper.core.recipe.build import new

    r = new(args.analysis, round(args.start * 1000), round(args.end * 1000), args.aspect, args.style)
    try:
        load(r)
    except RecipeInvalid as e:
        print(f"error: RECIPE_INVALID {e}")
        return 1
    args.out.write_text(json.dumps(r, ensure_ascii=False, indent=1) + "\n")
    print(f"recipe written to {args.out}")
    return 0


def render(args: argparse.Namespace) -> int:
    from naraclipper.core.recipe import RecipeInvalid
    from naraclipper.core.render import render as run

    try:
        res = run(json.loads(args.recipe.read_text()), args.source, args.out, args.aspect, args.encoder)
    except RecipeInvalid as e:
        print(f"error: RECIPE_INVALID {e}")
        return 1
    except EngineError as e:
        print(f"error: {e}")
        return exit_code(e.code)
    print(f"{res.video} + {res.srt.name} ({res.encoder}{', cached' if res.cached else ''})")
    return 0


def _llm(spec: str | None) -> "list[LlmAdapter] | None":
    """A comma-separated chain, tried in order (decision D50); none configured: offline heuristics (M3 A2)."""
    from naraclipper.core.moments.llm import from_spec

    spec = spec or os.environ.get("NARACLIPPER_LLM")
    return [from_spec(s.strip()) for s in spec.split(",") if s.strip()] if spec else None


def moments(args: argparse.Namespace) -> int:
    from naraclipper.core.moments import Settings, pick

    res = pick(
        args.analysis, Settings(args.clips, round(args.min * 1000), round(args.max * 1000), args.prompt), _llm(args.llm)
    )
    args.out.write_text(json.dumps(res.to_json(), ensure_ascii=False, indent=1) + "\n")
    for i, m in enumerate(res.moments, 1):
        print(f"{i:2}. {m.start_ms / 1000:8.1f}-{m.end_ms / 1000:8.1f}s  {m.score:5.1f}  [{m.method}] {m.title}")
    for w in res.warnings:
        print(f"warning {w.code}: {w.message}")
    return ExitCode.WARNINGS if res.warnings else ExitCode.OK


def auto(args: argparse.Namespace) -> int:
    from naraclipper.core.auto import Options, run

    opts = Options(
        clips=args.clips,
        min_ms=round(args.min * 1000),
        max_ms=round(args.max * 1000),
        aspect=args.aspect,
        style=args.style,
        layout=args.layout,
        language=args.language,
        whisper_model=args.model,
        llm=_llm(args.llm),
        prompt=args.prompt,
        encoder=args.encoder,
    )
    try:
        res = run(args.source, args.out, opts)
    except EngineError as e:
        print(json.dumps({"ok": False, "code": e.code, "message": e.message}) if args.json else f"error: {e}")
        return exit_code(e.code)
    if args.json:
        print(json.dumps(res.to_json(), ensure_ascii=False))
    else:
        for c in res.clips:
            where = c.video if c.status == "READY" else f"{c.code}: {c.message}"
            print(f"{c.rank:2}. {c.score:5.1f} {c.start_ms / 1000:8.1f}s {c.status:6} {c.title}  -> {where}")
        for w in res.warnings:
            print(f"warning {w.code}: {w.message}")
        print(f"result: {args.out / 'result.json'}")
    ready = [c for c in res.clips if c.status == "READY"]
    if res.clips and not ready:
        return 1
    return ExitCode.WARNINGS if res.warnings or len(ready) < len(res.clips) else ExitCode.OK


def worker(args: argparse.Namespace) -> int:
    from naraclipper.worker.loop import main as run

    token = args.token or os.environ.get("NARACLIPPER_WORKER_TOKEN")
    server = args.server or os.environ.get("NARACLIPPER_SERVER")
    if not token or not server:
        print("error: --server and --token (or NARACLIPPER_SERVER / NARACLIPPER_WORKER_TOKEN) are required")
        return 1
    return run(server, token, args.kinds, args.health_addr, args.grace)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="naraclipper", description="Turn long videos into vertical clips.")
    parser.add_argument("--version", action="version", version=f"naraclipper {__version__}")
    sub = parser.add_subparsers(dest="command")
    dr = sub.add_parser("doctor", help="check this machine: FFmpeg, encoders, GPU, models, disk, LLM, server")
    dr.add_argument("--server", help="also check this Nara Clipper API URL, e.g. https://clips.example.com")
    dr.add_argument("--llm", help="LLM spec to check credentials for (default: NARACLIPPER_LLM)")
    an = sub.add_parser("analyze", help="analyze a video once: transcript, scenes, faces, signals")
    an.add_argument("source", type=Path)
    an.add_argument("--out", type=Path, required=True, help="output directory")
    an.add_argument("--language", help="force one language (ISO 639-1); default: detect per segment")
    an.add_argument("--model", help="whisper model (tiny, small, large-v3-turbo, ...); default by device")
    an.add_argument("--json", action="store_true", help="print a JSON summary instead of text")
    rc = sub.add_parser("recipe", help="clip recipes").add_subparsers(dest="recipe_command", required=True)
    rn = rc.add_parser("new", help="recipe from an analysis dir and a time range (seconds)")
    rn.add_argument("analysis", type=Path)
    rn.add_argument("--start", type=float, required=True)
    rn.add_argument("--end", type=float, required=True)
    rn.add_argument("--aspect", default="9:16", choices=["9:16", "4:5", "1:1", "16:9"])
    rn.add_argument("--style", default="karaoke-tebal", help="karaoke-tebal | bersih | kotak")
    rn.add_argument("--out", type=Path, required=True)
    rd = sub.add_parser("render", help="render a recipe to MP4 + SRT")
    rd.add_argument("recipe", type=Path)
    rd.add_argument("--source", type=Path, required=True, help="working copy (work.mp4 from analyze)")
    rd.add_argument("--out", type=Path, required=True)
    rd.add_argument("--aspect", help="which output of the recipe; default: the first")
    rd.add_argument("--encoder", help="force an encoder (libx264, h264_videotoolbox, ...)")
    mo = sub.add_parser("moments", help="ranked moments from an analysis dir")
    mo.add_argument("analysis", type=Path)
    mo.add_argument("--out", type=Path, required=True)
    au = sub.add_parser("auto", help="one command: video -> folder of clips")
    au.add_argument("source", type=Path)
    au.add_argument("--out", type=Path, required=True)
    au.add_argument("--aspect", default="9:16", choices=["9:16", "4:5", "1:1", "16:9"])
    au.add_argument("--style", default="karaoke-tebal", help="karaoke-tebal | bersih | kotak")
    au.add_argument(
        "--layout",
        default="auto",
        choices=["auto", "speaker", "stack", "full"],
        help="auto: follow the speaker, stack back-and-forth; speaker; stack: two faces top/bottom; full",
    )
    au.add_argument("--language", help="force one language (ISO 639-1)")
    au.add_argument("--model", help="whisper model")
    au.add_argument("--encoder", help="force an encoder")
    au.add_argument("--json", action="store_true")
    for p in (mo, au):
        p.add_argument("--clips", type=int, default=10)
        p.add_argument("--min", type=float, default=30, help="min clip seconds")
        p.add_argument("--max", type=float, default=60, help="max clip seconds")
        p.add_argument(
            "--llm",
            help="claude[:model[@url]] | openai:model[@url]; comma-separated = fallback chain; default: heuristics",
        )
        p.add_argument("--prompt", type=Path, help="replace the built-in moment prompt")
    wk = sub.add_parser("worker", help="pull jobs from a Nara Clipper server (outbound HTTPS only)")
    wk.add_argument("--server", help="server URL (default: NARACLIPPER_SERVER)")
    wk.add_argument("--token", help="worker token ncw_... (default: NARACLIPPER_WORKER_TOKEN)")
    wk.add_argument("--kinds", nargs="+", help="only these job kinds (default: all)")
    wk.add_argument("--health-addr", help="serve GET /health here, e.g. 127.0.0.1:8090")
    wk.add_argument("--grace", type=float, default=120, help="seconds a running job may finish after SIGTERM")
    args = parser.parse_args(argv)
    if args.command == "doctor":
        return doctor(args)
    if args.command == "analyze":
        return analyze(args)
    if args.command == "recipe":
        return recipe_new(args)
    if args.command == "render":
        return render(args)
    if args.command == "moments":
        return moments(args)
    if args.command == "auto":
        return auto(args)
    if args.command == "worker":
        return worker(args)
    parser.print_help()
    return 1


if __name__ == "__main__":
    sys.exit(main())
