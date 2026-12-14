# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Audio signals for moment selection: RMS energy per 100 ms and pauses (PRD 4.2, 6.4 `signals`)."""

from dataclasses import dataclass
from typing import Any

import numpy as np

from naraclipper.core.media import SAMPLE_RATE
from naraclipper.core.transcribe import Audio, Span

HOP_MS = 100


@dataclass
class Signals:
    hop_ms: int
    energy_db: list[float]  # one value per hop, dBFS, floor -90
    pauses: list[Span]  # gaps between speech regions >= min_pause_ms

    def to_json(self) -> dict[str, Any]:
        return {"hop_ms": self.hop_ms, "energy_db": self.energy_db, "pauses": [list(p) for p in self.pauses]}


def compute(audio: Audio, speech: list[Span], duration_ms: int, min_pause_ms: int = 300) -> Signals:
    hop = SAMPLE_RATE * HOP_MS // 1000
    n = len(audio) // hop
    frames = audio[: n * hop].reshape(n, hop) if n else np.zeros((0, hop), dtype=np.float32)
    rms = np.sqrt(np.mean(np.square(frames, dtype=np.float64), axis=1)) if n else np.zeros(0)
    db = np.maximum(20 * np.log10(np.maximum(rms, 1e-12)), -90.0)
    edges = [0, *[t for s in speech for t in s], duration_ms]
    gaps = [(edges[i], edges[i + 1]) for i in range(0, len(edges) - 1, 2)]
    return Signals(HOP_MS, [round(float(v), 1) for v in db], [g for g in gaps if g[1] - g[0] >= min_pause_ms])
