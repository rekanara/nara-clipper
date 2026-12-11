# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

import json
from pathlib import Path

import pytest

from naraclipper.core.recipe import validate
from naraclipper.core.recipe.generated import ClipRecipe

EXAMPLES = Path(__file__).resolve().parents[2] / "schema" / "recipe" / "examples"
VALID = sorted((EXAMPLES / "valid").glob("*.json"))
INVALID = sorted((EXAMPLES / "invalid").glob("*.json"))


def test_examples_exist() -> None:
    assert VALID and INVALID


@pytest.mark.parametrize("path", VALID, ids=lambda p: p.stem)
def test_valid_examples_pass(path: Path) -> None:
    recipe = json.loads(path.read_text())
    assert validate(recipe) == []
    ClipRecipe.model_validate(recipe)


@pytest.mark.parametrize("path", INVALID, ids=lambda p: p.stem)
def test_invalid_examples_fail_with_field_path(path: Path) -> None:
    errors = validate(json.loads(path.read_text()))
    assert errors
    assert all(e.path.startswith("/") or e.path == "" for e in errors)


def test_error_points_at_field() -> None:
    errors = validate(json.loads((EXAMPLES / "invalid" / "negative-ms.json").read_text()))
    assert [e.path for e in errors] == ["/segments/0/start_ms"]
