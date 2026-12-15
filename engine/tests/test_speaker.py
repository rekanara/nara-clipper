# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

from typing import Any

import numpy as np

from naraclipper.core.speaker import FPS, Scorer, crop, mfcc


def test_mfcc_matches_python_speech_features() -> None:
    # Reference row from python_speech_features 0.6 mfcc(x * 32768, 16000, numcep=13, winlen=0.025, winstep=0.01).
    t = np.arange(1600) / 16000
    x = (0.1 * np.sin(2 * np.pi * 440 * t) + 0.05 * np.sin(2 * np.pi * 1700 * t)).astype(np.float32)
    got = mfcc(x)
    ref = [18.793, 15.3103, -20.3761, -3.6892, 13.9058, -24.8077, -58.148, -21.2895, 27.6843, 18.2477, -4.1596,
           13.721, 31.2761]  # fmt: skip
    assert got.shape == (9, 13)
    assert np.allclose(got[3], ref, atol=1e-3)


def test_crop_is_the_reference_face_window() -> None:
    gray = np.zeros((400, 600), np.uint8)
    gray[150:250, 250:350] = 200  # a 100 px "face" centred at (300, 200)
    face = crop(gray, 300, 200, 50)
    assert face.shape == (112, 112) and face.dtype == np.uint8
    assert face[40, 56] == 200  # the face sits a little above the centre (the window extends down to the chin)
    edge = crop(gray, 5, 5, 50)  # beyond the frame: padded with 110 like the reference
    assert edge[0, 0] == 110


class FakeSession:
    def __init__(self) -> None:
        self.calls: list[int] = []

    def run(self, _: Any, feeds: dict[str, np.ndarray]) -> list[np.ndarray]:
        a, v = feeds["audio"], feeds["video"]
        assert a.shape[1] == 4 * v.shape[1]
        self.calls.append(v.shape[1])
        return [v.mean(axis=(0, 2, 3)) / 100]


def test_scores_in_six_second_windows_and_a_short_tail_joins_the_last() -> None:
    s = Scorer.__new__(Scorer)
    s.sess = FakeSession()
    n = 6 * FPS * 2 + 10  # 12.4 s
    video = np.full((n, 112, 112), 150, np.uint8)
    out = s.run(np.zeros((4 * n, 13), np.float32), video)
    assert out.shape == (n,) and np.allclose(out, 1.5)
    assert s.sess.calls == [150, 160]
