# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
import re
import subprocess
from pathlib import Path
from typing import Any

import numpy as np
import pytest
from conftest import MEDIA

from naraclipper import __version__
from naraclipper.core import ffmpeg, render
from naraclipper.core.errors import Code, EngineError
from naraclipper.core.render import camera_at, crop_rect, pick_encoder

SRC = MEDIA / "scenes.mp4"  # 6 s, 320x180, 440 Hz tone
KF0 = {"t_ms": 0, "cx": 0.2, "cy": 0.5, "zoom": 1}
KF1 = {"t_ms": 3000, "cx": 0.8, "cy": 0.5, "zoom": 1.5}
# The second segment starts mid-cycle of the tone, so a hard join would click.
SEGS = [{"start_ms": 500, "end_ms": 2500}, {"start_ms": 3010, "end_ms": 5010}]


def recipe(layout: str = "crop_follow", **extra: Any) -> dict[str, Any]:
    words = [
        {"t0_ms": i * 400, "t1_ms": i * 400 + 350, "text": w}
        for i, w in enumerate(["satu", "dua", "tiga", "empat", "lima"])
    ]
    span: dict[str, Any] = {"from_ms": 0, "to_ms": 4000, "type": layout}
    if layout == "screen_facecam":
        span["facecam"] = {"x": 0.6, "y": 0.5, "w": 0.4, "h": 0.5}
    return {
        "schema_version": 1,
        "source": {"id": "fx", "sha256": "fx", "duration_ms": 6000, "width": 320, "height": 180, "fps": 25},
        "segments": SEGS,
        "outputs": [{"aspect": "9:16", "width": 1080, "height": 1920, "preset": "tiktok"}],
        "camera": {"9:16": {"mode": "manual", "keyframes": [KF0, KF1]}},
        "layout": [span],
        "captions": {"style": "karaoke-tebal", "position": "lower_safe", "words": words},
        "audio": {"normalize_lufs": -14},
        "meta": {"language": "id", "title": "t"},
        "provenance": {"created_by": "user", "engine_version": __version__},
        **extra,
    }  # fmt: skip


