# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""recipe.refit (plan M11 A5): new parts come from the analysis, kept parts stay as the editor left them."""

import json
from pathlib import Path
from typing import Any

import pytest

from naraclipper.core.recipe import RecipeInvalid
from naraclipper.core.recipe.build import build
from naraclipper.core.recipe.refit import complement, kept, refit
from naraclipper.core.recipe.retime import retime
from naraclipper.worker import stage


@pytest.fixture
def analysis(tmp_path: Path) -> Path:
    work = {"duration_ms": 60_000, "width": 1920, "height": 1080, "fps": 30}
    (tmp_path / "media.json").write_text(json.dumps({"sha256": "ab" * 32, "work": work}))
    words = [{"t0_ms": t, "t1_ms": t + 300, "text": f"w{t}"} for t in range(0, 60_000, 500)]
    seg = {"start_ms": 0, "end_ms": 60_000, "text": "", "language": "id", "words": words}
    (tmp_path / "transcript.json").write_text(json.dumps({"languages": {"id": 1.0}, "segments": [seg]}))
    # One face drifting left to right: the automatic camera follows it.
    boxes = [{"t_ms": t, "x": 0.1 + 0.7 * t / 60_000, "y": 0.3, "w": 0.1, "h": 0.18, "score": 0.9}
             for t in range(0, 60_000, 200)]  # fmt: skip
    (tmp_path / "faces.json").write_text(json.dumps({"tracks": [{"id": 0, "boxes": boxes}]}))
    scene = {"start_ms": 0, "end_ms": 60_000, "faces": 1, "dominant_track": 0, "screen": False}
    (tmp_path / "scenes.json").write_text(json.dumps({"scenes": [scene]}))
    return tmp_path


def _base(analysis: Path) -> dict[str, Any]:
    r, _ = build(analysis, [{"start_ms": 10_000, "end_ms": 20_000}], auto_frame=True, title="t", moment_id="m1")
    r["captions"]["words"][0]["text"] = "FIXED"  # a caption the user corrected
    r["camera"]["9:16"] = {"mode": "manual", "keyframes": [{"t_ms": 0, "cx": 0.9, "cy": 0.5, "zoom": 1.0}]}
    return r


def test_kept_and_complement() -> None:
    base = [{"start_ms": 10_000, "end_ms": 20_000}]
    segs = [{"start_ms": 8_000, "end_ms": 14_000}, {"start_ms": 16_000, "end_ms": 25_000}]
    assert kept(segs, base) == [(2_000, 10_000)]  # 10-14 s and 16-20 s of the source, back to back
    assert complement([(2_000, 10_000)], 15_000) == [(0, 2_000), (10_000, 15_000)]


def test_extend_keeps_user_work_and_fills_the_new_part(analysis: Path) -> None:
    base = _base(analysis)
    edited = json.loads(json.dumps(base))
    edited["segments"] = [{"start_ms": 5_000, "end_ms": 20_000}]  # 5 s earlier
    for w in edited["captions"]["words"]:  # the editor moved its words to the new clip time
        w["t0_ms"] += 5_000
        w["t1_ms"] += 5_000
    edited["camera"]["9:16"]["keyframes"] = [{"t_ms": 5_000, "cx": 0.9, "cy": 0.5, "zoom": 1.0}]
    edited["layout"] = [{"from_ms": 5_000, "to_ms": 15_000, "type": "crop_follow"}]
    r, _ = refit(analysis, edited, base)
    words = r["captions"]["words"]
    assert words[0] == {"t0_ms": 0, "t1_ms": 300, "text": "w5000"}  # new part: from the transcript
    assert next(w for w in words if w["t0_ms"] == 5_000)["text"] == "FIXED"  # kept part: the user's fix
    assert [w["t0_ms"] for w in words] == sorted(w["t0_ms"] for w in words)
    cam = r["camera"]["9:16"]
    assert cam["mode"] == "manual"
    later = [k for k in cam["keyframes"] if k["t_ms"] >= 5_000]
    assert later and all(k["cx"] == 0.9 for k in later)  # the user's framing is untouched
    early = [k for k in cam["keyframes"] if k["t_ms"] < 5_000]
    assert early and all(k["cx"] < 0.5 for k in early)  # the face was on the left at 5-10 s
    assert r["layout"][0]["from_ms"] == 0 and r["layout"][-1]["to_ms"] == 15_000
    assert r["provenance"]["created_by"] == "user"


