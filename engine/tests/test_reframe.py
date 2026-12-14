# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

from collections.abc import Callable
from typing import Any

from naraclipper.core.errors import Code
from naraclipper.core.reframe import camera_path, layout
from naraclipper.core.render import camera_at, crop_rect

SW, SH, OW, OH = 1920, 1080, 1080, 1920


def track(tid: int, t0: int, t1: int, x: Callable[[int], float], w: float = 0.1, score: float = 0.9) -> dict[str, Any]:
    boxes = [{"t_ms": t, "x": x(t), "y": 0.3, "w": w, "h": w * 1.8, "score": score} for t in range(t0, t1, 200)]
    return {"id": tid, "boxes": boxes}


def scene(a: int, b: int, faces: int = 1, screen: bool = False) -> dict[str, Any]:
    return {"start_ms": a, "end_ms": b, "faces": faces, "dominant_track": 0, "screen": screen}


def face_inside_ratio(keys: list[dict[str, float]], tracks: list[dict[str, Any]], seg_ms: int) -> float:
    """Share of 30 fps frames where the tracked face is at least 90% inside the crop."""
    ok = total = 0
    for f in range(seg_ms * 30 // 1000):
        t = f * 1000 / 30
        box = next((b for tr in tracks for b in tr["boxes"] if abs(b["t_ms"] - t) <= 100), None)
        if box is None:
            continue
        x, _, w = crop_rect(SW, SH, OW, OH, *camera_at(keys, t))
        fx0, fx1 = box["x"] * SW, (box["x"] + box["w"]) * SW
        visible = max(0.0, min(fx1, x + w) - max(fx0, x)) / (fx1 - fx0)
        ok += visible >= 0.9
        total += 1
    return ok / total


def test_follows_moving_face_and_cuts_hard_at_scene_change() -> None:
    tracks = [
        track(0, 0, 10_000, lambda t: 0.1 + 0.07 * t / 1000),  # walks left -> right
        track(1, 10_000, 20_000, lambda t: 0.15),
    ]
    scenes = [scene(0, 10_000), scene(10_000, 20_000)]
    keys = camera_path({"tracks": tracks}, scenes, [{"start_ms": 0, "end_ms": 20_000}], SW, SH, OW, OH)
    assert face_inside_ratio(keys, tracks, 20_000) >= 0.95
    ts = [k["t_ms"] for k in keys]
    assert ts == sorted(set(ts))
    assert len(keys) <= 2 * 20 + 4  # <= 2 keyframes per second plus cut pairs
    before, after = next(k for k in keys if k["t_ms"] == 9_999), next(k for k in keys if k["t_ms"] == 10_000)
    assert before["cx"] > 0.6 and abs(after["cx"] - 0.2) < 0.01  # hard cut, no pan across the cut


def test_largest_of_three_faces() -> None:
    tracks = [
        track(0, 0, 5000, lambda t: 0.1, 0.05),
        track(1, 0, 5000, lambda t: 0.6, 0.15),
        track(2, 0, 5000, lambda t: 0.85, 0.08),
    ]
    keys = camera_path({"tracks": tracks}, [scene(0, 5000, 3)], [{"start_ms": 0, "end_ms": 5000}], SW, SH, OW, OH)
    assert all(abs(k["cx"] - 0.675) < 0.02 for k in keys)


def test_face_is_picked_from_the_clip_not_the_whole_scene() -> None:
    # One long scene (a static podcast): a big face early on, only a smaller one during the clip.
    tracks = [track(0, 0, 10_000, lambda t: 0.45, 0.2), track(1, 20_000, 40_000, lambda t: 0.75, 0.08)]
    seg = {"start_ms": 25_000, "end_ms": 35_000}
    keys = camera_path({"tracks": tracks}, [scene(0, 60_000, 2)], [seg], SW, SH, OW, OH)
    assert all(abs(k["cx"] - 0.79) < 0.02 for k in keys)
    span, warnings = layout({"tracks": tracks}, [scene(0, 60_000, 2)], [seg], 10_000)
    assert span["type"] == "crop_follow" and warnings == []


def test_low_confidence_pans_slowly() -> None:
    # 1:1 output: the crop is wide enough that the "face not cut > 10%" rule (which wins over speed) stays idle.
    tracks = [track(0, 0, 10_000, lambda t: 0.2 if t < 3000 else 0.36, score=0.5)]
    keys = camera_path({"tracks": tracks}, [scene(0, 10_000)], [{"start_ms": 0, "end_ms": 10_000}], SW, SH, 1080, 1080)
    speeds = [abs(b["cx"] - a["cx"]) / ((b["t_ms"] - a["t_ms"]) / 1000) for a, b in zip(keys, keys[1:], strict=False)]
    assert max(speeds) <= 0.08 + 1e-3
    assert keys[-1]["cx"] > keys[0]["cx"]  # it does move eventually


def test_no_face_centres_and_uses_blur_layout() -> None:
    keys = camera_path({"tracks": []}, [scene(0, 5000, 0)], [{"start_ms": 0, "end_ms": 5000}], SW, SH, OW, OH)
    assert {(k["cx"], k["cy"]) for k in keys} == {(0.5, 0.5)}
    span, warns = layout({"tracks": []}, [scene(0, 5000, 0)], [{"start_ms": 0, "end_ms": 5000}], 5000)
    assert span["type"] == "full_blur" and [w.code for w in warns] == [Code.FACE_NONE]


def test_screen_with_small_face_gets_facecam() -> None:
    tracks = [track(0, 0, 5000, lambda t: 0.85, 0.06)]
    span, warns = layout({"tracks": tracks}, [scene(0, 5000, 1, screen=True)], [{"start_ms": 0, "end_ms": 5000}], 5000)
    cam = span["facecam"]
    assert span["type"] == "screen_facecam" and warns == []
    assert cam["x"] <= 0.88 <= cam["x"] + cam["w"] and cam["x"] >= 0 and cam["x"] + cam["w"] <= 1


def test_presenter_face_crops_and_screen_without_face_blurs() -> None:
    seg = [{"start_ms": 0, "end_ms": 5000}]
    span, _ = layout({"tracks": [track(0, 0, 5000, lambda t: 0.4, 0.2)]}, [scene(0, 5000)], seg, 5000)
    assert span["type"] == "crop_follow"
    span, _ = layout({"tracks": []}, [scene(0, 5000, 0, screen=True)], seg, 5000)
    assert span["type"] == "full_blur"


def test_multi_segment_clip_time() -> None:
    tracks = [track(0, 0, 30_000, lambda t: 0.7)]
    segs = [{"start_ms": 1000, "end_ms": 4000}, {"start_ms": 20_000, "end_ms": 22_000}]
    keys = camera_path({"tracks": tracks}, [scene(0, 30_000)], segs, SW, SH, OW, OH)
    assert keys[0]["t_ms"] == 0 and keys[-1]["t_ms"] < 5000
