# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""SourceAdapter: fetch a video from a link (PRD 4.1, decision M5 A8).

Phase 1 has one implementation, yt-dlp, run in a subprocess. The duration and size limits are checked
from the metadata before any byte of video is downloaded; a video over a limit fails without retry.
"""

import contextlib
import json
import re
import subprocess
import sys
import threading
from collections.abc import Callable, Iterator
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Protocol

from naraclipper.core import progress
from naraclipper.core.errors import Code, EngineError

# Best video up to this height + best audio, merged to MP4; a single file as the fallback. 1440p first: a
# vertical crop of 1080p is only 607 px wide. 1080p when the larger file is over the size limit.
FORMATS = [f"bv*[height<={h}]+ba/b[height<={h}]/b" for h in (1440, 1080)]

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


@contextmanager
def _watch_size(folder: Path, total: float) -> Iterator[None]:
    """Report the download by the bytes on disk: video and audio are separate files, merged at the end."""
    stop = threading.Event()

    def watch() -> None:
        while total and not stop.wait(1):
            with contextlib.suppress(OSError):  # yt-dlp renames and removes files meanwhile
                progress.report(sum(f.stat().st_size for f in folder.glob("download.*")) / total)

    t = threading.Thread(target=watch, daemon=True)
    t.start()
    try:
        yield
    finally:
        stop.set()
        t.join()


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
        for fmt in FORMATS:
            # The same -f as the download, so the size is of the file we will get, not of a 4K one.
            meta = self._call(["--dump-single-json", "-f", fmt, "--", url], 120)
            if meta.returncode != 0:
                raise EngineError(Code.DOWNLOAD_FAILED, f"metadata: {_tail(meta.stderr)}")
            info: dict[str, Any] = json.loads(meta.stdout)
            size = info.get("filesize") or info.get("filesize_approx")
            if not size or size <= max_bytes or (info.get("height") or 0) <= 1080:
                break
        if info.get("_type") == "playlist":
            raise _refuse("playlists are not supported; link one video")
        if info.get("is_live"):
            raise _refuse("live streams are not supported")
        duration = info.get("duration")
        if not duration:
            raise _refuse("the video duration is unknown")
        if duration > max_duration_s:
            raise _refuse(f"video is {duration / 60:.0f} min, the limit is {max_duration_s / 60:.0f} min")
        if size and size > max_bytes:
            raise _refuse(f"video is {size / 2**30:.1f} GB, the limit is {max_bytes / 2**30:.1f} GB")

        info_file = out_dir / "info.json"
        info_file.write_text(json.dumps(info))
        args = ["--load-info-json", str(info_file), "-f", fmt, "--merge-output-format", "mp4"]
        args += ["--max-filesize", str(max_bytes), "--no-progress", "-o", str(out_dir / "download.%(ext)s")]
        with _watch_size(out_dir, size or 0):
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
