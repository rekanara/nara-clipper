# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import os
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
MEDIA = ROOT / "fixtures" / "media"
os.environ.setdefault("NARACLIPPER_MODELS", str(Path.home() / ".cache" / "naraclipper" / "models"))


@pytest.fixture(autouse=True)
def stage_cache(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """Fresh stage cache per test; downloaded models stay shared."""
    monkeypatch.setenv("NARACLIPPER_CACHE", str(tmp_path / "cache"))
    return tmp_path / "cache"


@pytest.fixture
def yunet() -> Path:
    from naraclipper.core.models import YUNET, fetch

    try:
        return fetch(YUNET)
    except (OSError, ValueError) as e:
        pytest.skip(f"YuNet model unavailable: {e}")
