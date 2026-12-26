# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

from collections.abc import Callable
from typing import Any

import numpy as np

from naraclipper.core.errors import Code
from naraclipper.core.reframe import (
    camera_path,
    layout,
    plan_layout,
    speaker_shots,
    speaker_turns,
    stack_rects,
    stack_windows,
)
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


def logits(spans: list[tuple[int, int, float]], secs: int) -> np.ndarray:
    """25 fps logits: `value` in [a s, b s), -2 elsewhere."""
    out = np.full(secs * 25, -2.0)
    for a, b, v in spans:
        out[a * 25 : b * 25] = v
    return out


def test_speaker_turns_follow_the_face_that_speaks_not_the_biggest() -> None:
    # Face 1 (big, silent listener) and face 2 (small, talking); 2 answers briefly at 6 s for 0.3 s noise.
    scores = {1: logits([(10, 14, 2.0)], 20), 2: logits([(0, 10, 1.5), (14, 20, 1.0)], 20)}
    scores[1][150:157] = 3.0  # 0.28 s flip: noise
    turns = speaker_turns(scores, 1000)
    assert turns == [(1000, 11000, 2), (11000, 15000, 1), (15000, 21000, 2)]
    tracks = [track(1, 0, 22000, lambda t: 0.2, w=0.14), track(2, 0, 22000, lambda t: 0.7, w=0.08)]
    keys = camera_path(
        {"tracks": tracks},
        [scene(0, 22000, faces=2)],
        [{"start_ms": 1000, "end_ms": 21000}],
        SW,
        SH,
        OW,
        OH,
        speaker_shots(turns, 21000),
    )
    cx = [camera_at(keys, t * 1000)[0] for t in (1, 11, 17)]  # clip time: speaker 2, 1, 2
    assert cx[0] > 0.7 and cx[1] < 0.3 and cx[2] > 0.7  # the speaker's face, not the biggest one


def test_silence_holds_the_last_speaker_and_nobody_speaking_means_no_turns() -> None:
    scores = {1: logits([(0, 3, 1.0)], 10), 2: logits([], 10)}
    assert speaker_turns(scores, 0) == [(0, 10000, 1)]
    assert speaker_turns({1: logits([], 5)}, 0) == []


def test_short_turns_keep_the_shot_for_at_least_1_5_s() -> None:
    turns = [(0, 4000, 1), (4000, 5000, 2), (5000, 9000, 1), (9000, 9800, 2), (9800, 12000, 1)]
    assert speaker_shots(turns, 12000) == [(0, 12000, 1)]
    assert speaker_shots([(0, 4000, 1), (4000, 8000, 2)], 9000) == [(0, 4000, 1), (4000, 9000, 2)]


def test_back_and_forth_becomes_a_stack_window() -> None:
    turns = [(0, 8000, 1), (8000, 10000, 2), (10000, 12000, 1), (12000, 14000, 2), (14000, 30000, 1)]
    assert stack_windows(turns, 0, 30000) == [(7000, 15000)]
    assert stack_windows([(0, 8000, 1), (8000, 20000, 2), (20000, 30000, 1)], 0, 30000) == []


def test_plan_layout_modes() -> None:
    tracks = [track(1, 0, 30000, lambda t: 0.7, w=0.08), track(2, 0, 30000, lambda t: 0.2, w=0.12)]
    seg = {"start_ms": 0, "end_ms": 30000}
    base = {"from_ms": 0, "to_ms": 30000, "type": "crop_follow"}
    turns = [(0, 8000, 1), (8000, 10000, 2), (10000, 12000, 1), (12000, 14000, 2), (14000, 30000, 1)]
    spans, shots = plan_layout("auto", base, tracks, seg, turns, SW, SH, OW, OH)
    assert [(s["type"], s["from_ms"], s["to_ms"]) for s in spans] == [
        ("crop_follow", 0, 7000),
        ("stack", 7000, 15000),
        ("crop_follow", 15000, 30000),
    ]
    stack = spans[1]
    assert stack["top"]["x"] < 0.5 < stack["bottom"]["x"]  # the left face on top
    for r in (stack["top"], stack["bottom"]):  # each half keeps the output's half aspect (1080 x 960)
        assert abs(r["w"] * SW / (r["h"] * SH) - OW / (OH / 2)) < 0.01
        assert r["x"] >= 0 and r["x"] + r["w"] <= 1.0001 and r["y"] >= 0 and r["y"] + r["h"] <= 1.0001
    assert shots
    assert plan_layout("speaker", base, tracks, seg, turns, SW, SH, OW, OH)[0] == [base]
    assert plan_layout("stack", base, tracks, seg, turns, SW, SH, OW, OH)[0][0]["type"] == "stack"
    assert plan_layout("stack", base, tracks, seg, turns, SW, SH, 1920, 1080)[0] == [base]  # landscape: no stack
    assert plan_layout("full", base, tracks, seg, turns, SW, SH, OW, OH)[0][0]["type"] == "full_blur"
    facecam = {**base, "type": "screen_facecam", "facecam": {"x": 0, "y": 0, "w": 0.1, "h": 0.1}}
    assert plan_layout("stack", facecam, tracks, seg, turns, SW, SH, OW, OH)[0] == [facecam]


