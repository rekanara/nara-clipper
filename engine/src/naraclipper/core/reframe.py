# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Automatic camera path and layout from face tracks (PRD 4.4, 6.4 reframe rules, decisions M3 A7-A8).

All positions are fractions of the source frame. Times are source ms unless named clip time.
"""

from dataclasses import dataclass
from typing import Any

from naraclipper.core.errors import Code, Warning

STEP_MS = 100  # simulation step
KEY_MS = 500  # at most 2 keyframes per second
DEADZONE, SPEED = 0.06, 0.25  # fraction of source width; width per second
WEAK_DEADZONE, WEAK_SPEED = 0.12, 0.08  # low detection confidence (PRD 6.4)
WEAK_SCORE = 0.7
HOLD_MS = 1000  # keep the last position this long when the face is lost
MAX_GAP_MS = 1000  # face box interpolation bridges gaps up to this
MAX_FACE_CUT = 0.10
SMALL_FACE = 0.04  # area fraction: a facecam, not a presenter


@dataclass(frozen=True)
class FaceBox:
    x: float
    y: float
    w: float
    h: float
    score: float


def box_at(track: dict[str, Any], t: int) -> FaceBox | None:
    boxes = track["boxes"]
    if t < boxes[0]["t_ms"] - MAX_GAP_MS or t > boxes[-1]["t_ms"] + MAX_GAP_MS:
        return None
    after = next((k for k, b in enumerate(boxes) if b["t_ms"] >= t), None)
    if after is None:
        b = boxes[-1]
        return FaceBox(b["x"], b["y"], b["w"], b["h"], b["score"])
    if after == 0 or boxes[after]["t_ms"] == t:
        b = boxes[after]
        return FaceBox(b["x"], b["y"], b["w"], b["h"], b["score"])
    a, b = boxes[after - 1], boxes[after]
    if b["t_ms"] - a["t_ms"] > MAX_GAP_MS:
        return None
    u = (t - a["t_ms"]) / (b["t_ms"] - a["t_ms"])
    return FaceBox(*(a[f] + (b[f] - a[f]) * u for f in ("x", "y", "w", "h", "score")))


def _scene_at(scenes: list[dict[str, Any]], t: int) -> int:
    return next((k for k, s in enumerate(scenes) if s["start_ms"] <= t < s["end_ms"]), len(scenes) - 1)


def _target_track(
    tracks: list[dict[str, Any]], scene: dict[str, Any], a: int = 0, b: int = 2**62
) -> dict[str, Any] | None:
    """The largest face in the scene between a and b (no lip/speaker data before Phase 2).

    a..b is the clip's own window: a long scene (a static podcast is one scene) can hold faces that never
    appear in the clip, and picking one of those left the camera centred on the backdrop.
    """
    lo, hi = max(scene["start_ms"], a), min(scene["end_ms"], b)
    best, best_area = None, 0.0
    for tr in tracks:
        inside = [x for x in tr["boxes"] if lo <= x["t_ms"] < hi]
        if inside:
            area = sum(x["w"] * x["h"] for x in inside) / len(inside) * min(1.0, len(inside) / 3)
            if area > best_area:
                best, best_area = tr, area
    return best


def crop_width(sw: int, sh: int, ow: int, oh: int) -> float:
    """Crop width as a fraction of the source width at zoom 1 (same rule as the renderer)."""
    aspect = ow / oh
    return (sh * aspect if sw / sh > aspect else sw) / sw


def keep_face(cx: float, face: FaceBox, cw: float) -> float:
    """Shift cx so at most MAX_FACE_CUT of the face is outside the crop; the renderer clamps to the frame."""
    if face.w >= cw:
        return face.x + face.w / 2
    lo = face.x + face.w * (1 - MAX_FACE_CUT) - cw / 2  # crop left edge may not pass this...
    hi = face.x + face.w * MAX_FACE_CUT + cw / 2  # ...nor the right edge come before this
    return min(max(cx, lo), hi)


def camera_path(
    faces: dict[str, Any],
    scenes: list[dict[str, Any]],
    segments: list[dict[str, int]],
    sw: int,
    sh: int,
    ow: int,
    oh: int,
) -> list[dict[str, float]]:
    """Keyframes in clip time following the main face; hard cuts at scene changes and segment joins."""
    tracks = faces["tracks"]
    cw = crop_width(sw, sh, ow, oh)
    keys: list[dict[str, float]] = []
    clip0 = 0
    for seg in segments:
        cx = cy = 0.5
        scene_k, lost_ms, last_key = -1, 0, -KEY_MS
        target: dict[str, Any] | None = None
        for t in range(seg["start_ms"], seg["end_ms"], STEP_MS):
            clip_t = clip0 + t - seg["start_ms"]
            k = _scene_at(scenes, t) if scenes else 0
            cut = k != scene_k
            if cut:
                scene_k = k
                target = _target_track(tracks, scenes[k], seg["start_ms"], seg["end_ms"]) if scenes else None
            face = box_at(target, t) if target else None
            if face is None:
                lost_ms = lost_ms + STEP_MS if not cut else HOLD_MS + 1
                want_x, want_y = (0.5, 0.5) if lost_ms > HOLD_MS else (cx, cy)
            else:
                lost_ms = 0
                want_x, want_y = face.x + face.w / 2, face.y + face.h / 2
            if cut:
                if keys and clip_t > 0:
                    keys.append({"t_ms": clip_t - 1, "cx": keys[-1]["cx"], "cy": keys[-1]["cy"], "zoom": 1.0})
                cx, cy = want_x, want_y
            else:
                weak = face is not None and face.score < WEAK_SCORE
                dz, speed = (WEAK_DEADZONE, WEAK_SPEED) if weak else (DEADZONE, SPEED)
                step = speed * STEP_MS / 1000
                for axis, want in (("x", want_x), ("y", want_y)):
                    cur = cx if axis == "x" else cy
                    d = want - cur
                    if abs(d) > dz or face is None:
                        cur += max(-step, min(step, d))
                    if axis == "x":
                        cx = cur
                    else:
                        cy = cur
            if face is not None:
                cx = keep_face(cx, face, cw)
            if cut or clip_t - last_key >= KEY_MS:
                keys.append(
                    {
                        "t_ms": clip_t,
                        "cx": round(min(max(cx, 0.0), 1.0), 4),
                        "cy": round(min(max(cy, 0.0), 1.0), 4),
                        "zoom": 1.0,
                    }
                )
                last_key = clip_t
        clip0 += seg["end_ms"] - seg["start_ms"]
    return _dedupe(keys)


def _dedupe(keys: list[dict[str, float]]) -> list[dict[str, float]]:
    """Strictly increasing t; drop middle points of flat runs."""
    out: list[dict[str, float]] = []
    for k in keys:
        if out and k["t_ms"] <= out[-1]["t_ms"]:
            continue
        if len(out) >= 2 and all(out[-1][f] == out[-2][f] == k[f] for f in ("cx", "cy")):
            out[-1] = k
            continue
        out.append(k)
    return out


def layout(
    faces: dict[str, Any], scenes: list[dict[str, Any]], segments: list[dict[str, int]], clip_ms: int
) -> tuple[dict[str, Any], list[Warning]]:
    """One layout span for the whole clip from its dominant scene (PRD 6.4 reframe fallback rules)."""

    def overlap(s: dict[str, Any]) -> int:
        return sum(max(0, min(s["end_ms"], g["end_ms"]) - max(s["start_ms"], g["start_ms"])) for g in segments)

    span: dict[str, Any] = {"from_ms": 0, "to_ms": clip_ms, "type": "crop_follow"}
    if not scenes:
        return span | {"type": "full_blur"}, [
            Warning(Code.FACE_NONE, "no scene data: full frame with blurred background")
        ]
    scene = max(scenes, key=overlap)
    a, b = min(g["start_ms"] for g in segments), max(g["end_ms"] for g in segments)
    track = _target_track(faces["tracks"], scene, a, b)
    if scene["screen"] and track is not None:
        lo, hi = max(scene["start_ms"], a), min(scene["end_ms"], b)
        boxes = [x for x in track["boxes"] if lo <= x["t_ms"] < hi]
        area = sum(b["w"] * b["h"] for b in boxes) / len(boxes)
        if area < SMALL_FACE:
            fx = sum(b["x"] + b["w"] / 2 for b in boxes) / len(boxes)
            fy = sum(b["y"] + b["h"] / 2 for b in boxes) / len(boxes)
            w = min(1.0, max(b["w"] for b in boxes) * 2.5)
            h = min(1.0, max(b["h"] for b in boxes) * 2.5)
            x, y = min(max(fx - w / 2, 0.0), 1 - w), min(max(fy - h / 2, 0.0), 1 - h)
            cam = {"x": round(x, 4), "y": round(y, 4), "w": round(w, 4), "h": round(h, 4)}
            return span | {"type": "screen_facecam", "facecam": cam}, []
    if track is None:
        return span | {"type": "full_blur"}, [
            Warning(Code.FACE_NONE, "no face in the clip: full frame with blurred background")
        ]
    if scene["screen"]:
        return span | {"type": "full_blur"}, []
    return span, []