def test_cut_middle_needs_no_analysis(tmp_path: Path, analysis: Path) -> None:
    base = _base(analysis)
    edited = json.loads(json.dumps(base))
    edited["segments"] = [{"start_ms": 10_000, "end_ms": 12_000}, {"start_ms": 14_000, "end_ms": 20_000}]
    edited["captions"]["words"] = [w for w in edited["captions"]["words"] if w["t0_ms"] < 2_000] + [
        {**w, "t0_ms": w["t0_ms"] - 2_000, "t1_ms": w["t1_ms"] - 2_000}
        for w in edited["captions"]["words"]
        if w["t0_ms"] >= 4_000
    ]
    edited["overlays"] = [{"type": "title", "text": "Judul", "from_ms": 0, "to_ms": 9_500}]
    r, warns = refit(tmp_path, edited, base)  # empty dir: nothing new, so nothing is read
    assert r["captions"]["words"] == edited["captions"]["words"]
    assert r["overlays"][0]["to_ms"] == 8_000  # clipped to the shorter clip
    assert warns == []


def test_invalid_edit_is_rejected(analysis: Path) -> None:
    base = _base(analysis)
    edited = json.loads(json.dumps(base))
    edited["segments"] = [{"start_ms": 20_000, "end_ms": 10_000}]
    with pytest.raises(RecipeInvalid):
        refit(analysis, edited, base)


def test_stage_handler(analysis: Path, tmp_path: Path) -> None:
    base = _base(analysis)
    edited = json.loads(json.dumps(base))
    edited["segments"] = [{"start_ms": 10_000, "end_ms": 25_000}]  # 5 s longer
    out = stage.refit(analysis, tmp_path, {"recipe": edited, "base": base, "layout": "auto"})
    assert out["recipe"]["captions"]["words"][-1]["t0_ms"] > 10_000
    assert "recipe.refit" in stage.KINDS


def test_a_restored_pause_keeps_the_shot(analysis: Path) -> None:
    whole = _base(analysis)
    base = retime(whole, [{"start_ms": 10_000, "end_ms": 13_000}, {"start_ms": 14_000, "end_ms": 20_000}])
    base["layout"] = [{"from_ms": 0, "to_ms": 9_000, "type": "full_blur"}]
    edited = json.loads(json.dumps(base))
    edited["segments"] = whole["segments"]  # what the editor sends: the kept parts moved, the pause still empty
    edited["captions"]["words"] = [
        {**w, "t0_ms": w["t0_ms"] + d, "t1_ms": w["t1_ms"] + d}
        for w in base["captions"]["words"]
        for d in [1_000 if w["t0_ms"] >= 3_000 else 0]
    ]
    edited["layout"] = [{"from_ms": 0, "to_ms": 3_000, "type": "full_blur"},
                        {"from_ms": 4_000, "to_ms": 10_000, "type": "full_blur"}]  # fmt: skip
    r, _ = refit(analysis, edited, base)
    assert r["layout"] == [{"from_ms": 0, "to_ms": 10_000, "type": "full_blur"}]
    assert {k["cx"] for k in r["camera"]["9:16"]["keyframes"]} == {0.9}  # not the automatic camera's 0.2
    assert [w["t0_ms"] for w in r["captions"]["words"]] == [w["t0_ms"] for w in whole["captions"]["words"]]
