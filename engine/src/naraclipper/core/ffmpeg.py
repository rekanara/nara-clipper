# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Safe FFmpeg/ffprobe invocation for untrusted input (PRD 6.4 "Keamanan berkas tidak tepercaya").

Input format comes from magic bytes, never the file name; only file and pipe protocols are allowed,
so playlists, concat lists, and network URLs inside a file cannot make FFmpeg open anything else.
"""

import json
import re
import shutil
import subprocess
import tempfile
import threading
import time
from collections.abc import Iterator
from functools import cache
from pathlib import Path
from typing import Any

from naraclipper.core import progress
from naraclipper.core.errors import Code, EngineError

SAFE = ["-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe"]


def sniff(path: Path) -> str:
    """FFmpeg demuxer name for the container, judged by its first bytes."""
    with path.open("rb") as f:
        head = f.read(189)
    if head[4:8] == b"ftyp" or head[4:8] in (b"moov", b"mdat", b"free", b"wide"):
        return "mov"
    if head.startswith(b"\x1a\x45\xdf\xa3"):
        return "matroska"
    if head.startswith(b"RIFF") and head[8:12] == b"AVI ":
        return "avi"
    if head.startswith(b"RIFF") and head[8:12] == b"WAVE":
        return "wav"
    if head.startswith(b"FLV"):
        return "flv"
    if head.startswith(b"OggS"):
        return "ogg"
    if head.startswith(b"ID3") or head[:2] in (b"\xff\xfb", b"\xff\xf3", b"\xff\xf2"):
        return "mp3"
    if len(head) == 189 and head[0] == 0x47 and head[188] == 0x47:
        return "mpegts"
    raise EngineError(Code.MEDIA_UNSUPPORTED, f"{path.name}: not a supported audio/video container")


def _exe(name: str) -> str:
    exe = shutil.which(name)
    if exe is None:
        raise EngineError(Code.MEDIA_UNSUPPORTED, f"{name} not found on PATH (need FFmpeg >= 6)")
    return exe


def probe(path: Path, fmt: str, timeout: float = 120) -> dict[str, Any]:
    cmd = [
        _exe("ffprobe"),
        "-v",
        "error",
        *SAFE[2:],
        "-f",
        fmt,
        "-show_format",
        "-show_streams",
        "-of",
        "json",
        str(path),
    ]
    out = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, check=False)
    if out.returncode != 0:
        raise EngineError(Code.MEDIA_UNSUPPORTED, f"{path.name}: ffprobe failed: {out.stderr.strip()[:300]}")
    data: dict[str, Any] = json.loads(out.stdout)
    return data


def run(args: list[str], timeout: float, duration_ms: int = 0) -> subprocess.CompletedProcess[str]:
    """Run ffmpeg with the safe flags. Raises RESOURCE_LIMIT on timeout; caller checks returncode.

    With the input's duration it also reports progress (`-progress` writes out_time_us to stdout).
    """
    if duration_ms:
        return _run_reporting(args, timeout, duration_ms)
    try:
        return subprocess.run(
            [_exe("ffmpeg"), *SAFE, "-y", *args], capture_output=True, text=True, timeout=timeout, check=False
        )
    except subprocess.TimeoutExpired as e:
        raise EngineError(Code.RESOURCE_LIMIT, f"ffmpeg exceeded {timeout:.0f}s") from e


def _run_reporting(args: list[str], timeout: float, duration_ms: int) -> subprocess.CompletedProcess[str]:
    cmd = [_exe("ffmpeg"), *SAFE, "-nostats", "-progress", "pipe:1", "-y", *args]
    # stderr goes to a file: nobody reads a second pipe here, and a full one would block ffmpeg.
    with tempfile.TemporaryFile() as err:
        p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=err, text=True)
        late = threading.Event()

        def stop() -> None:
            late.set()
            p.kill()

        timer = threading.Timer(timeout, stop)
        timer.start()
        try:
            assert p.stdout is not None
            for line in p.stdout:
                name, _, value = line.strip().partition("=")
                if name == "out_time_us" and value.isdigit():  # "N/A" before the first frame
                    progress.report(int(value) / 1000 / duration_ms)
            p.wait()
        finally:
            timer.cancel()
            p.kill()
            p.wait()
        if late.is_set():
            raise EngineError(Code.RESOURCE_LIMIT, f"ffmpeg exceeded {timeout:.0f}s")
        err.seek(0)
        return subprocess.CompletedProcess(cmd, p.returncode, "", err.read().decode(errors="replace"))


def run_bytes(args: list[str], timeout: float) -> bytes:
    """Run ffmpeg writing raw output to stdout (e.g. PCM)."""
    try:
        out = subprocess.run([_exe("ffmpeg"), *SAFE, *args], capture_output=True, timeout=timeout, check=False)
    except subprocess.TimeoutExpired as e:
        raise EngineError(Code.RESOURCE_LIMIT, f"ffmpeg exceeded {timeout:.0f}s") from e
    if out.returncode != 0:
        raise EngineError(Code.MEDIA_CORRUPT, out.stderr.decode(errors="replace").strip()[-300:])
    return out.stdout


@cache
def has_filter(name: str) -> bool:
    out = subprocess.run(
        [_exe("ffmpeg"), "-hide_banner", "-filters"], capture_output=True, text=True, check=False
    ).stdout
    return any(line.split()[1:2] == [name] for line in out.splitlines() if len(line.split()) > 1)


def frames(args: list[str], width: int, height: int, timeout: float) -> Iterator[bytes]:
    """Stream raw bgr24 frames from ffmpeg stdout without holding the whole video in memory."""
    size = width * height * 3
    proc = subprocess.Popen(
        [_exe("ffmpeg"), *SAFE, *args, "-f", "rawvideo", "-pix_fmt", "bgr24", "-"],
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    assert proc.stdout is not None
    deadline = time.monotonic() + timeout
    try:
        while (buf := proc.stdout.read(size)) and len(buf) == size:
            if time.monotonic() > deadline:
                raise EngineError(Code.RESOURCE_LIMIT, f"frame decoding exceeded {timeout:.0f}s")
            yield buf
    finally:
        proc.kill()
        proc.wait()


def scene_cuts(path: Path, threshold: float, timeout: float) -> list[int]:
    """Scene cut times (ms) from FFmpeg's scdet filter."""
    out = subprocess.run(
        [
            _exe("ffmpeg"),
            *SAFE,
            "-loglevel",
            "info",
            "-f",
            "mov",
            "-i",
            str(path),
            "-an",
            "-vf",
            f"scdet=threshold={threshold}",
            "-f",
            "null",
            "-",
        ],
        capture_output=True,
        text=True,
        timeout=timeout,
        check=False,
    )
    return [round(float(t) * 1000) for t in re.findall(r"lavfi\.scd\.time:\s*([\d.]+)", out.stderr)]
