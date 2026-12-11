# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

"""`naraclipper` command line. Exit codes: 0 ok, 1 usage or environment problem."""

import argparse
import re
import shutil
import subprocess
import sys

from naraclipper import __version__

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


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="naraclipper", description="Turn long videos into vertical clips.")
    parser.add_argument("--version", action="version", version=f"naraclipper {__version__}")
    sub = parser.add_subparsers(dest="command")
    sub.add_parser("doctor", help="check the local environment (FFmpeg, ...)")
    args = parser.parse_args(argv)
    if args.command == "doctor":
        return doctor()
    parser.print_help()
    return 1


if __name__ == "__main__":
    sys.exit(main())
