# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

from pathlib import Path

import numpy as np
import pytest
from conftest import MEDIA

from naraclipper.core import media, signals, vision
from naraclipper.core.vision import Box, box_at, link


def test_scene_cuts_on_fixture(yunet: Path) -> None:
    src = MEDIA / "scenes.mp4"
    info = media.probe(src)
    v = vision.analyze(src, info.width, info.height, info.duration_ms)
    assert len(v.cuts_ms) == 2
    assert abs(v.cuts_ms[0] - 2000) <= 40 and abs(v.cuts_ms[1] - 4000) <= 40
    assert [(s.start_ms, s.end_ms) for s in v.scenes] == [
        (0, v.cuts_ms[0]),
        (v.cuts_ms[0], v.cuts_ms[1]),
        (v.cuts_ms[1], 6000),
    ]
    assert v.tracks == []


def b(t: int, x: float, w: float = 0.2) -> Box:
    return Box(t, x, 0.3, w, 0.3, 0.9)


def test_link_follows_moving_face_and_splits_at_cut() -> None:
    samples = [[b(0, 0.10)], [b(200, 0.12)], [b(400, 0.14), b(400, 0.70)], [b(600, 0.16)], [b(800, 0.16)]]
    tracks = link(samples, cuts_ms=[700])
    assert [[x.t_ms for x in t.boxes] for t in tracks] == [[0, 200, 400, 600], [400], [800]]


def test_box_at_interpolates() -> None:
    tr = link([[b(0, 0.10)], [b(200, 0.20)]], [])[0]
    mid = box_at(tr, 100)
    assert mid is not None and mid.x == pytest.approx(0.15)
    assert box_at(tr, 300) is None


def test_summary_marks_screen_scenes() -> None:
    samples = [[b(0, 0.1)], []]
    edges = [(0, 0.01), (5000, 0.2)]
    tracks = link(samples, [4000])
    scenes = vision.summarize([4000], 8000, samples, edges, tracks)
    assert [(s.faces, s.dominant_track, s.screen) for s in scenes] == [(1, 0, False), (0, None, True)]


def test_signals_energy_and_pauses() -> None:
    audio = np.concatenate([np.full(16_000, 0.5, np.float32), np.zeros(16_000, np.float32)])
    s = signals.compute(audio, [(0, 1000)], 2000)
    assert len(s.energy_db) == 20
    assert s.energy_db[0] == pytest.approx(-6.0, abs=0.1) and s.energy_db[-1] == -90.0
    assert s.pauses == [(1000, 2000)]


def test_two_small_faces_on_a_busy_backdrop_are_not_a_screen() -> None:
    small = [Box(t, x, 0.3, 0.07, 0.12, 0.9) for t in (0, 200) for x in (0.2, 0.7)]
    samples = [[x for x in small if x.t_ms == t] for t in (0, 200)]
    scenes = vision.summarize([], 400, samples, [(0, 0.2), (200, 0.2)], link(samples, []))
    assert [(s.faces, s.screen) for s in scenes] == [(2, False)]
