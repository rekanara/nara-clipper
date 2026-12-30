# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Move a recipe onto other segments of the same source (plan M15). The Python twin of `remap` in
fe/apps/admin/src/features/editor/model.ts: segments are source time, everything else is clip time.

The new segments must lie inside the old ones, but may repeat a part: that is how a hook plays first.
"""

from typing import Any

from naraclipper.core.recipe.invariants import hook_parts

Seg = dict[str, int]
Piece = tuple[int, int, int]  # new clip time [a, b), and what to add to get the old clip time


def pieces(old: list[Seg], new: list[Seg]) -> list[Piece]:
    out: list[Piece] = []
    n_off = 0
    for n in new:
        o_off = 0
        for o in old:
            s0, s1 = max(n["start_ms"], o["start_ms"]), min(n["end_ms"], o["end_ms"])
            if s1 > s0:
                a = n_off + s0 - n["start_ms"]
                out.append((a, a + s1 - s0, o_off + s0 - o["start_ms"] - a))
            o_off += o["end_ms"] - o["start_ms"]
        n_off += n["end_ms"] - n["start_ms"]
    return sorted(out)


def _ranges(ps: list[Piece], lo: int, hi: int) -> list[tuple[int, int]]:
    """Old clip range [lo, hi) in new clip time."""
    cut = ((max(lo, a + d) - d, min(hi, b + d) - d) for a, b, d in ps)
    return [(x, y) for x, y in cut if y > x]


def retime(recipe: dict[str, Any], segs: list[Seg]) -> dict[str, Any]:
    from naraclipper.core.render import camera_at

    ps = pieces(recipe["segments"], segs)
    dur = sum(s["end_ms"] - s["start_ms"] for s in segs)
    words = []
    for a, b, d in ps:
        for w in recipe["captions"]["words"]:
            if a + d <= w["t0_ms"] < b + d:
                t0 = w["t0_ms"] - d
                words.append({**w, "t0_ms": t0, "t1_ms": max(t0, min(w["t1_ms"] - d, b))})
    camera = {}
    for aspect, cam in recipe.get("camera", {}).items():
        keys: dict[int, dict[str, Any]] = {}
        for a, b, d in ps:  # pinned at both edges, so the path never slides across a cut
            for t in (a, max(a, b - 1)):
                cx, cy, zoom = camera_at(cam["keyframes"], t + d)
                keys.setdefault(t, {"t_ms": t, "cx": cx, "cy": cy, "zoom": zoom})
            keys |= {k["t_ms"] - d: {**k, "t_ms": k["t_ms"] - d} for k in cam["keyframes"] if a < k["t_ms"] - d < b - 1}
        camera[aspect] = {**cam, "keyframes": [keys[t] for t in sorted(keys)]}
    out = {
        **recipe,
        "segments": segs,
        "captions": {**recipe["captions"], "words": words},
        "camera": camera,
        "layout": sorted(
            (
                {**ly, "from_ms": x, "to_ms": y}
                for ly in recipe.get("layout", [])
                for x, y in _ranges(ps, ly["from_ms"], ly["to_ms"])
            ),
            key=lambda ly: ly["from_ms"],
        ),
        "overlays": [
            {**o, "to_ms": None if o["to_ms"] is None else min(o["to_ms"], dur)}
            for o in recipe.get("overlays", [])
            if o["from_ms"] < dur
        ],
    }
    if bleep := recipe.get("audio", {}).get("bleep"):
        spans = sorted(r for b in bleep for r in _ranges(ps, b["start_ms"], b["end_ms"]))
        out["audio"] = {**recipe["audio"], "bleep": [{"start_ms": x, "end_ms": y} for x, y in spans]}
    return out


def with_hook(recipe: dict[str, Any]) -> dict[str, Any]:
    """What is rendered: the hook's parts first, then the whole clip. Overlays keep their times, so a
    title card shows from the first frame."""
    parts = hook_parts(recipe)
    if not parts:
        return recipe
    out = retime(recipe, [*parts, *recipe["segments"]])
    return {**out, "overlays": recipe.get("overlays", []), "hook": None}
