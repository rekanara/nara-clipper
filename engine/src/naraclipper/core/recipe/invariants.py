# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Cross-field recipe rules JSON Schema cannot express (PRD 5.5 invariants 1-2, 6.4 preset limits)."""

from typing import Any

from naraclipper.core.recipe.presets import PRESETS


def clip_duration_ms(recipe: dict[str, Any]) -> int:
    return sum(s["end_ms"] - s["start_ms"] for s in recipe["segments"])


def hook_parts(recipe: dict[str, Any]) -> list[dict[str, int]]:
    """The parts of the clip the hook plays first: its source range without what was cut from the clip."""
    h = recipe.get("hook")
    if not h:
        return []
    cut = ((max(s["start_ms"], h["start_ms"]), min(s["end_ms"], h["end_ms"])) for s in recipe["segments"])
    return [{"start_ms": a, "end_ms": b} for a, b in cut if b > a]


def video_duration_ms(recipe: dict[str, Any]) -> int:
    """The rendered length: the hook plus the clip."""
    return clip_duration_ms(recipe) + sum(s["end_ms"] - s["start_ms"] for s in hook_parts(recipe))


def check(r: dict[str, Any]) -> list[tuple[str, str]]:
    """(json pointer, message) for every broken rule. Assumes the recipe already passed the schema."""
    errs: list[tuple[str, str]] = []
    src_ms = r["source"]["duration_ms"]
    prev_end = -1
    for i, s in enumerate(r["segments"]):
        if s["end_ms"] <= s["start_ms"]:
            errs.append((f"/segments/{i}", "end_ms must be greater than start_ms"))
        if s["end_ms"] > src_ms:
            errs.append((f"/segments/{i}/end_ms", f"beyond the source duration ({src_ms} ms)"))
        if s["start_ms"] < prev_end:
            errs.append((f"/segments/{i}/start_ms", "segments must be in order and must not overlap"))
        prev_end = s["end_ms"]
    dur = clip_duration_ms(r)
    total = video_duration_ms(r)
    if r.get("hook") and total == dur:
        errs.append(("/hook", "the hook is not part of the clip"))

    def span(path: str, a: int, b: int | None) -> None:
        if b is not None and b < a:
            errs.append((path, "range ends before it starts"))
        if a > dur or (b is not None and b > dur):
            errs.append((path, f"outside the clip ({dur} ms)"))

    prev = 0
    for i, ly in enumerate(r.get("layout", [])):
        span(f"/layout/{i}", ly["from_ms"], ly["to_ms"])
        if ly["from_ms"] < prev:
            errs.append((f"/layout/{i}/from_ms", "layout spans must be in order and must not overlap"))
        prev = ly["to_ms"]
        if ly["type"] == "screen_facecam" and "facecam" not in ly:
            errs.append((f"/layout/{i}", "screen_facecam needs a facecam box"))
        if ly["type"] == "stack" and not ("top" in ly and "bottom" in ly):
            errs.append((f"/layout/{i}", "stack needs a top and a bottom box"))
    prev = 0
    for i, w in enumerate(r["captions"]["words"]):
        span(f"/captions/words/{i}", w["t0_ms"], w["t1_ms"])
        if w["t0_ms"] < prev:
            errs.append((f"/captions/words/{i}/t0_ms", "words must be in time order"))
        prev = w["t0_ms"]
    for i, o in enumerate(r.get("overlays", [])):
        span(f"/overlays/{i}", o["from_ms"], o["to_ms"])
    for i, b in enumerate(r.get("audio", {}).get("bleep", [])):
        span(f"/audio/bleep/{i}", b["start_ms"], b["end_ms"])

    aspects = [o["aspect"] for o in r["outputs"]]
    if len(set(aspects)) != len(aspects):
        errs.append(("/outputs", "each aspect may appear only once"))
    for i, o in enumerate(r["outputs"]):
        aw, ah = (int(x) for x in o["aspect"].split(":"))
        if o["width"] * ah != o["height"] * aw:
            errs.append((f"/outputs/{i}", f"{o['width']}x{o['height']} is not {o['aspect']}"))
        preset = PRESETS.get(o["preset"])
        if preset is None:
            errs.append((f"/outputs/{i}/preset", f"unknown preset, known: {sorted(PRESETS)}"))
        elif total > preset.max_duration_ms:
            errs.append(
                (f"/outputs/{i}/preset", f"clip is {total} ms, {o['preset']} allows {preset.max_duration_ms} ms")
            )
    for aspect, cam in r.get("camera", {}).items():
        if aspect not in aspects:
            errs.append((f"/camera/{aspect}", "camera path for an aspect that is not in outputs"))
        prev = -1
        for i, k in enumerate(cam["keyframes"]):
            if k["t_ms"] > dur or k["t_ms"] <= prev:
                errs.append(
                    (f"/camera/{aspect}/keyframes/{i}/t_ms", "keyframes must increase and stay inside the clip")
                )
            prev = k["t_ms"]
    return errs