def test_a_stack_needs_both_faces_in_the_same_camera_shot() -> None:
    # Edited podcast: close-up of A, wide shot of both, close-up of B, a wide shot too short to stack.
    cuts = [0, 6000, 12000, 18000, 19000]
    scenes = [scene(x, y, faces=1) for x, y in zip(cuts, cuts[1:], strict=False)]
    tracks = [
        track(1, 0, 6000, lambda t: 0.5, w=0.14),
        track(2, 6000, 12000, lambda t: 0.2, w=0.08),
        track(3, 6000, 12000, lambda t: 0.7, w=0.08),
        track(4, 12000, 18000, lambda t: 0.5, w=0.14),
        track(5, 18000, 19000, lambda t: 0.2, w=0.08),
        track(6, 18000, 19000, lambda t: 0.7, w=0.08),
    ]
    seg, base = {"start_ms": 0, "end_ms": 19000}, {"from_ms": 0, "to_ms": 19000, "type": "crop_follow"}
    turns = [(0, 6000, 1), (6000, 9000, 2), (9000, 12000, 3), (12000, 19000, 4)]
    for mode in ("auto", "stack"):
        spans, _ = plan_layout(mode, base, tracks, seg, turns, SW, SH, OW, OH, scenes)
        assert [(s["type"], s["from_ms"], s["to_ms"]) for s in spans] == [
            ("crop_follow", 0, 6000),
            ("stack", 6000, 12000),
            ("crop_follow", 12000, 19000),
        ]
        assert spans[1]["top"]["x"] < 0.3 < spans[1]["bottom"]["x"]
    close = [t for t in tracks if t["id"] in (1, 4)]
    assert plan_layout("stack", base, close, seg, turns, SW, SH, OW, OH, scenes)[0] == [base]


def test_the_camera_drops_a_speaker_the_new_shot_does_not_show() -> None:
    # Face 1 keeps the turn over the cut at 5 s, but the new shot shows only face 2, on the right.
    tracks = [track(1, 0, 5000, lambda t: 0.2, w=0.1), track(2, 5000, 10000, lambda t: 0.75, w=0.1)]
    keys = camera_path(
        {"tracks": tracks},
        [scene(0, 5000, faces=1), scene(5000, 10000, faces=1)],
        [{"start_ms": 0, "end_ms": 10000}],
        SW,
        SH,
        OW,
        OH,
        [(0, 10000, 1)],
    )
    assert camera_at(keys, 3000)[0] < 0.4 and camera_at(keys, 6000)[0] > 0.7


def test_the_camera_cuts_exactly_on_the_shot_change() -> None:
    # The cut is between two 100 ms steps: no frame of the new shot may use the old position.
    tracks = [track(1, 0, 5040, lambda t: 0.2, w=0.1), track(2, 5040, 10000, lambda t: 0.75, w=0.1)]
    seg = [{"start_ms": 0, "end_ms": 10000}]
    keys = camera_path({"tracks": tracks}, [scene(0, 5040), scene(5040, 10000)], seg, SW, SH, OW, OH)
    assert camera_at(keys, 5039)[0] < 0.4 and camera_at(keys, 5040)[0] > 0.7


def test_two_small_faces_on_a_busy_backdrop_are_a_podcast_not_a_screen() -> None:
    tracks = [track(1, 0, 30000, lambda t: 0.2, w=0.07), track(2, 0, 30000, lambda t: 0.7, w=0.06)]
    span, warns = layout(
        {"tracks": tracks}, [scene(0, 30000, faces=2, screen=True)], [{"start_ms": 0, "end_ms": 30000}], 30000
    )
    assert span["type"] == "crop_follow" and not warns


def test_a_small_face_is_not_blown_up_in_a_stack() -> None:
    def track(i: int, x: float) -> dict[str, Any]:
        return {"id": i, "boxes": [{"t_ms": 0, "x": x, "y": 0.4, "w": 0.03, "h": 0.06, "score": 0.9}]}

    r = stack_rects([track(1, 0.2), track(2, 0.7)], 0, 1000, 1920, 1080, 1080, 1920)
    assert r is not None and all(960 / (r[k]["h"] * 1080) <= 2.001 for k in ("top", "bottom"))
