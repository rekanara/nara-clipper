# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

"""`naraclipper` command line.

Exit codes (PRD 6.5): 0 ok, 1 usage or environment problem, 2 ok with warnings, >= 10 per engine error code.
"""

import argparse
import json
import re
import shutil
import subprocess
import sys
from pathlib import Path

from naraclipper import __version__
from naraclipper.core.errors import EngineError, ExitCode, exit_code

MIN_FFMPEG = 6


def ffmpeg_major() -> int | None:
    """Major version of the ffmpeg on PATH, or None when missing or unreadable."""
    exe = shutil.which("ffmpeg")
    if exe is None:
        return None
    out = subprocess.run([exe, "-version"], capture_output=True, text=True, check=False).stdout
    m = re.match(r"ffmpeg version n?(\d+)", out)
    return int(m.group(1)) if m else None


def doctor() -> int:
    major = ffmpeg_major()
    if major is None:
        print("ffmpeg: not found. Install FFmpeg >= 6 (https://ffmpeg.org/download.html) and put it on PATH.")
        return 1
    if major < MIN_FFMPEG:
        print(f"ffmpeg: version {major} found, need >= {MIN_FFMPEG}. Upgrade FFmpeg.")
        return 1
    print(f"ffmpeg: ok (version {major})")
    return 0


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


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="naraclipper", description="Turn long videos into vertical clips.")
    parser.add_argument("--version", action="version", version=f"naraclipper {__version__}")
    sub = parser.add_subparsers(dest="command")
    sub.add_parser("doctor", help="check the local environment (FFmpeg, ...)")
    an = sub.add_parser("analyze", help="analyze a video once: transcript, scenes, faces, signals")
    an.add_argument("source", type=Path)
    an.add_argument("--out", type=Path, required=True, help="output directory")
    an.add_argument("--language", help="force one language (ISO 639-1); default: detect per segment")
    an.add_argument("--model", help="whisper model (tiny, small, large-v3-turbo, ...); default by device")
    an.add_argument("--json", action="store_true", help="print a JSON summary instead of text")
    args = parser.parse_args(argv)
    if args.command == "doctor":
        return doctor()
    if args.command == "analyze":
        return analyze(args)
    parser.print_help()
    return 1


if __name__ == "__main__":
    sys.exit(main())
