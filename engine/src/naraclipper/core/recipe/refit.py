# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Refit an edited recipe after its segments changed (plan M11 A5, job `recipe.refit`).

The editor sends the whole recipe already moved to the new segments: the parts it kept from the
previous version (`base`) carry the user's work (caption fixes, manual camera, layouts) in new clip
time. Only the parts of the new segments the base did not cover are new; for those the camera path,
layout and caption words come from the analysis, as for an automatic clip. Everything else (style,
position, overlays, meta) is the editor's.
"""

import copy
from pathlib import Path
from typing import Any

from naraclipper import __version__
from naraclipper.core.errors import Warning
from naraclipper.core.recipe import load
from naraclipper.core.recipe.build import build
from naraclipper.core.recipe.invariants import clip_duration_ms

Span = tuple[int, int]
PAUSE_MS = 2_500  # a restored part this short keeps the shot before it: a pause put back, not a new scene


def kept(segments: list[dict[str, int]], base: list[dict[str, int]]) -> list[Span]:
    """Clip-time ranges of `segments` whose source time the base segments also covered, merged."""
    out: list[Span] = []
    off = 0
    for g in segments:
        for bs in base:
            a0, a1 = max(g["start_ms"], bs["start_ms"]), min(g["end_ms"], bs["end_ms"])
            if a1 > a0:
                out.append((off + a0 - g["start_ms"], off + a1 - g["start_ms"]))
        off += g["end_ms"] - g["start_ms"]
    out.sort()
    merged: list[Span] = []
    for a, b in out:
        if merged and a <= merged[-1][1]:
            merged[-1] = (merged[-1][0], max(merged[-1][1], b))
        else:
            merged.append((a, b))
    return merged


def complement(spans: list[Span], dur: int) -> list[Span]:
    out, at = [], 0
    for a, b in spans:
        if a > at:
            out.append((at, a))
        at = max(at, b)
    if at < dur:
        out.append((at, dur))
    return out


def _inside(t: float, spans: list[Span]) -> bool:
    return any(a <= t < b for a, b in spans)


def _clip_spans(items: list[dict[str, Any]], spans: list[Span]) -> list[dict[str, Any]]:
    """Layout spans cut to the given clip-time ranges."""
    out = []
    for it in items:
        for a, b in spans:
            lo, hi = max(it["from_ms"], a), min(it["to_ms"], b)
            if hi > lo:
                out.append({**it, "from_ms": lo, "to_ms": hi})
    return out


def _join(items: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Ordered layout spans with touching identical neighbours merged."""
    out: list[dict[str, Any]] = []
    for it in sorted(items, key=lambda x: x["from_ms"]):
        prev = out[-1] if out else None
        same = prev and {k: v for k, v in prev.items() if k not in ("from_ms", "to_ms")} == {
            k: v for k, v in it.items() if k not in ("from_ms", "to_ms")
        }
        if prev and same and prev["to_ms"] == it["from_ms"]:
            prev["to_ms"] = it["to_ms"]
        else:
            out.append(dict(it))
    return out


def _keys(recipe_keys: list[dict[str, Any]], auto_keys: list[dict[str, Any]], old: list[Span], new: list[Span],
          dur: int) -> list[dict[str, Any]]:  # fmt: skip
    """Editor keyframes inside the kept ranges, automatic ones inside the new ranges, each range pinned at its
    edges so a straight line never runs from one side into the other."""
    from naraclipper.core.render import camera_at

    picked: dict[int, dict[str, Any]] = {}
    for keys, spans in ((recipe_keys, old), (auto_keys, new)):
        for a, b in spans:
            edge = [a, max(a, b - 1)]
            for t in edge:
                cx, cy, z = camera_at(keys, t)
                picked.setdefault(t, {"t_ms": t, "cx": cx, "cy": cy, "zoom": z})
            for k in keys:
                if a < k["t_ms"] < b - 1:
                    picked[k["t_ms"]] = dict(k)
    return [picked[t] for t in sorted(picked) if t <= dur]


