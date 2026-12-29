# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Pauses, fillers and the opening hook (plan M15)."""

import copy
import json
from dataclasses import asdict
from pathlib import Path
from typing import Any

from naraclipper.core import tighten
from naraclipper.core.moments.hook import suggest
from naraclipper.core.moments.sentences import Sentence
from naraclipper.core.recipe import validate
from naraclipper.core.recipe.invariants import clip_duration_ms, hook_parts, video_duration_ms
from naraclipper.core.recipe.retime import retime, with_hook

EXAMPLES = Path(__file__).parents[2] / "schema" / "recipe" / "examples"


def _recipe() -> dict[str, Any]:
    r: dict[str, Any] = json.loads((EXAMPLES / "valid" / "minimal.json").read_text())
    words = [{"t0_ms": t, "t1_ms": t + 400, "text": f"w{t}"} for t in range(0, 10_000, 500)]
    r["source"]["duration_ms"] = 60_000
    r["segments"] = [{"start_ms": 20_000, "end_ms": 30_000}]
    r["captions"]["words"] = words
    aspect = r["outputs"][0]["aspect"]
    keys = [{"t_ms": 0, "cx": 0.0, "cy": 0.5, "zoom": 1.0}, {"t_ms": 10_000, "cx": 1.0, "cy": 0.5, "zoom": 1.0}]
    r["camera"] = {aspect: {"mode": "track_face", "keyframes": keys}}
    r["layout"] = [
        {"from_ms": 0, "to_ms": 5_000, "type": "crop_follow"},
        {"from_ms": 5_000, "to_ms": 10_000, "type": "full_blur"},
    ]
    r["overlays"] = [{"type": "title", "text": "T", "from_ms": 0, "to_ms": 3_000}]
    return r


def test_cuts_quiet_pauses_and_fillers_but_only_flags_sound() -> None:
    x = json.loads((EXAMPLES / "tighten.json").read_text())
    cuts = tighten.find(x["words"], x["energy_db"], x["hop_ms"], x["segments"])
    assert [asdict(c) for c in cuts] == x["cuts"]
    assert tighten.keep(x["segments"], cuts) == x["kept"]


def test_tighten_stays_over_the_shortest_length() -> None:
    x = json.loads((EXAMPLES / "tighten.json").read_text())
    r = {**_recipe(), "segments": x["segments"]}
    transcript = {"segments": [{"words": x["words"]}]}
    assert tighten.tighten(r, transcript, x)["segments"] == x["kept"]
    # 6.6 s with cuts of 850 and 475 ms: only the longer one fits, or none.
    assert clip_duration_ms(tighten.tighten(r, transcript, x, 5_500)) == 5_750
    assert tighten.tighten(r, transcript, x, 6_200) == r


def test_retime_moves_everything_and_same_segments_change_nothing() -> None:
    r = _recipe()
    same = retime(r, r["segments"])
    assert {**same, "camera": 0} == {**r, "camera": 0}
    out = retime(r, [{"start_ms": 20_000, "end_ms": 22_000}, {"start_ms": 24_000, "end_ms": 30_000}])
    assert validate(out) == []
    assert [w["text"] for w in out["captions"]["words"]][3:5] == ["w1500", "w4000"]
    assert out["captions"]["words"][4]["t0_ms"] == 2_000
    assert [(ly["from_ms"], ly["to_ms"]) for ly in out["layout"]] == [(0, 2_000), (2_000, 3_000), (3_000, 8_000)]
    cam = next(iter(out["camera"].values()))["keyframes"]
    at = {k["t_ms"]: round(k["cx"], 2) for k in cam}
    assert at[1_999] == 0.2 and at[2_000] == 0.4  # a jump at the cut, not a slide


def test_hook_plays_first_without_what_was_cut() -> None:
    r = _recipe()
    r["segments"] = [{"start_ms": 20_000, "end_ms": 26_000}, {"start_ms": 27_000, "end_ms": 31_000}]
    r["hook"] = {"start_ms": 25_000, "end_ms": 28_000}
    assert validate(r) == []
    assert hook_parts(r) == [{"start_ms": 25_000, "end_ms": 26_000}, {"start_ms": 27_000, "end_ms": 28_000}]
    before = copy.deepcopy(r)
    out = with_hook(r)
    assert r == before
    assert clip_duration_ms(out) == video_duration_ms(r) == 12_000
    words = out["captions"]["words"]
    assert [w["text"] for w in words[:5]] == ["w5000", "w5500", "w6000", "w6500", "w0"]
    assert [w["t0_ms"] for w in words] == sorted(w["t0_ms"] for w in words)
    assert out["layout"][0]["type"] == "full_blur" and out["layout"][1]["from_ms"] == 1_000
    assert out["overlays"] == r["overlays"]  # the title still starts at 0
    r["hook"] = {"start_ms": 26_000, "end_ms": 27_000}  # its words were cut from the clip
    assert [e.path for e in validate(r)] == ["/hook"]


def test_hook_suggestion() -> None:
    def s(i: int, a: int, b: int, text: str) -> Sentence:
        return Sentence(i, a, b, text, "id")

    sents = [
        s(0, 0, 3_000, "Kenapa jarumnya patah?"),
        s(1, 5_000, 8_000, "Ternyata ada susuk di pipinya."),
        s(2, 8_050, 11_000, "Gue ganti jarum, patah lagi."),
        s(3, 11_500, 19_000, "Rahasia yang tidak pernah diceritakan siapa pun di rumah sakit itu."),
    ]
    got = suggest(sents, 0, 20_000, "gue ganti jarum patah lagi")
    assert got == {"start_ms": 8_000, "end_ms": 11_100, "text": "Gue ganti jarum, patah lagi."}
    assert (suggest(sents, 0, 20_000) or {})["text"].startswith("Ternyata")  # no quote: trigger words
    assert suggest(sents[:1], 0, 20_000) is None  # the clip opens with it anyway
