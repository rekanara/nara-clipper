# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
from pathlib import Path
from typing import Any

import jsonschema
import pytest
from conftest import MEDIA, ROOT

from naraclipper import cli
from naraclipper.core import auto, render
from naraclipper.core.errors import Code, EngineError

MOMENTS_SCHEMA = json.loads((ROOT / "schema" / "moments" / "v1.schema.json").read_text())


@pytest.fixture
def offline(monkeypatch: pytest.MonkeyPatch, yunet: Path) -> None:
    monkeypatch.setenv("NARACLIPPER_OFFLINE", "1")  # models must come from the local cache


def test_auto_end_to_end_with_partial_failure(tmp_path: Path, offline: None, monkeypatch: pytest.MonkeyPatch) -> None:
    real = render.render
    calls: list[Path] = []

    def flaky(recipe: Any, source: Path, out: Path, *a: Any, **kw: Any) -> render.Result:
        calls.append(out)
        if out.name == "clip-02.mp4":
            raise EngineError(Code.RENDER_FAILED, "injected")
        return real(recipe, source, out, *a, **kw)

    monkeypatch.setattr(render, "render", flaky)
    out = tmp_path / "out"
    code = cli.main(
        [
            "auto",
            str(MEDIA / "scenes.mp4"),
            "--out",
            str(out),
            "--min",
            "2",
            "--max",
            "3",
            "--clips",
            "3",
            "--encoder",
            "libx264",
        ]
    )
    result = json.loads((out / "result.json").read_text())
    clips = result["clips"]
    assert code == 2 and len(clips) >= 2
    assert [c["status"] for c in clips if c["rank"] != 2] == ["READY"] * (len(clips) - 1)
    failed = clips[1]
    assert (failed["status"], failed["code"]) == ("FAILED", "E_RENDER_FAILED")
    assert (out / failed["recipe"]).exists()  # kept so the clip can be rendered again on its own
    for c in clips:
        if c["status"] == "READY":
            assert (out / c["video"]).stat().st_size > 0 and (out / c["srt"]).exists()
    assert {w["code"] for w in result["warnings"]} >= {"E_NO_SPEECH", "E_FACE_NONE"}

    # the failed clip renders on its own from its recipe
    assert (
        cli.main(
            [
                "render",
                str(out / failed["recipe"]),
                "--source",
                str(out / "analysis" / "work.mp4"),
                "--out",
                str(out / "retry.mp4"),
                "--encoder",
                "libx264",
            ]
        )
        == 0
    )


def test_moments_cli_output_matches_schema(tmp_path: Path, offline: None) -> None:
    res = auto.run(
        MEDIA / "scenes.mp4", tmp_path / "o", auto.Options(clips=1, min_ms=2000, max_ms=3000, encoder="libx264")
    )
    assert res.clips[0].status == "READY"
    assert (
        cli.main(
            ["moments", str(tmp_path / "o" / "analysis"), "--out", str(tmp_path / "m.json"), "--min", "2", "--max", "3"]
        )
        == 2
    )
    jsonschema.validate(json.loads((tmp_path / "m.json").read_text()), MOMENTS_SCHEMA)
