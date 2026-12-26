# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Automatic camera path and layout from face tracks (PRD 4.4, 6.4 reframe rules, decisions M3 A7-A8).

All positions are fractions of the source frame. Times are source ms unless named clip time.
"""

from dataclasses import dataclass
from itertools import combinations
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
FPS = 25  # active speaker scores per second (core.speaker)
MIN_SHOT_MS = 1500  # a speaker shot lasts at least this long (plan M8 A2)
FLIP_MS = 500  # shorter speaker changes are noise, not a turn
STACK_SWITCHES, STACK_WINDOW_MS, STACK_PAD_MS = 3, 10_000, 1000  # back-and-forth -> stack (plan M8 A4)
STACK_HEADROOM = 3.0  # stack region height in face heights
STACK_MAX_SCALE = 2.0  # never enlarge a stack region more than this: a small face would turn to mush
STACK_BOTH = 0.8  # share of a camera shot in which two faces must be on screen together

Shot = tuple[int, int, int]  # source from_ms, to_ms, track id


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
    shots: list[Shot] | None = None,
) -> list[dict[str, float]]:
    """Keyframes in clip time following the speaker (`shots`) or else the main face of each scene.

    Hard cuts at scene changes, speaker changes and segment joins.
    """
    tracks = faces["tracks"]
    by_id = {tr["id"]: tr for tr in tracks}
    cw = crop_width(sw, sh, ow, oh)
    keys: list[dict[str, float]] = []
    clip0 = 0
    for seg in segments:
        cx = cy = 0.5
        scene_k, shot_id, lost_ms, last_key = -1, -1, 0, -KEY_MS
        target: dict[str, Any] | None = None
        for t in range(seg["start_ms"], seg["end_ms"], STEP_MS):
            clip_t = clip0 + t - seg["start_ms"]
            k = _scene_at(scenes, t) if scenes else 0
            sid = next((tid for a, b, tid in shots or [] if a <= t < b), -1)
            cut = k != scene_k or sid != shot_id
            if cut:
                if scenes and k != scene_k and scene_k != -1:  # cut on the camera cut, not on the next step
                    clip_t = min(clip_t, clip0 + max(0, scenes[k]["start_ms"] - seg["start_ms"]))
                scene_k, shot_id = k, sid
                target = by_id.get(sid)
                end = scenes[k]["end_ms"] if scenes else seg["end_ms"]
                # The speaker is held across a camera cut, but this shot may not show them at all.
                if target is None or not any(t <= x["t_ms"] < end for x in target["boxes"]):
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
    if scene.get("faces", 0) >= 2:  # analyses made before vision knew this (plan M8): people, not a screen
        scene = {**scene, "screen": False}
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


# --- active speaker (plan M8) -------------------------------------------------------------------------------


def _runs(ids: list[int]) -> list[list[int]]:
    """[first frame, end frame, id] per run of equal ids."""
    out: list[list[int]] = []
    for i, x in enumerate(ids):
        if out and out[-1][2] == x:
            out[-1][1] = i + 1
        else:
            out.append([i, i + 1, x])
    return out


def speaker_turns(scores: dict[int, Any], a_ms: int) -> list[Shot]:
    """Who speaks when: the face with the highest logit above 0, held through pauses, flips < FLIP_MS ignored."""
    if not scores:
        return []
    ids = list(scores)
    import numpy as np

    m = np.stack([np.nan_to_num(np.asarray(scores[i], dtype=float), nan=-np.inf) for i in ids])
    best = m.argmax(0)
    active = [ids[b] if m[b, f] > 0 else -1 for f, b in enumerate(best)]
    first = next((x for x in active if x != -1), -1)
    if first == -1:
        return []
    held, cur = [], first
    for x in active:
        cur = x if x != -1 else cur
        held.append(cur)
    flip = FLIP_MS * FPS // 1000
    merged: list[list[int]] = []
    for r in _runs(held):
        if merged and (r[1] - r[0] < flip or r[2] == merged[-1][2]):
            merged[-1][1] = r[1]
        else:
            merged.append(r)
    return [(a_ms + r[0] * 1000 // FPS, a_ms + r[1] * 1000 // FPS, r[2]) for r in merged]


def speaker_shots(turns: list[Shot], b_ms: int) -> list[Shot]:
    """Turns merged so every shot lasts at least MIN_SHOT_MS: a short turn keeps the shot before it."""
    out: list[list[int]] = []
    for a, b, tid in turns:
        if out and (b - a < MIN_SHOT_MS or tid == out[-1][2] or a - out[-1][0] < MIN_SHOT_MS):
            out[-1][1] = b
        else:
            out.append([a, b, tid])
    if len(out) > 1 and out[0][1] - out[0][0] < MIN_SHOT_MS:  # a short first shot joins the next one
        out[1][0] = out.pop(0)[0]
    if out:
        out[-1][1] = b_ms
    return [(a, b, tid) for a, b, tid in out]


def stack_windows(turns: list[Shot], a_ms: int, b_ms: int) -> list[tuple[int, int]]:
    """Source ranges with >= STACK_SWITCHES speaker changes within STACK_WINDOW_MS (merged, padded)."""
    switches = [t[0] for t in turns[1:]]
    out: list[list[int]] = []
    for i in range(len(switches) - STACK_SWITCHES + 1):
        lo, hi = switches[i], switches[i + STACK_SWITCHES - 1]
        if hi - lo <= STACK_WINDOW_MS:
            lo, hi = max(a_ms, lo - STACK_PAD_MS), min(b_ms, hi + STACK_PAD_MS)
            if out and lo <= out[-1][1]:
                out[-1][1] = max(out[-1][1], hi)
            else:
                out.append([lo, hi])
    return [(lo, hi) for lo, hi in out]


def stack_rects(
    tracks: list[dict[str, Any]], a_ms: int, b_ms: int, sw: int, sh: int, ow: int, oh: int
) -> dict[str, dict[str, float]] | None:
    """Top and bottom source regions for the two faces seen most in a..b (left face on top)."""
    seen = []
    for tr in tracks:
        bs = [x for x in tr["boxes"] if a_ms <= x["t_ms"] < b_ms]
        if bs:
            seen.append((len(bs), tr["id"], bs))
    if len(seen) < 2:
        return None
    two = sorted(sorted(seen, key=lambda s: -s[0])[:2], key=lambda s: sorted(b["x"] for b in s[2])[len(s[2]) // 2])
    aspect = ow / (oh / 2)  # width / height of one half, in pixels
    rects = []
    for _, _, bs in two:
        med = {f: sorted(b[f] for b in bs)[len(bs) // 2] for f in ("x", "y", "w", "h")}
        hp = max(med["h"] * sh * STACK_HEADROOM, oh / 2 / STACK_MAX_SCALE)
        wp = hp * aspect
        if wp > sw:
            wp, hp = sw, sw / aspect
        if hp > sh:
            hp, wp = sh, sh * aspect
        cx, cy = (med["x"] + med["w"] / 2) * sw, (med["y"] + med["h"] / 2) * sh + 0.1 * hp
        x, y = min(max(cx - wp / 2, 0), sw - wp), min(max(cy - hp / 2, 0), sh - hp)
        rects.append({"x": round(x / sw, 4), "y": round(y / sh, 4), "w": round(wp / sw, 4), "h": round(hp / sh, 4)})
    return {"top": rects[0], "bottom": rects[1]}


def stack_parts(
    tracks: list[dict[str, Any]],
    scenes: list[dict[str, Any]],
    windows: list[tuple[int, int]],
    sw: int,
    sh: int,
    ow: int,
    oh: int,
) -> list[tuple[int, int, dict[str, dict[str, float]]]]:
    """The camera shots inside `windows` that show two faces at once, each with its own two regions.

    An edited podcast cuts between cameras: a close-up has one face, and the regions of another shot would
    show the same person twice or an empty wall.
    """
    out = []
    for lo, hi in windows:
        for s in scenes or [{"start_ms": lo, "end_ms": hi}]:
            a, b = max(lo, s["start_ms"]), min(hi, s["end_ms"])
            if b - a < MIN_SHOT_MS:
                continue
            here = [tr for tr in tracks if any(a <= x["t_ms"] < b for x in tr["boxes"])]
            times = range(a, b, 2 * STEP_MS)
            pairs: dict[tuple[int, int], int] = {}
            both = 0
            for t in times:
                on = [i for i, tr in enumerate(here) if box_at(tr, t)]
                both += len(on) >= 2
                for p in combinations(on, 2):
                    pairs[p] = pairs.get(p, 0) + 1
            if both < STACK_BOTH * len(times):
                continue
            i, j = max(pairs, key=lambda p: pairs[p])
            rects = stack_rects([here[i], here[j]], a, b, sw, sh, ow, oh)
            if rects:
                out.append((a, b, rects))
    return out


def plan_layout(
    mode: str,
    base: dict[str, Any],
    tracks: list[dict[str, Any]],
    seg: dict[str, int],
    turns: list[Shot],
    sw: int,
    sh: int,
    ow: int,
    oh: int,
    scenes: list[dict[str, Any]] | None = None,
) -> tuple[list[dict[str, Any]], list[Shot]]:
    """Layout spans (clip time) and speaker shots (source time) for a one-segment clip (plan M8 A3-A5).

    `base` is the fallback layout from the scene rules (PRD 6.4); only crop_follow clips with two or more
    faces change. `stack` needs a portrait output and both faces on screen; elsewhere it follows the speaker.
    """
    a, b = seg["start_ms"], seg["end_ms"]
    dur = b - a
    shots = speaker_shots(turns, b)
    if mode == "full":
        return [{"from_ms": 0, "to_ms": dur, "type": "full_blur"}], []
    if base["type"] != "crop_follow":
        return [base], shots
    if oh <= ow or mode == "speaker":
        return [base], shots
    windows = [(a, b)] if mode == "stack" else stack_windows(turns, a, b)
    spans: list[dict[str, Any]] = []
    t = 0
    for lo, hi, r in stack_parts(tracks, scenes or [], windows, sw, sh, ow, oh):
        if lo - a > t:
            spans.append({"from_ms": t, "to_ms": lo - a, "type": "crop_follow"})
        spans.append({"from_ms": lo - a, "to_ms": hi - a, "type": "stack", **r})
        t = hi - a
    if not spans:
        return [base], shots
    if t < dur:
        spans.append({"from_ms": t, "to_ms": dur, "type": "crop_follow"})
    return spans, shots
