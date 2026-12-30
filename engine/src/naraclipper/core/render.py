# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Render one recipe output to MP4 + SRT (PRD 4.8, 6.4).

Video: FFmpeg decodes each segment at the output fps; Python moves the camera (sub-pixel crop with
linear keyframe interpolation), composes the layout, and blends captions; FFmpeg encodes the frames.
Audio: segments joined with a 20 ms crossfade, two-pass loudnorm to -14 LUFS / -1 dBTP, AAC 48 kHz.
"""

import json
import re
import shutil
import subprocess
from collections.abc import Iterator
from dataclasses import dataclass, field
from functools import cache as memo
from itertools import islice
from pathlib import Path
from typing import Any, cast

import numpy as np
import numpy.typing as npt

from naraclipper.core import cache, captions, ffmpeg, media, watermark
from naraclipper.core.errors import Code, EngineError, Warning
from naraclipper.core.recipe import load
from naraclipper.core.recipe.invariants import clip_duration_ms, video_duration_ms
from naraclipper.core.recipe.presets import PRESETS
from naraclipper.core.recipe.retime import with_hook

Frame = npt.NDArray[np.uint8]
XFADE_S = 0.02
MIN_SHARPEN, SHARPEN = 1.2, 0.5  # enlarged more than this: sharpen by this much
# (name, extra args); the first that encodes a test frame wins (decision M2 A9). No VideoToolbox: it
# halves the render time on Apple Silicon, but looks worse than libx264 at the same or a larger size.
ENCODERS: list[tuple[str, list[str]]] = [
    ("h264_nvenc", ["-preset", "p5", "-rc", "vbr", "-cq", "19", "-b:v", "0"]),
    ("h264_qsv", ["-global_quality", "20"]),
    ("libx264", ["-preset", "medium", "-crf", "18"]),
]


@dataclass
class Result:
    video: Path
    srt: Path
    encoder: str
    cached: bool
    warnings: list[Warning] = field(default_factory=list)


@memo
def pick_encoder() -> str:
    for name, args in ENCODERS:
        probe = [
            "-f",
            "lavfi",
            "-i",
            "color=s=256x256:d=0.04",
            "-frames:v",
            "1",
            "-c:v",
            name,
            *args,
            "-f",
            "null",
            "-",
        ]
        if ffmpeg.run(probe, timeout=30).returncode == 0:
            return name
    raise EngineError(Code.RENDER_FAILED, "no H.264 encoder available in this FFmpeg build")


def timeout_s(clip_ms: int, encoder: str) -> float:
    factor = 4 if encoder == "libx264" else 1
    return max(120.0, 3 * clip_ms / 1000 * factor)


# --- camera & layout --------------------------------------------------------------------------


def camera_at(keyframes: list[dict[str, Any]], t_ms: float) -> tuple[float, float, float]:
    """(cx, cy, zoom) at clip time t, linear between keyframes, held before the first/after the last."""
    if not keyframes:
        return 0.5, 0.5, 1.0
    k = [kf for kf in keyframes if kf["t_ms"] <= t_ms]
    a = k[-1] if k else keyframes[0]
    later = [kf for kf in keyframes if kf["t_ms"] > t_ms]
    if not k or not later:
        return a["cx"], a["cy"], a["zoom"]
    b = later[0]
    u = (t_ms - a["t_ms"]) / (b["t_ms"] - a["t_ms"])
    return tuple(a[f] + (b[f] - a[f]) * u for f in ("cx", "cy", "zoom"))


def crop_rect(sw: int, sh: int, ow: int, oh: int, cx: float, cy: float, zoom: float) -> tuple[float, float, float]:
    """Top-left x, y and width of the crop: zoom 1 = largest output-aspect box inside the source, clamped in frame."""
    aspect = ow / oh
    w = (sh * aspect if sw / sh > aspect else sw) / max(zoom, 1.0)
    h = w / aspect
    x = min(max(cx * sw - w / 2, 0.0), sw - w)
    y = min(max(cy * sh - h / 2, 0.0), sh - h)
    return x, y, w


def _warp(src: Frame, x: float, y: float, w: float, ow: int, oh: int) -> Frame:
    import cv2  # only in the isolated render process (OpenCV and PyAV clash in one process on macOS)

    s = ow / w
    m = np.array([[s, 0, -x * s], [0, s, -y * s]], dtype=np.float64)
    how = cv2.INTER_CUBIC if s > 1 else cv2.INTER_LINEAR
    return _crisp(cv2.warpAffine(src, m, (ow, oh), flags=how, borderMode=cv2.BORDER_REPLICATE), s)


def _crisp(img: Any, scale: float) -> Frame:
    """A 9:16 crop of a 1080p video is enlarged 1.8x: a light unsharp mask gives the edges back."""
    import cv2

    if scale <= MIN_SHARPEN:
        return cast(Frame, img)
    soft = cv2.GaussianBlur(img, (0, 0), 0.7 * min(scale, 2.5))
    return cast(Frame, cv2.addWeighted(img, 1 + SHARPEN, soft, -SHARPEN, 0))


def _cover(src: Frame, ow: int, oh: int) -> Frame:
    sh, sw = src.shape[:2]
    x, y, w = crop_rect(sw, sh, ow, oh, 0.5, 0.5, 1.0)
    return _warp(src, x, y, w, ow, oh)


def _region(src: Frame, r: dict[str, float] | None) -> Frame:
    if r is None:
        return src
    sh, sw = src.shape[:2]
    x0, y0 = round(r["x"] * sw), round(r["y"] * sh)
    x1, y1 = max(x0 + 2, round((r["x"] + r["w"]) * sw)), max(y0 + 2, round((r["y"] + r["h"]) * sh))
    return src[y0:y1, x0:x1]


def compose(src: Frame, span: dict[str, Any] | None, cam: tuple[float, float, float], ow: int, oh: int) -> Frame:
    import cv2  # only in the isolated render process (OpenCV and PyAV clash in one process on macOS)

    kind = span["type"] if span else "crop_follow"
    sh, sw = src.shape[:2]
    if kind == "full_blur":
        small = cv2.GaussianBlur(_cover(src, ow // 8, oh // 8), (0, 0), 6)
        bg = cast(Frame, cv2.resize(small, (ow, oh), interpolation=cv2.INTER_LINEAR))
        wide = sw / sh > ow / oh
        fw, fh = (ow, min(oh, round(ow * sh / sw))) if wide else (min(ow, round(oh * sw / sh)), oh)
        s = fw / sw
        fg = _crisp(cv2.resize(src, (fw, fh), interpolation=cv2.INTER_CUBIC if s > 1 else cv2.INTER_AREA), s)
        y, x = (oh - fh) // 2, (ow - fw) // 2
        bg[y : y + fh, x : x + fw] = fg
        return bg
    if kind == "screen_facecam" and span is not None:
        screen, face = _region(src, span.get("screen")), _region(src, span["facecam"])
        top = min(round(oh * 0.6), round(ow * screen.shape[0] / screen.shape[1]))
        out = np.empty((oh, ow, 3), np.uint8)
        out[:top] = _cover(screen, ow, top)
        out[top:] = _cover(face, ow, oh - top)
        return out
    if kind == "stack" and span is not None:
        half = oh // 2
        out = np.empty((oh, ow, 3), np.uint8)
        out[:half] = _cover(_region(src, span["top"]), ow, half)
        out[half:] = _cover(_region(src, span["bottom"]), ow, oh - half)
        return out
    cx, cy, cw = crop_rect(sw, sh, ow, oh, *cam)
    return _warp(src, cx, cy, cw, ow, oh)


def blend(frame: Frame, rgba: npt.NDArray[np.uint8], y: int) -> None:
    h = rgba.shape[0]
    a = rgba[:, :, 3:4].astype(np.uint16)
    roi = frame[y : y + h]
    bgr = rgba[:, :, 2::-1].astype(np.uint16)
    mixed = (bgr * a + roi.astype(np.uint16) * (255 - a) + 127) // 255
    roi[:] = mixed.astype(np.uint8)


# --- audio --------------------------------------------------------------------------------------


def _audio_inputs(src: Path, segs: list[dict[str, Any]]) -> tuple[list[str], str]:
    """Inputs (each segment but the last gets +20 ms that the crossfade consumes) and the join filter."""
    args: list[str] = []
    for i, s in enumerate(segs):
        dur = (s["end_ms"] - s["start_ms"]) / 1000 + (XFADE_S if i < len(segs) - 1 else 0)
        args += ["-ss", f"{s['start_ms'] / 1000:.3f}", "-t", f"{dur:.3f}", "-i", str(src)]
    chain, last = [], "0:a"
    for i in range(1, len(segs)):
        chain.append(f"[{last}][{i}:a]acrossfade=d={XFADE_S}:c1=tri:c2=tri[x{i}]")
        last = f"x{i}"
    return args, ";".join(chain) + (";" if chain else "") + f"[{last}]"


def render_audio(src: Path, segs: list[dict[str, Any]], lufs: float, clip_s: float, out: Path, timeout: float) -> None:
    inputs, graph = _audio_inputs(src, segs)
    target = f"I={lufs}:TP=-1:LRA=11"
    p1 = ffmpeg.run(
        [*inputs, "-filter_complex", f"{graph}loudnorm={target}:print_format=json", "-f", "null", "-"], timeout
    )
    if p1.returncode != 0:
        raise EngineError(Code.RENDER_FAILED, f"audio measure failed: {p1.stderr.strip()[-300:]}")
    m = json.loads(re.findall(r"\{[^{}]*\}", p1.stderr)[-1])
    if m["input_i"] in ("-inf", "inf") or float(m["input_i"]) < -70:  # silence: nothing to normalize
        norm = "anull"
    else:
        norm = (
            f"loudnorm={target}:measured_I={m['input_i']}:measured_TP={m['input_tp']}:measured_LRA={m['input_lra']}"
            f":measured_thresh={m['input_thresh']}:offset={m['target_offset']}:linear=true"
        )
    graph += f"{norm},aresample=48000,apad,atrim=duration={clip_s:.3f}[a]"
    p2 = ffmpeg.run(
        [*inputs, "-filter_complex", graph, "-map", "[a]", "-c:a", "aac", "-b:a", "192k", str(out)], timeout
    )
    if p2.returncode != 0:
        raise EngineError(Code.RENDER_FAILED, f"audio render failed: {p2.stderr.strip()[-300:]}")


# --- main ---------------------------------------------------------------------------------------


def _render(recipe: dict[str, Any], src: str, aspect: str, encoder: str, dst: str, marks: dict[str, str]) -> None:
    hook_ms = video_duration_ms(recipe) - clip_duration_ms(recipe)
    recipe = with_hook(recipe)
    source, out_dir = Path(src), Path(dst)
    o = next(x for x in recipe["outputs"] if x["aspect"] == aspect)
    preset = PRESETS[o["preset"]]
    ow, oh, fps = o["width"], o["height"], preset.fps
    clip_ms = clip_duration_ms(recipe)
    limit = timeout_s(clip_ms, encoder)
    segs = recipe["segments"]
    info = media.probe(source)
    sw, sh = info.width, info.height
    matrix = media.untagged_matrix(source, sh)

    render_audio(source, segs, recipe["audio"]["normalize_lufs"], clip_ms / 1000, out_dir / "audio.m4a", limit)

    cap = recipe["captions"]
    words = captions.words_from(recipe)
    band = captions.band(ow, oh, cap["position"], preset.safe_top, preset.safe_bottom, preset.safe_side)
    events = [(t, np.asarray(im) if im else None) for t, im in captions.timeline(words, cap["style"], band, hook_ms)]
    # Titles and watermarks (plan M11 A2b, D60), the watermark on top; other overlay types are not drawn yet.
    cards = []
    for ov in sorted(recipe.get("overlays", []), key=lambda x: x["type"] == "watermark"):
        if ov["type"] == "title" and ov.get("text", "").strip():
            card, y = captions.title(
                ov["text"], ow, oh, ov.get("anchor", "top_left"), preset.safe_top, preset.safe_side
            )
        elif ov["type"] == "watermark" and ov.get("asset") in marks:
            card, y = watermark.card(
                watermark.load(Path(marks[ov["asset"]])), ov.get("anchor", watermark.ANCHOR),
                ov.get("width", watermark.WIDTH), ov.get("opacity", watermark.OPACITY), ow, oh,
                preset.safe_top, preset.safe_bottom,
            )  # fmt: skip
        else:
            continue
        cards.append((ov["from_ms"], clip_ms if ov["to_ms"] is None else ov["to_ms"], np.asarray(card), y))
    keyframes = recipe.get("camera", {}).get(aspect, {}).get("keyframes", [])
    spans = recipe.get("layout", [])
    (out_dir / "clip.srt").write_text(captions.srt(words, captions.paginate(words, band.chars, hook_ms)))

    _, extra = next(e for e in ENCODERS if e[0] == encoder)
    enc = subprocess.Popen(
        [
            shutil.which("ffmpeg") or "ffmpeg",
            *ffmpeg.SAFE,
            "-y",
            "-f", "rawvideo", "-pix_fmt", "bgr24", "-s", f"{ow}x{oh}", "-r", str(fps), "-i", "pipe:",
            "-i", str(out_dir / "audio.m4a"),
            # Without these the RGB frames are stored with the SD colour matrix and no label, and players
            # read HD video with the HD one: every colour comes out slightly wrong.
            "-vf", "scale=out_color_matrix=bt709:out_range=tv:flags=accurate_rnd+full_chroma_int,format=yuv420p,"
            "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709",
            "-map", "0:v", "-map", "1:a", "-c:v", encoder, *extra,
            "-profile:v", "high", "-pix_fmt", "yuv420p", "-maxrate", f"{preset.video_maxrate_kbps}k",
            "-bufsize", f"{preset.video_maxrate_kbps * 2}k", "-g", str(fps * 2), "-c:a", "copy",
            "-movflags", "+faststart", str(out_dir / "clip.mp4"),
        ],
        stdin=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )  # fmt: skip
    assert enc.stdin is not None
    total = round(clip_ms * fps / 1000)

    def source_frames() -> Iterator[bytes]:
        """Exactly `total` source frames at the output fps; a segment the decoder ends early repeats its last frame."""
        n, at, buf = 0, 0, b""
        for s in segs:
            # Counted from the start of the clip: rounding each segment would drift from the sound over many cuts.
            at += s["end_ms"] - s["start_ms"]
            want = round(at * fps / 1000) - n
            args = [
                "-ss",
                f"{s['start_ms'] / 1000:.3f}",
                "-i",
                str(source),
                "-vf",
                f"fps={fps}{matrix}",
                "-frames:v",
                str(want),
            ]
            got = 0
            if want <= 0:
                continue
            for buf in ffmpeg.frames(args, sw, sh, limit):
                got += 1
                yield buf
            if got == 0:
                raise EngineError(Code.RENDER_FAILED, f"segment at {s['start_ms']} ms decoded no frames")
            yield from [buf] * (want - got)
            n += want
        yield from [buf] * (total - n)

    try:
        seam = (oh - band.height) // 2  # stack: captions between the two faces, not over the lower one
        for n, buf in enumerate(islice(source_frames(), total)):
            t = n * 1000 / fps
            span = next((sp for sp in spans if sp["from_ms"] <= t < sp["to_ms"]), None)
            frame = compose(np.frombuffer(buf, np.uint8).reshape(sh, sw, 3), span, camera_at(keyframes, t), ow, oh)
            img = next(im for start, im in reversed(events) if start <= t)
            if img is not None:
                blend(frame, img, seam if span and span["type"] == "stack" else band.y)
            for t0, t1, card_px, y in cards:
                if t0 <= t < t1:
                    blend(frame, card_px, y)
            enc.stdin.write(frame.tobytes())
        enc.stdin.close()
        err = enc.stderr.read().decode(errors="replace") if enc.stderr else ""
        if enc.wait(timeout=limit) != 0:
            raise EngineError(Code.RENDER_FAILED, f"encode failed: {err.strip()[-300:]}")
    finally:
        enc.kill()
    (out_dir / "audio.m4a").unlink()


def _marks(recipe: dict[str, Any], assets: dict[str, Path]) -> tuple[dict[str, str], list[Warning]]:
    """The watermark images the recipe uses. One that is missing or broken is left out with a warning:
    a clip without its watermark beats no clip."""
    marks, bad = {}, False
    for asset in {o.get("asset", "") for o in recipe.get("overlays", []) if o["type"] == "watermark"}:
        try:
            watermark.load(assets[asset])
            marks[asset] = str(assets[asset])
        except (KeyError, OSError):
            bad = True
    msg = "the watermark image is missing or unreadable; rendered without it"
    return marks, [Warning(Code.WATERMARK_SKIPPED, msg)] if bad else []


def render(recipe: Any, source: Path, out: Path, aspect: str | None = None, encoder: str | None = None,
           assets: dict[str, Path] | None = None) -> Result:  # fmt: skip
    """Validate, render (or reuse the cached result), copy to `out` and `out` with .srt.

    `assets`: watermark images by the asset id the recipe names."""
    r = load(recipe)
    marks, warnings = _marks(r, assets or {})
    aspect = aspect or r["outputs"][0]["aspect"]
    if aspect not in [o["aspect"] for o in r["outputs"]]:
        raise ValueError(f"aspect {aspect} is not in the recipe outputs")
    encoder = encoder or pick_encoder()
    k = cache.key("render", r, cache.file_sha256(source), aspect, encoder,
                  *(cache.file_sha256(Path(marks[a])) for a in sorted(marks)))  # fmt: skip
    hit = cache.done("render", k)
    cached = hit is not None
    if hit is None:
        try:
            with cache.build("render", k) as d:
                cache.isolated(
                    _render, r, str(source), aspect, encoder, str(d), marks,
                    timeout=timeout_s(video_duration_ms(r), encoder),
                )  # fmt: skip
            hit = cache.stage_dir("render", k)
        except EngineError as e:
            if e.code == Code.RESOURCE_LIMIT:
                raise EngineError(Code.RENDER_TIMEOUT, e.message) from e
            raise
    out.parent.mkdir(parents=True, exist_ok=True)
    srt = out.with_suffix(".srt")
    shutil.copyfile(hit / "clip.mp4", out)
    shutil.copyfile(hit / "clip.srt", srt)
    return Result(out, srt, encoder, cached, warnings)
