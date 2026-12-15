# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Active speaker scores per face track with LR-ASD (MIT, Junhua Liao; decision D51, plan M8 A1).

Input preparation follows the model's reference pipeline (LR-ASD Columbia_test.py at 1b6dcd2d):
face crops at 25 fps, square around the box centre shifted down by the crop scale, resized to 224, grayscale,
centre 112x112; 13 MFCC at 100 Hz (python_speech_features defaults) from 16 kHz audio at int16 scale.
The model returns one logit per video frame: above 0 means that face is speaking.
"""

from math import ceil, floor
from pathlib import Path
from typing import Any

import numpy as np
import numpy.typing as npt

from naraclipper.core import ffmpeg
from naraclipper.core.media import SAMPLE_RATE
from naraclipper.core.models import ASD, fetch

FPS = 25
CROP_SCALE = 0.40
WINDOW_S = 6  # the model scores windows of 1-6 s in the reference
MEDIAN = 13  # box smoothing, frames
DECODE_HEIGHT = 720
Floats = npt.NDArray[np.float32]


# --- audio features (python_speech_features.mfcc with its defaults) ------------------------------------------


def _mel_filters(nfilt: int = 26, nfft: int = 512, rate: int = SAMPLE_RATE) -> Floats:
    def hz2mel(hz: float) -> float:
        return float(2595 * np.log10(1 + hz / 700))

    mel = np.linspace(hz2mel(0), hz2mel(rate / 2), nfilt + 2)
    bins = np.floor((nfft + 1) * (700 * (10 ** (mel / 2595) - 1)) / rate).astype(int)
    fb = np.zeros((nfilt, nfft // 2 + 1), np.float64)
    for j in range(nfilt):
        a, b, c = bins[j], bins[j + 1], bins[j + 2]
        fb[j, a:b] = (np.arange(a, b) - a) / (b - a)
        fb[j, b:c] = (c - np.arange(b, c)) / (c - b)
    return fb.astype(np.float32)


def mfcc(audio: Floats, numcep: int = 13, nfft: int = 512, lifter: int = 22) -> Floats:
    """13 MFCC per 10 ms frame (25 ms windows) of 16 kHz mono float audio in -1..1."""
    sig = audio.astype(np.float64) * 32768  # the reference reads int16 WAV samples
    sig = np.append(sig[:1], sig[1:] - 0.97 * sig[:-1])
    flen, step = 400, 160
    n = 1 if len(sig) <= flen else 1 + ceil((len(sig) - flen) / step)
    sig = np.concatenate([sig, np.zeros((n - 1) * step + flen - len(sig))])
    idx = np.arange(flen)[None, :] + step * np.arange(n)[:, None]
    pow_spec = np.abs(np.fft.rfft(sig[idx], nfft)) ** 2 / nfft
    eps = np.finfo(float).eps
    energy = np.where(pow_spec.sum(1) == 0, eps, pow_spec.sum(1))
    feat = pow_spec @ _mel_filters(nfft=nfft).T.astype(np.float64)
    feat = np.log(np.where(feat == 0, eps, feat))
    k = np.arange(feat.shape[1])  # DCT-II, orthonormal
    basis = np.cos(np.pi * np.arange(numcep)[:, None] * (2 * k[None, :] + 1) / (2 * feat.shape[1]))
    scale = np.full(numcep, np.sqrt(2 / feat.shape[1]))
    scale[0] = np.sqrt(1 / feat.shape[1])
    cep = (feat @ basis.T) * scale
    cep *= 1 + (lifter / 2) * np.sin(np.pi * np.arange(numcep) / lifter)
    cep[:, 0] = np.log(energy)
    return np.asarray(cep, dtype=np.float32)


# --- face crops ---------------------------------------------------------------------------------------------


def _median(x: npt.NDArray[np.float64], k: int = MEDIAN) -> npt.NDArray[np.float64]:
    if len(x) < 2:
        return x
    k = min(k, len(x) - (1 - len(x) % 2))  # odd and no longer than the track
    pad = np.pad(x, k // 2, mode="edge")
    return np.median(np.lib.stride_tricks.sliding_window_view(pad, k), axis=1)


def crop(gray: npt.NDArray[np.uint8], cx: float, cy: float, s: float) -> npt.NDArray[np.uint8]:
    """112x112 face crop as in the reference: box half-size s around (cx, cy) in pixels."""
    import cv2

    pad = int(s * (1 + 2 * CROP_SCALE))
    big = np.pad(gray, pad, mode="constant", constant_values=110)
    my, mx = cy + pad, cx + pad
    face = big[
        int(my - s) : int(my + s * (1 + 2 * CROP_SCALE)),
        int(mx - s * (1 + CROP_SCALE)) : int(mx + s * (1 + CROP_SCALE)),
    ]
    big224 = cv2.resize(face, (224, 224))
    return np.ascontiguousarray(big224[56:168, 56:168], dtype=np.uint8)


# --- scoring ------------------------------------------------------------------------------------------------


def _box(track: dict[str, Any], t: int) -> tuple[float, float, float, float] | None:
    from naraclipper.core.reframe import box_at

    b = box_at(track, t)
    return None if b is None else (b.x, b.y, b.w, b.h)


def _runs(present: list[bool]) -> list[tuple[int, int]]:
    out, start = [], None
    for i, p in enumerate([*present, False]):
        if p and start is None:
            start = i
        elif not p and start is not None:
            out.append((start, i))
            start = None
    return out


class Scorer:
    """Loads the model once; `scores` runs it on the face tracks of one source range."""

    def __init__(self) -> None:
        import onnxruntime as ort

        opts = ort.SessionOptions()
        opts.log_severity_level = 3
        self.sess = ort.InferenceSession(str(fetch(ASD)), opts, providers=["CPUExecutionProvider"])

    def run(self, audio: Floats, video: npt.NDArray[np.uint8]) -> Floats:
        """Logits for T frames from 4T MFCC rows and T crops, in windows of WINDOW_S seconds."""
        starts = list(range(0, len(video), WINDOW_S * FPS))
        if len(starts) > 1 and len(video) - starts[-1] < FPS:  # a tail under 1 s joins the window before
            starts.pop()
        ends = [*starts[1:], len(video)]
        parts = [self._one(audio[4 * a : 4 * b], video[a:b]) for a, b in zip(starts, ends, strict=True)]
        return np.concatenate(parts) if parts else np.zeros(0, np.float32)

    def _one(self, a: Floats, v: npt.NDArray[np.uint8]) -> Floats:
        t = min(len(v), len(a) // 4)
        res = self.sess.run(None, {"audio": a[None, : 4 * t], "video": v[None, :t].astype(np.float32)})[0]
        return np.pad(res.astype(np.float32), (0, len(v) - t), mode="edge") if t else np.zeros(len(v), np.float32)

    def scores(
        self, work: Path, tracks: list[dict[str, Any]], a_ms: int, b_ms: int, width: int, height: int
    ) -> dict[int, Floats]:
        """Per track id: one logit per 1/25 s from a_ms (NaN where the track has no face)."""
        n = max(1, round((b_ms - a_ms) * FPS / 1000))
        times = [a_ms + round(i * 1000 / FPS) for i in range(n)]
        boxes = {tr["id"]: [_box(tr, t) for t in times] for tr in tracks}
        boxes = {k: v for k, v in boxes.items() if any(x is not None for x in v)}
        if not boxes:
            return {}
        dh = min(height, DECODE_HEIGHT)
        dw = round(width * dh / height / 2) * 2
        frames = np.empty((n, dh, dw), np.uint8)
        args = ["-ss", f"{a_ms / 1000:.3f}", "-i", str(work), "-vf", f"fps={FPS},scale={dw}:{dh},format=gray"]
        args += ["-frames:v", str(n), "-f", "rawvideo", "-pix_fmt", "gray", "-"]
        raw = ffmpeg.run_bytes(args, timeout=max(120.0, n / 5))
        got = min(n, len(raw) // (dw * dh))
        frames[:got] = np.frombuffer(raw[: got * dw * dh], np.uint8).reshape(got, dh, dw)
        frames[got:] = frames[got - 1] if got else 0
        pcm = ffmpeg.run_bytes(
            ["-ss", f"{a_ms / 1000:.3f}", "-t", f"{n / FPS:.3f}", "-i", str(work), "-map", "0:a:0", "-ac", "1",
             "-ar", str(SAMPLE_RATE), "-f", "f32le", "-"],
            timeout=120,
        )  # fmt: skip
        audio = mfcc(np.frombuffer(pcm, np.float32))
        audio = np.pad(audio, ((0, max(0, 4 * n - len(audio))), (0, 0)), mode="edge")[: 4 * n]
        out: dict[int, Floats] = {}
        for tid, bs in boxes.items():
            res = np.full(n, np.nan, np.float32)
            for lo, hi in _runs([b is not None for b in bs]):
                run = [b for b in bs[lo:hi] if b is not None]
                cx = _median(np.array([(b[0] + b[2] / 2) * dw for b in run]))
                cy = _median(np.array([(b[1] + b[3] / 2) * dh for b in run]))
                s = _median(np.array([max(b[2] * dw, b[3] * dh) / 2 for b in run]))
                crops = np.stack([crop(frames[lo + i], cx[i], cy[i], s[i]) for i in range(hi - lo)])
                logits = self.run(audio[4 * lo : 4 * hi], crops)
                res[lo:hi] = np.convolve(np.pad(logits, 2, mode="edge"), np.ones(5) / 5, mode="valid")  # ±2 frames
            out[tid] = res
        return out


def frame_of(t_ms: int, a_ms: int) -> int:
    return max(0, floor((t_ms - a_ms) * FPS / 1000))
