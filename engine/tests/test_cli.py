# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
from pathlib import Path

import pytest
from conftest import MEDIA

from naraclipper import __version__, cli


def test_version(capsys: pytest.CaptureFixture[str]) -> None:
    with pytest.raises(SystemExit) as exit_info:
        cli.main(["--version"])
    assert exit_info.value.code == 0
    assert __version__ in capsys.readouterr().out


def test_doctor_reports_missing_ffmpeg(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(cli, "ffmpeg_major", lambda: None)
    assert cli.main(["doctor"]) == 1


def test_doctor_rejects_old_ffmpeg(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(cli, "ffmpeg_major", lambda: 5)
    assert cli.main(["doctor"]) == 1


def test_doctor_ok(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(cli, "ffmpeg_major", lambda: 7)
    assert cli.main(["doctor"]) == 0


def test_recipe_new_then_render(tmp_path: Path) -> None:
    work = {"duration_ms": 6000, "width": 320, "height": 180, "fps": 25}
    (tmp_path / "media.json").write_text(json.dumps({"sha256": "ab" * 32, "work": work}))
    words = [{"t0_ms": t, "t1_ms": t + 300, "text": "halo", "prob": 1, "aligned": True} for t in range(0, 6000, 400)]
    seg = {"start_ms": 0, "end_ms": 6000, "text": "", "language": "id", "words": words}
    (tmp_path / "transcript.json").write_text(json.dumps({"languages": {"id": 1.0}, "segments": [seg]}))
    recipe = tmp_path / "clip.json"
    assert (
        cli.main(
            ["recipe", "new", str(tmp_path), "--start", "1", "--end", "3", "--style", "bersih", "--out", str(recipe)]
        )
        == 0
    )
    out = tmp_path / "clip.mp4"
    args = ["render", str(recipe), "--source", str(MEDIA / "scenes.mp4"), "--out", str(out), "--encoder", "libx264"]
    assert cli.main(args) == 0
    assert out.stat().st_size > 0 and out.with_suffix(".srt").read_text().startswith("1\n")
    bad = json.loads(recipe.read_text()) | {"segments": [{"start_ms": 5000, "end_ms": 9000}]}
    recipe.write_text(json.dumps(bad))
    assert cli.main(args) == 1  # RECIPE_INVALID


def test_doctor_checks(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    import io

    from naraclipper.cli import checks as doctor

    assert doctor.llm_check(None).status == "ok"
    assert doctor.llm_check("gemini").status == "fail"
    assert doctor.llm_check("openai:qwen3, gemini").status == "fail"  # the worst entry of a chain decides
    assert doctor.llm_check("openai:a,openai:b@http://h/v1").status == "ok"

    assert doctor.disk_check(tmp_path / "missing" / "dir").status in {"ok", "warn"}

    class Resp(io.BytesIO):
        def __enter__(self) -> "Resp":
            return self

        def __exit__(self, *a: object) -> None:
            pass

    ok = doctor.server_check("https://x.test/", lambda url, timeout: Resp(b'{"data":{"status":"ok"}}'))
    assert ok.status == "ok"

    def down(url: str, timeout: float) -> Resp:
        raise OSError("connection refused")

    bad = doctor.server_check("https://x.test", down)
    assert bad.status == "fail" and "x.test/api/v1/health" in bad.detail and bad.fix
    capsys.readouterr()


def test_llm_flag_is_a_comma_separated_chain() -> None:
    chain = cli._llm("openai:qwen3@http://gpu:11434/v1, claude:sonnet")
    assert chain is not None and [a.name for a in chain] == ["openai:qwen3@http://gpu:11434/v1", "claude:sonnet"]
