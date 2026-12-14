# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""SourceAdapter: fetch a video from a link (PRD 4.1, decision M5 A8).

Phase 1 has one implementation, yt-dlp, run in a subprocess. The duration and size limits are checked
from the metadata before any byte of video is downloaded; a video over a limit fails without retry.
"""

import json
import re
import subprocess
import sys
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Protocol

from naraclipper.core.errors import Code, EngineError

# Best video up to 1080p + best audio, merged to MP4; a single file as the fallback.
FORMAT = "bv*[height<=1080]+ba/b[height<=1080]/b"

Runner = Callable[..., subprocess.CompletedProcess[str]]


@dataclass
class Downloaded:
    path: Path
    filename: str
    title: str
    duration_ms: int


class SourceAdapter(Protocol):
    name: str

    def fetch(self, url: str, out_dir: Path, max_duration_s: int, max_bytes: int) -> Downloaded: ...


def _refuse(message: str) -> EngineError:
    return EngineError(Code.DOWNLOAD_FAILED, message, retryable=False)


def _tail(text: str) -> str:
    return text.strip().splitlines()[-1][:300] if text.strip() else "no output"


class YtDlp:
    name = "yt-dlp"

    def __init__(self, run: Runner = subprocess.run, timeout: float = 6 * 3600) -> None:
        self._run = run
        self.timeout = timeout

    def _call(self, args: list[str], timeout: float) -> subprocess.CompletedProcess[str]:
        cmd = [sys.executable, "-m", "yt_dlp", "--ignore-config", "--no-playlist", *args]
        try:
            return self._run(cmd, capture_output=True, text=True, timeout=timeout, check=False)
        except subprocess.TimeoutExpired as e:
            raise EngineError(Code.DOWNLOAD_FAILED, f"yt-dlp timed out after {timeout:.0f}s") from e

    def fetch(self, url: str, out_dir: Path, max_duration_s: int, max_bytes: int) -> Downloaded:
        out_dir.mkdir(parents=True, exist_ok=True)
        meta = self._call(["--dump-single-json", "--", url], 120)
        if meta.returncode != 0:
            raise EngineError(Code.DOWNLOAD_FAILED, f"metadata: {_tail(meta.stderr)}")
        info: dict[str, Any] = json.loads(meta.stdout)
        if info.get("_type") == "playlist":
            raise _refuse("playlists are not supported; link one video")
        if info.get("is_live"):
            raise _refuse("live streams are not supported")
        duration = info.get("duration")
        if not duration:
            raise _refuse("the video duration is unknown")
        if duration > max_duration_s:
            raise _refuse(f"video is {duration / 60:.0f} min, the limit is {max_duration_s / 60:.0f} min")
        size = info.get("filesize") or info.get("filesize_approx")
        if size and size > max_bytes:
            raise _refuse(f"video is {size / 2**30:.1f} GB, the limit is {max_bytes / 2**30:.1f} GB")

        info_file = out_dir / "info.json"
        info_file.write_text(json.dumps(info))
        args = ["--load-info-json", str(info_file), "-f", FORMAT, "--merge-output-format", "mp4"]
        args += ["--max-filesize", str(max_bytes), "--no-progress", "-o", str(out_dir / "download.%(ext)s")]
        r = self._call(args, self.timeout)
        if r.returncode != 0:
            raise EngineError(Code.DOWNLOAD_FAILED, _tail(r.stderr))
        files = sorted(out_dir.glob("download.*"))
        if not files:  # yt-dlp skips files over --max-filesize and still exits 0
            raise _refuse(f"video is larger than {max_bytes / 2**30:.1f} GB")
        path = files[0]
        if path.stat().st_size > max_bytes:
            raise _refuse(f"video is larger than {max_bytes / 2**30:.1f} GB")
        title = str(info.get("title") or info.get("id") or "video")
        filename = re.sub(r'[\\/:*?"<>|\x00-\x1f]+', "_", title).strip()[:200] + path.suffix
        return Downloaded(path, filename, title, round(duration * 1000))