def _fit(r: dict[str, Any], dur: int) -> None:
    """Whatever ran past a shortened clip (overlays, bleeps, layouts, keyframes) is cut at its end or dropped."""
    r["layout"] = _clip_spans(r.get("layout", []), [(0, dur)])
    for cam in r.get("camera", {}).values():
        cam["keyframes"] = [k for k in cam["keyframes"] if k["t_ms"] <= dur]
    r["overlays"] = [
        {**o, "to_ms": None if o["to_ms"] is None else min(o["to_ms"], dur)}
        for o in r.get("overlays", [])
        if o["from_ms"] < dur
    ]
    audio = r.get("audio")
    if audio and audio.get("bleep"):
        audio["bleep"] = [{**b, "end_ms": min(b["end_ms"], dur)} for b in audio["bleep"] if b["start_ms"] < dur]


def _short(s: Span, dur: int) -> bool:
    return s[1] - s[0] <= PAUSE_MS and s[0] > 0 and s[1] < dur


def kept_shots(old: list[Span], new: list[Span], dur: int) -> list[Span]:
    """The kept ranges plus the restored pauses between them, whose shot `_hold` filled in."""
    return sorted([*old, *(s for s in new if _short(s, dur))])


def _hold(r: dict[str, Any], spans: list[Span]) -> None:
    """Carry the camera and layout before each span through it."""
    from naraclipper.core.render import camera_at

    for a, b in spans:
        for cam in r.get("camera", {}).values():
            cx, cy, zoom = camera_at(cam["keyframes"], a - 1)
            held = [{"t_ms": t, "cx": cx, "cy": cy, "zoom": zoom} for t in dict.fromkeys((a, b - 1))]
            rest = [k for k in cam["keyframes"] if not a <= k["t_ms"] < b]
            cam["keyframes"] = sorted([*rest, *held], key=lambda k: k["t_ms"])
        before = next((ly for ly in r.get("layout", []) if ly["from_ms"] < a <= ly["to_ms"]), None)
        if before:
            r["layout"] = sorted(
                [*_clip_spans(r["layout"], complement([(a, b)], 1 << 40)), {**before, "from_ms": a, "to_ms": b}],
                key=lambda ly: ly["from_ms"],
            )


def refit(analysis: Path, recipe: dict[str, Any], base: dict[str, Any], layout: str = "auto"
          ) -> tuple[dict[str, Any], list[Warning]]:  # fmt: skip
    out = copy.deepcopy(recipe)
    aspect = out["outputs"][0]["aspect"]
    segs = out["segments"]
    dur = clip_duration_ms(out)
    _fit(out, dur)
    old = kept(segs, base["segments"])
    new = complement(old, dur)
    _hold(out, [s for s in new if _short(s, dur)])
    if not new:  # nothing new (only trimmed or cut): the editor's recipe is already complete
        out["provenance"] = {**out["provenance"], "created_by": "user", "engine_version": __version__}
        return load(out), []
    auto, warnings = build(
        analysis, segs, aspect, out["captions"]["style"], auto_frame=True, title=out["meta"]["title"],
        hashtags=out["meta"].get("hashtags"), language=out["meta"]["language"], layout=layout,
    )  # fmt: skip

    words = [w for w in out["captions"]["words"] if _inside(w["t0_ms"], old)]
    words += [w for w in auto["captions"]["words"] if _inside(w["t0_ms"], new)]
    out["captions"]["words"] = sorted(words, key=lambda w: (w["t0_ms"], w["t1_ms"]))

    shot = kept_shots(old, new, dur)
    new = complement(shot, dur)
    cam = out.get("camera", {}).get(aspect, {"mode": "track_face", "keyframes": []})
    auto_cam = auto["camera"][aspect]
    out["camera"] = {aspect: {
        "mode": "manual" if cam["mode"] == "manual" else "track_face",
        "keyframes": _keys(cam["keyframes"], auto_cam["keyframes"], shot, new, dur),
    }}  # fmt: skip

    out["layout"] = _join(_clip_spans(out.get("layout", []), shot) + _clip_spans(auto["layout"], new))
    out["provenance"] = {**out["provenance"], "created_by": "user", "engine_version": __version__}
    return load(out), warnings
