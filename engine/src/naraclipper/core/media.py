# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""probe + normalize + proxy + audio extraction (PRD 6.4 stages `probe`, `normalize`).

Every later stage reads only the working copy: constant frame rate, H.264 with a 1 s GOP,
AAC 48 kHz stereo, rotation applied, HDR tone-mapped to SDR when FFmpeg has zscale.
"""

from collections.abc import Callable
from dataclasses import asdict, dataclass, field
from pathlib import Path
from typing import Any

import numpy as np
import numpy.typing as npt

from naraclipper.core import ffmpeg
from naraclipper.core.errors import Code, EngineError, Warning

TARGET_FPS = (24, 25, 30, 50, 60)
HDR_TRANSFERS = {"smpte2084", "arib-std-b67"}
SAMPLE_RATE = 16_000


@dataclass
class MediaInfo:
    container: str
    duration_ms: int
    width: int  # display size, after rotation
    height: int
    fps: float
    rotation: int
    hdr: bool
    video_codec: str
    audio_tracks: list[int] = field(default_factory=list)  # ffprobe stream indexes

    def to_json(self) -> dict[str, Any]:
        return asdict(self)


def _fraction(s: str) -> float:
    num, _, den = s.partition("/")
    return float(num) / float(den) if den and float(den) else float(num or 0)


def probe(path: Path) -> MediaInfo:
    fmt = ffmpeg.sniff(path)
    data = ffmpeg.probe(path, fmt)
    streams = data.get("streams", [])
    video = next(
        (s for s in streams if s.get("codec_type") == "video" and not s.get("disposition", {}).get("attached_pic")),
        None,
    )
    audio = [s["index"] for s in streams if s.get("codec_type") == "audio"]
    if video is None and not audio:
        raise EngineError(Code.MEDIA_UNSUPPORTED, f"{path.name}: no readable audio or video stream")
    if video is None:
        raise EngineError(Code.MEDIA_UNSUPPORTED, f"{path.name}: audio only, a video stream is required")
    rotation = 0
    for sd in video.get("side_data_list", []):
        if "rotation" in sd:
            rotation = int(sd["rotation"]) % 360
    w, h = int(video["width"]), int(video["height"])
    if rotation in (90, 270):
        w, h = h, w
    duration = float(data.get("format", {}).get("duration") or video.get("duration") or 0)
    if duration <= 0:
        raise EngineError(Code.MEDIA_UNSUPPORTED, f"{path.name}: unknown duration")
    return MediaInfo(
        container=fmt,
        duration_ms=round(duration * 1000),
        width=w,
        height=h,
        fps=_fraction(video.get("avg_frame_rate") or video.get("r_frame_rate") or "0"),
        rotation=rotation,
        hdr=video.get("color_transfer") in HDR_TRANSFERS,
        video_codec=video.get("codec_name", ""),
        audio_tracks=audio,
    )


def untagged_matrix(path: Path, height: int) -> str:
    """Filter suffix for a video without a colour label: HD is BT.709 to every player, while FFmpeg assumes SD."""
    streams = ffmpeg.probe(path, ffmpeg.sniff(path)).get("streams", [])
    space = next((s.get("color_space", "") for s in streams if s.get("codec_type") == "video"), "")
    return ",scale=in_color_matrix=bt709" if height >= 720 and space in ("", "unknown") else ""


def target_fps(fps: float) -> int:
    return min(TARGET_FPS, key=lambda t: abs(t - fps)) if fps > 0 else 30


def decode_audio(
    path: Path, fmt: str | None = None, stream: int | None = None, seconds: float | None = None, timeout: float = 3600
) -> npt.NDArray[np.float32]:
    """Mono 16 kHz float32 PCM of one audio stream."""
    args = ["-f", fmt] if fmt else []
    args += ["-i", str(path)]
    args += ["-map", f"0:{stream}"] if stream is not None else ["-map", "0:a:0"]
    args += ["-t", str(seconds)] if seconds else []
    args += ["-ac", "1", "-ar", str(SAMPLE_RATE), "-f", "f32le", "-"]
    return np.frombuffer(ffmpeg.run_bytes(args, timeout), dtype=np.float32)


def pick_audio_track(path: Path, info: MediaInfo, speech_ms: Callable[[npt.NDArray[np.float32]], int]) -> int | None:
    """The track with the most speech in its first 5 minutes."""
    if len(info.audio_tracks) <= 1:
        return info.audio_tracks[0] if info.audio_tracks else None
    scores = {t: speech_ms(decode_audio(path, info.container, t, seconds=300)) for t in info.audio_tracks}
    return max(info.audio_tracks, key=lambda t: (scores[t], -t))


def normalize(src: Path, info: MediaInfo, audio_track: int | None, out: Path) -> list[Warning]:
    """Write the working copy. Returns warnings (corrupt ranges, HDR passthrough)."""
    warnings: list[Warning] = []
    fps = target_fps(info.fps)
    vf = [f"fps={fps}"]
    if info.hdr and ffmpeg.has_filter("zscale"):
        vf.append(
            "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv"
        )
    elif info.hdr:
        warnings.append(Warning(Code.HDR_NOT_TONEMAPPED, "HDR source kept without tone mapping: FFmpeg lacks zscale"))
    vf.append("scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p")
    args = ["-err_detect", "ignore_err", "-f", info.container, "-i", str(src)]
    if audio_track is None:
        args += ["-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-map", "0:v:0", "-map", "1:a", "-shortest"]
    else:
        args += ["-map", "0:v:0", "-map", f"0:{audio_track}"]
    args += [
        "-vf",
        ",".join(vf),
        "-c:v",
        "libx264",
        "-preset",
        "veryfast",
        "-crf",
        "18",
        "-g",
        str(fps),
        "-keyint_min",
        str(fps),
        "-sc_threshold",
        "0",
        "-c:a",
        "aac",
        "-b:a",
        "160k",
        "-ar",
        "48000",
        "-ac",
        "2",
        "-map_metadata",
        "-1",
        "-movflags",
        "+faststart",
        str(out),
    ]
    res = ffmpeg.run(args, timeout=max(600, info.duration_ms / 1000 * 3), duration_ms=info.duration_ms)
    if res.returncode != 0 or not out.exists():
        raise EngineError(Code.MEDIA_CORRUPT, f"normalize failed: {res.stderr.strip()[-300:]}")
    got = probe(out).duration_ms
    if got < info.duration_ms - 1000:
        warnings.append(Warning(Code.MEDIA_CORRUPT, f"only 0-{got} ms of {info.duration_ms} ms could be read"))
    elif "corrupt" in res.stderr.lower() or "error while decoding" in res.stderr.lower():
        warnings.append(Warning(Code.MEDIA_CORRUPT, "decoder errors inside the file; damaged frames were skipped"))
    return warnings


def proxy(work: Path, out: Path, duration_ms: int) -> None:
    """720p copy for the editor preview: a 9:16 crop of it is still 405 px wide."""
    res = ffmpeg.run(
        [
            "-f",
            "mov",
            "-i",
            str(work),
            "-vf",
            "scale=-2:720",
            "-c:v",
            "libx264",
            "-preset",
            "veryfast",
            "-crf",
            "24",
            "-c:a",
            "aac",
            "-b:a",
            "96k",
            "-movflags",
            "+faststart",
            str(out),
        ],
        timeout=max(600, duration_ms / 1000 * 2),
        duration_ms=duration_ms,
    )
    if res.returncode != 0:
        raise EngineError(Code.MEDIA_CORRUPT, f"proxy failed: {res.stderr.strip()[-300:]}")
