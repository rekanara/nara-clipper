# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import subprocess
from pathlib import Path

import numpy as np
import pytest
from conftest import MEDIA

from naraclipper.core import ffmpeg, media
from naraclipper.core.errors import Code, EngineError


def ff(*args: str) -> None:
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *args], check=True)


@pytest.mark.parametrize(
    ("name", "size", "rotation", "tracks"),
    [
        ("scenes", (320, 180), 0, 1),
        ("rotated", (180, 320), 90, 1),
        ("vfr", (320, 180), 0, 1),
        ("no-audio", (320, 180), 0, 0),
    ],
)
def test_probe(name: str, size: tuple[int, int], rotation: int, tracks: int) -> None:
    info = media.probe(MEDIA / f"{name}.mp4")
    assert (info.width, info.height) == size
    assert info.rotation == rotation
    assert len(info.audio_tracks) == tracks


@pytest.mark.parametrize(
    "body",
    [
        b"this is not a video\n",
        b"#EXTM3U\n#EXTINF:1,\nhttp://169.254.169.254/latest\n",
        b"ffconcat version 1.0\nfile /etc/passwd\n",
        b"",
    ],
)
def test_untrusted_text_files_rejected(tmp_path: Path, body: bytes) -> None:
    p = tmp_path / "video.mp4"
    p.write_bytes(body)
    with pytest.raises(EngineError) as e:
        media.probe(p)
    assert e.value.code == Code.MEDIA_UNSUPPORTED


def test_normalize_applies_rotation_and_constant_fps(tmp_path: Path) -> None:
    for name, size, fps in [("rotated", (180, 320), 30), ("vfr", (320, 180), 24)]:
        src = MEDIA / f"{name}.mp4"
        info = media.probe(src)
        assert media.normalize(src, info, info.audio_tracks[0], tmp_path / f"{name}.mp4") == []
        out = media.probe(tmp_path / f"{name}.mp4")
        assert (out.width, out.height, out.rotation, out.fps) == (*size, 0, fps)
        assert abs(out.duration_ms - info.duration_ms) <= 100


def test_normalize_adds_silent_track_when_no_audio(tmp_path: Path) -> None:
    src = MEDIA / "no-audio.mp4"
    media.normalize(src, media.probe(src), None, tmp_path / "w.mp4")
    out = media.probe(tmp_path / "w.mp4")
    assert len(out.audio_tracks) == 1
    assert float(np.abs(media.decode_audio(tmp_path / "w.mp4")).max()) == 0.0


def test_truncated_file_continues_with_warning(tmp_path: Path) -> None:
    mkv = tmp_path / "full.mkv"
    ff("-i", str(MEDIA / "scenes.mp4"), "-c", "copy", str(mkv))
    broken = tmp_path / "broken.mkv"
    data = mkv.read_bytes()
    broken.write_bytes(data[: len(data) * 6 // 10])
    info = media.probe(broken)
    info.duration_ms = 6000  # the header of a cut file can still claim the full length
    warnings = media.normalize(broken, info, info.audio_tracks[0], tmp_path / "w.mp4")
    assert [w.code for w in warnings] == [Code.MEDIA_CORRUPT]


def test_pick_audio_track_prefers_speech(tmp_path: Path) -> None:
    two = tmp_path / "two.mkv"
    ff(
        "-f",
        "lavfi",
        "-i",
        "testsrc2=s=160x90:r=10:d=2",
        "-f",
        "lavfi",
        "-i",
        "sine=f=200:d=2",
        "-f",
        "lavfi",
        "-i",
        "sine=f=900:d=2",
        "-map",
        "0",
        "-map",
        "1",
        "-map",
        "2",
        "-c:v",
        "libx264",
        "-c:a",
        "aac",
        str(two),
    )
    info = media.probe(two)
    assert len(info.audio_tracks) == 2
    calls = iter([100, 900])  # pretend the second track holds more speech
    assert media.pick_audio_track(two, info, lambda _audio: next(calls)) == info.audio_tracks[1]


def test_hdr_without_zscale_warns(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(ffmpeg, "has_filter", lambda _name: False)
    src = MEDIA / "scenes.mp4"
    info = media.probe(src)
    info.hdr = True
    warnings = media.normalize(src, info, info.audio_tracks[0], tmp_path / "w.mp4")
    assert [w.code for w in warnings] == [Code.HDR_NOT_TONEMAPPED]


def test_target_fps() -> None:
    assert [media.target_fps(f) for f in (23.976, 22.88, 29.97, 48, 59.94, 0)] == [24, 24, 30, 50, 60, 30]
