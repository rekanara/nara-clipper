# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Offline moment scoring (decision M3 A6): audio energy, speech density, trigger words, long pauses."""

import re
from collections import Counter
from dataclasses import dataclass
from typing import Any

import numpy as np

from naraclipper.core.moments.sentences import Sentence

# Hook words that tend to start or carry a good short clip (id + en). Lower case, no punctuation.
TRIGGERS = set(
    """ternyata rahasia kenapa mengapa jangan penting masalah sebenarnya jujur gila parah pertama
    kesalahan terbesar intinya kuncinya bayangkan percaya tahu nggak gak tidak pernah selalu harus
    duit uang gaji juta miliar ribu persen secret never always mistake why truth biggest""".split()  # noqa: SIM905
)
STOP = set(
    """yang dan di ke dari ini itu dengan untuk pada adalah ada juga tidak nggak gak aku saya kamu kita kami
    mereka dia ya kan sih aja jadi tapi kalau karena atau sudah udah lagi bisa akan mau apa gitu gini
    banget nya lah dong deh kok terus the a an and or of to in is it that this you we they for on are
    be was with as at so but just like have""".split()  # noqa: SIM905
)
WORD = re.compile(r"[^\W_]+", re.UNICODE)


def words(text: str) -> list[str]:
    return [w.lower() for w in WORD.findall(text)]


@dataclass(frozen=True)
class Features:
    energy_db: float
    words_per_s: float
    triggers: float
    pause_ms: int


def features(s: list[Sentence], i: int, j: int, signals: dict[str, Any]) -> Features:
    a, b = s[i].start_ms, s[j].end_ms
    hop = signals["hop_ms"]
    e = signals["energy_db"][a // hop : max(a // hop + 1, b // hop)]
    toks = [w for k in range(i, j + 1) for w in words(s[k].text)]
    trig = sum(t in TRIGGERS for t in toks) + sum("?" in s[k].text for k in range(i, j + 1))
    trig += sum(any(ch.isdigit() for ch in s[k].text) for k in range(i, j + 1))
    pause = sum(min(pe, b) - max(ps, a) for ps, pe in signals["pauses"] if pe > a and ps < b)
    dur_s = max((b - a) / 1000, 0.001)
    return Features(float(np.mean(e)) if len(e) else -90.0, len(toks) / dur_s, trig / dur_s * 10, pause)


def scores(feats: list[Features]) -> list[float]:
    """0..100 per window, relative to the other windows of the same video."""
    if not feats:
        return []
    m = np.array([[f.energy_db, f.words_per_s, f.triggers, -f.pause_ms] for f in feats], dtype=np.float64)
    std = m.std(axis=0)
    z = (m - m.mean(axis=0)) / np.where(std > 0, std, 1)
    raw = z @ np.array([0.35, 0.25, 0.3, 0.1])
    return [round(float(100 / (1 + np.exp(-x))), 1) for x in raw]


def _clip(text: str, limit: int) -> str:
    t = text.strip()
    return t if len(t) <= limit else t[: limit - 1].rsplit(" ", 1)[0] + "…"


def title(s: list[Sentence], i: int, j: int, limit: int = 60, taken: frozenset[str] = frozenset()) -> str:
    """Strongest sentence in i..j, skipping sentences whose title (lowercased) is already taken."""
    ks = [k for k in range(i, j + 1) if _clip(s[k].text, limit).lower() not in taken] or list(range(i, j + 1))
    best = max(ks, key=lambda k: (sum(w in TRIGGERS for w in words(s[k].text)), len(s[k].text)))
    return _clip(s[best].text, limit)


def hashtags(s: list[Sentence], i: int, j: int, n: int = 3) -> list[str]:
    c = Counter(
        w for k in range(i, j + 1) for w in words(s[k].text) if len(w) >= 4 and w not in STOP and not w.isdigit()
    )
    return [f"#{w}" for w, _ in c.most_common(n)]
