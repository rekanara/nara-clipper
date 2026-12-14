# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
from pathlib import Path

import pytest
from conftest import MEDIA, ROOT
from jsonschema import Draft202012Validator
from test_transcribe import FakeAdapter

from naraclipper import cli
from naraclipper.core.analyze import run
from naraclipper.core.errors import Code

SCHEMA = json.loads((ROOT / "schema/analysis/v1.schema.json").read_text())
FILES = ["media", "transcript", "scenes", "faces", "signals", "warnings"]


def validate(out: Path) -> None:
    for name in FILES:
        data = json.loads((out / f"{name}.json").read_text())
        errors = list(Draft202012Validator({**SCHEMA, "$ref": f"#/$defs/{name}"}).iter_errors(data))
        assert not errors, f"{name}.json: {[e.message for e in errors]}"


def test_analyze_fixture_outputs_match_schema(tmp_path: Path, yunet: Path) -> None:
    res = run(MEDIA / "scenes.mp4", tmp_path / "out", adapter=FakeAdapter())
    validate(res.out_dir)
    assert (res.out_dir / "work.mp4").exists() and (res.out_dir / "proxy.mp4").exists()
    # A test tone is not speech: VAD finds none, so whisper never runs and nothing can be hallucinated.
    assert {w.code for w in res.warnings} == {Code.NO_SPEECH, Code.FACE_NONE}
    assert json.loads((res.out_dir / "transcript.json").read_text())["segments"] == []


def test_cli_exit_codes(tmp_path: Path, yunet: Path, capsys: pytest.CaptureFixture[str]) -> None:
    bad = tmp_path / "bad.mp4"
    bad.write_text("not a video")
    assert cli.main(["analyze", str(bad), "--out", str(tmp_path / "o1"), "--json"]) == 10
    assert json.loads(capsys.readouterr().out)["code"] == "E_MEDIA_UNSUPPORTED"
    assert cli.main(["analyze", str(MEDIA / "no-audio.mp4"), "--out", str(tmp_path / "o2")]) == 2
