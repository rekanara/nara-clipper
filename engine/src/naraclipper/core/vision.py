# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Scenes, face tracks, and a per-scene summary (PRD 6.4 `vision`).

Faces are detected with OpenCV YuNet on frames sampled at 5 fps (10 fps within 1 s of a scene cut),
linked into tracks by box overlap, and interpolated linearly between samples by `box_at`.
Coordinates are normalized to 0..1 of the frame.
"""

from dataclasses import asdict, dataclass, field
from pathlib import Path
from typing import Any

import cv2
import numpy as np

from naraclipper.core import ffmpeg, progress
from naraclipper.core.models import YUNET, fetch

cv2.utils.logging.setLogLevel(cv2.utils.logging.LOG_LEVEL_ERROR)

DETECT_WIDTH = 640
BASE_FPS, CUT_FPS = 5, 10


@dataclass
class Box:
    t_ms: int
    x: float
    y: float
    w: float
    h: float
    score: float


@dataclass
class Track:
    id: int
    boxes: list[Box] = field(default_factory=list)

    def area(self) -> float:
        return sum(b.w * b.h for b in self.boxes)


@dataclass
class Scene:
    start_ms: int
    end_ms: int
    faces: int  # typical number of faces visible at once (median over samples)
    dominant_track: int | None
    screen: bool  # looks like a screen / slides / gameplay rather than a person


@dataclass
class Vision:
    cuts_ms: list[int]
    scenes: list[Scene]
    tracks: list[Track]

    def scenes_json(self) -> dict[str, Any]:
        return {"cuts_ms": self.cuts_ms, "scenes": [asdict(s) for s in self.scenes]}

    def faces_json(self) -> dict[str, Any]:
        return {"sample_fps": BASE_FPS, "cut_fps": CUT_FPS, "tracks": [asdict(t) for t in self.tracks]}


def iou(a: Box, b: Box) -> float:
    ix = max(0.0, min(a.x + a.w, b.x + b.w) - max(a.x, b.x))
    iy = max(0.0, min(a.y + a.h, b.y + b.h) - max(a.y, b.y))
    inter = ix * iy
    return inter / (a.w * a.h + b.w * b.h - inter) if inter else 0.0


def link(samples: list[list[Box]], cuts_ms: list[int], max_gap_ms: int = 1000, min_iou: float = 0.3) -> list[Track]:
    """Greedy IoU tracker. A scene cut always ends every track."""
    tracks: list[Track] = []
    live: list[Track] = []
    for boxes in samples:
        if not boxes:
            continue
        t = boxes[0].t_ms
        live = [
            tr
            for tr in live
            if t - tr.boxes[-1].t_ms <= max_gap_ms and not any(tr.boxes[-1].t_ms < c <= t for c in cuts_ms)
        ]
        used: set[int] = set()
        for b in sorted(boxes, key=lambda b: -b.w * b.h):
            best = max((tr for tr in live if tr.id not in used), key=lambda tr: iou(tr.boxes[-1], b), default=None)
            if best is not None and iou(best.boxes[-1], b) >= min_iou:
                best.boxes.append(b)
                used.add(best.id)
            else:
                tr = Track(len(tracks), [b])
                tracks.append(tr)
                live.append(tr)
                used.add(tr.id)
    return tracks


def box_at(track: Track, t_ms: int) -> Box | None:
    """Linear interpolation between samples; None outside the track."""
    bs = track.boxes
    if not bs or t_ms < bs[0].t_ms or t_ms > bs[-1].t_ms:
        return None
    for a, b in zip(bs, bs[1:], strict=False):
        if a.t_ms <= t_ms <= b.t_ms:
            k = (t_ms - a.t_ms) / max(1, b.t_ms - a.t_ms)
            return Box(
                t_ms, *(getattr(a, f) + k * (getattr(b, f) - getattr(a, f)) for f in ("x", "y", "w", "h", "score"))
            )
    return bs[-1]


def _near_cut(t_ms: int, cuts_ms: list[int]) -> bool:
    return any(abs(t_ms - c) <= 1000 for c in cuts_ms)


def analyze(
    work: Path, width: int, height: int, duration_ms: int, scene_threshold: float = 10.0, min_score: float = 0.7
) -> Vision:
    timeout = max(600.0, duration_ms / 1000 * 2)
    cuts = ffmpeg.scene_cuts(work, scene_threshold, timeout)
    dw = min(DETECT_WIDTH, width) // 2 * 2
    dh = round(height * dw / width) // 2 * 2
    detector = cv2.FaceDetectorYN.create(str(fetch(YUNET)), "", (dw, dh), min_score)
    samples: list[list[Box]] = []
    edges: list[tuple[int, float]] = []
    step = 1000 // CUT_FPS
    args = ["-f", "mov", "-i", str(work), "-an", "-vf", f"fps={CUT_FPS},scale={dw}:{dh}"]
    for i, buf in enumerate(ffmpeg.frames(args, dw, dh, timeout)):
        t = i * step
        progress.report(t / duration_ms)
        if i % (CUT_FPS // BASE_FPS) and not _near_cut(t, cuts):
            continue
        img = np.frombuffer(buf, np.uint8).reshape(dh, dw, 3)
        _, found = detector.detect(img)
        rows = found if found is not None else []
        samples.append(
            [
                Box(t, float(r[0]) / dw, float(r[1]) / dh, float(r[2]) / dw, float(r[3]) / dh, round(float(r[14]), 3))
                for r in rows
            ]
        )
        gray = cv2.cvtColor(img, cv2.COLOR_BGR2GRAY)
        edges.append((t, float(np.count_nonzero(cv2.Canny(gray, 100, 200))) / gray.size))
    tracks = link(samples, cuts)
    for tr in tracks:
        for b in tr.boxes:
            b.x, b.y, b.w, b.h = (round(v, 4) for v in (b.x, b.y, b.w, b.h))
    return Vision(cuts, summarize(cuts, duration_ms, samples, edges, tracks), tracks)


def summarize(
    cuts: list[int],
    duration_ms: int,
    samples: list[list[Box]],
    edges: list[tuple[int, float]],
    tracks: list[Track],
    screen_edge_density: float = 0.08,
    small_face: float = 0.02,
) -> list[Scene]:
    bounds = [0, *cuts, duration_ms]
    out = []
    for a, b in zip(bounds, bounds[1:], strict=False):
        counts = [len(s) for s in samples if s and a <= s[0].t_ms < b] or [0]
        n_samples = sum(1 for t, _ in edges if a <= t < b) or 1
        faces = int(np.median(counts + [0] * (n_samples - len(counts))))
        inside = [Track(t.id, [x for x in t.boxes if a <= x.t_ms < b]) for t in tracks]
        dom = max((t for t in inside if t.boxes), key=Track.area, default=None)
        biggest = max((x.w * x.h for t in inside for x in t.boxes), default=0.0)
        density = [d for t, d in edges if a <= t < b]
        # Two or more faces at once are people in a room (a wide podcast shot on a busy backdrop), not a screen.
        busy = bool(density) and float(np.mean(density)) > screen_edge_density
        screen = faces < 2 and biggest < small_face and busy
        out.append(Scene(a, b, faces, dom.id if dom else None, screen))
    return out
