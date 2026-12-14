# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
import subprocess
from pathlib import Path

import pytest

from naraclipper.eval import testset


def test_import_common_voice(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    cv = tmp_path / "cv"
    (cv / "clips").mkdir(parents=True)
    subprocess.run(
        ["ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=d=1", str(cv / "clips" / "a.mp3")], check=True
    )
    (cv / "validated.tsv").write_text('client_id\tpath\tsentence\nx\ta.mp3\tHalo "semua"\n', encoding="utf-8")
    manifest = tmp_path / "manifest.json"
    manifest.write_text(json.dumps({"description": "d", "status": "pending", "clips": []}))
    monkeypatch.setattr(testset, "MANIFEST", manifest)
    monkeypatch.setenv("NARACLIPPER_DATA", str(tmp_path / "data"))
    m = testset.import_common_voice(cv, 5)
    assert m["status"] == "ready"
    assert m["clips"][0]["reference"] == 'Halo "semua"' and m["clips"][0]["license"] == "CC0-1.0"
    assert (tmp_path / "data" / "id-testset" / "a.mp3").exists()