def probe(path: Path) -> dict[str, Any]:
    raw = subprocess.run(
        ["ffprobe", "-v", "error", "-count_frames", "-show_streams", "-show_format", "-of", "json", str(path)],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    return json.loads(raw)  # type: ignore[no-any-return]


def loudness(path: Path) -> dict[str, float]:
    out = ffmpeg.run(["-i", str(path), "-af", "loudnorm=I=-14:TP=-1:print_format=json", "-f", "null", "-"], 60)
    m = json.loads(re.findall(r"\{[^{}]*\}", out.stderr)[-1])
    return {"I": float(m["input_i"]), "TP": float(m["input_tp"])}


def test_camera_interpolation_and_clamp() -> None:
    kf = [{"t_ms": 0, "cx": 0.2, "cy": 0.5, "zoom": 1.0}, {"t_ms": 1000, "cx": 0.6, "cy": 0.5, "zoom": 2.0}]
    assert camera_at(kf, -5) == (0.2, 0.5, 1.0)
    assert camera_at(kf, 500) == pytest.approx((0.4, 0.5, 1.5))
    assert camera_at(kf, 5000) == (0.6, 0.5, 2.0)
    assert camera_at([], 0) == (0.5, 0.5, 1.0)
    x, y, w = crop_rect(1920, 1080, 1080, 1920, 0.0, 0.5, 1.0)  # pushed against the left edge
    assert (x, y) == (0, 0) and w == pytest.approx(607.5)
    x, _, w = crop_rect(1920, 1080, 1080, 1920, 1.0, 0.5, 2.0)
    assert x + w == pytest.approx(1920)


def test_render_structure_audio_and_cache(tmp_path: Path) -> None:
    res = render.render(recipe(), SRC, tmp_path / "clip.mp4", encoder="libx264")
    info = probe(res.video)
    v = next(s for s in info["streams"] if s["codec_type"] == "video")
    a = next(s for s in info["streams"] if s["codec_type"] == "audio")
    assert (v["width"], v["height"], v["r_frame_rate"], v["profile"]) == (1080, 1920, "30/1", "High")
    assert int(v["nb_read_frames"]) == 120  # 2 x 2 s at 30 fps
    assert abs(float(info["format"]["duration"]) - 4.0) <= 1 / 30
    assert (a["codec_name"], a["sample_rate"]) == ("aac", "48000")
    lu = loudness(res.video)
    assert abs(lu["I"] + 14) <= 1 and lu["TP"] <= -1
    assert "satu dua tiga" in res.srt.read_text()

    # No click at the join (clip time 2.0 s): sample-to-sample jumps stay like those inside a segment.
    pcm = np.frombuffer(ffmpeg.run_bytes(["-i", str(res.video), "-ac", "1", "-f", "f32le", "-"], 60), np.float32)
    jump = np.abs(np.diff(pcm))
    join = int(2.0 * 48000)
    assert jump[join - 2400 : join + 2400].max() <= 1.5 * jump[24000:72000].max()

    again = render.render(recipe(), SRC, tmp_path / "again.mp4", encoder="libx264")
    assert again.cached and again.video.read_bytes() == res.video.read_bytes()


def _ssim_min(a: Path, b: Path, stats: Path) -> float:
    path = stats.as_posix().replace(":", r"\:")  # a Windows drive colon would end the filter option
    out = ffmpeg.run(["-i", str(a), "-i", str(b), "-lavfi", f"ssim=stats_file='{path}'", "-f", "null", "-"], 120)
    assert out.returncode == 0, out.stderr
    return min(float(m) for m in re.findall(r"All:([\d.]+)", stats.read_text()))


@pytest.mark.parametrize("layout", ["crop_follow", "full_blur", "screen_facecam"])
def test_render_is_deterministic(layout: str, tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    a = render.render(recipe(layout), SRC, tmp_path / "a.mp4", encoder="libx264")
    monkeypatch.setenv("NARACLIPPER_CACHE", str(tmp_path / "cache2"))  # force a second real render
    b = render.render(recipe(layout), SRC, tmp_path / "b.mp4", encoder="libx264")
    assert not b.cached
    assert probe(a.video)["format"]["duration"] == probe(b.video)["format"]["duration"]
    assert _ssim_min(a.video, b.video, tmp_path / "ssim.log") >= 0.99


def test_gpu_encoder_matches_cpu(tmp_path: Path) -> None:
    enc = pick_encoder()
    if enc == "libx264":
        pytest.skip("no hardware encoder here")
    a = render.render(recipe(), SRC, tmp_path / "cpu.mp4", encoder="libx264")
    b = render.render(recipe(), SRC, tmp_path / "gpu.mp4", encoder=enc)
    pa, pb = probe(a.video), probe(b.video)
    assert [s["nb_read_frames"] for s in pa["streams"]][:1] == [s["nb_read_frames"] for s in pb["streams"]][:1]
    assert _ssim_min(a.video, b.video, tmp_path / "ssim.log") >= 0.95  # different encoders, same picture


def test_timeout(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(render, "timeout_s", lambda *_: 0.05)
    with pytest.raises(EngineError) as e:
        render.render(recipe(), SRC, tmp_path / "clip.mp4", encoder="libx264")
    assert e.value.code == Code.RENDER_TIMEOUT


def test_unknown_aspect_rejected(tmp_path: Path) -> None:
    with pytest.raises(ValueError, match="aspect"):
        render.render(recipe(), SRC, tmp_path / "clip.mp4", aspect="1:1", encoder="libx264")


def test_stack_puts_each_region_in_its_half() -> None:
    src = np.zeros((1080, 1920, 3), np.uint8)
    src[:, :960] = (0, 0, 255)  # left: red (BGR)
    src[:, 960:] = (255, 0, 0)  # right: blue
    span = {
        "from_ms": 0, "to_ms": 1000, "type": "stack",
        "top": {"x": 0.1, "y": 0.2, "w": 0.3, "h": 0.5}, "bottom": {"x": 0.6, "y": 0.2, "w": 0.3, "h": 0.5},
    }  # fmt: skip
    out = render.compose(src, span, (0.5, 0.5, 1.0), 1080, 1920)
    assert out.shape == (1920, 1080, 3)
    assert tuple(out[480, 540]) == (0, 0, 255) and tuple(out[1440, 540]) == (255, 0, 0)


def test_title_overlay_shows_only_in_its_range(tmp_path: Path) -> None:
    """Title card (plan M11 A2b): a light box under the top safe area while it is on, nothing after."""
    from naraclipper.core import captions

    title = {"type": "title", "text": "Kenapa gaji naik tapi tetap kurang?", "from_ms": 0, "to_ms": 1000}
    res = render.render(recipe(overlays=[title]), SRC, tmp_path / "t.mp4", encoder="libx264")
    card, y = captions.title(title["text"], 1080, 1920, "top_left", 0.12, 0.08)
    mid = y + card.height // 2

    def row_mean(at_s: float) -> float:
        buf = next(ffmpeg.frames(["-ss", str(at_s), "-i", str(res.video), "-frames:v", "1"], 1080, 1920, 60))
        frame = np.frombuffer(buf, np.uint8).reshape(1920, 1080, 3)
        return float(frame[mid, 540 - 300 : 540 + 300].mean())

    assert row_mean(0.5) > 150  # the light box (dark text covers a little of the row)
    assert abs(row_mean(0.5) - row_mean(3.0)) > 40
    assert card.height < 1920 // 4 and 0 < y < 1920 // 4


def test_title_card_wraps_and_centres() -> None:
    from naraclipper.core import captions

    long = "kata " * 60
    card, y = captions.title(long, 1080, 1920, "center", 0.12, 0.08)
    assert card.height <= 1920 // 2
    assert abs(y + card.height / 2 - 960) <= 2
