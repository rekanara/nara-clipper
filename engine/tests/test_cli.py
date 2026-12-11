# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

import pytest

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
