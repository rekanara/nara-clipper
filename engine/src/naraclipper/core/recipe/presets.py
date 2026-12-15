# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Platform output presets (decision M2 A6). Durations change often: re-check before each release."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Preset:
    name: str
    width: int
    height: int
    fps: int
    max_duration_ms: int
    video_maxrate_kbps: int = 12_000
    audio_kbps: int = 192
    # Caption safe area as fractions of the frame kept clear of platform buttons/UI.
    safe_top: float = 0.12
    safe_bottom: float = 0.18
    safe_side: float = 0.08


MIN = 60_000
PRESETS = {
    p.name: p
    for p in (
        Preset("tiktok", 1080, 1920, 30, 10 * MIN),
        Preset("shorts", 1080, 1920, 30, 3 * MIN),
        Preset("reels", 1080, 1920, 30, 3 * MIN),
        Preset("square", 1080, 1080, 30, 10 * MIN, safe_top=0.08, safe_bottom=0.12),
        Preset("portrait", 1080, 1350, 30, 10 * MIN, safe_top=0.08, safe_bottom=0.14),
        Preset("landscape", 1920, 1080, 30, 60 * MIN, safe_top=0.06, safe_bottom=0.10, safe_side=0.05),
    )
}
