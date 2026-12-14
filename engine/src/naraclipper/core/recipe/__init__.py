# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Clip recipe: JSON Schema validation and the generated Pydantic model.

`v1.schema.json` and `generated.py` are copies made by `make schema` from `schema/recipe/`; do not edit them.
"""

import json
from dataclasses import dataclass
from functools import cache
from pathlib import Path
from typing import Any

from jsonschema import Draft202012Validator

SCHEMA_VERSIONS = (1,)


@dataclass(frozen=True)
class RecipeError:
    path: str  # JSON pointer of the offending field, "" for the root
    message: str


@cache
def _validator(version: int) -> Draft202012Validator:
    schema = json.loads((Path(__file__).parent / f"v{version}.schema.json").read_text())
    return Draft202012Validator(schema)


def validate(recipe: Any) -> list[RecipeError]:
    """Schema violations, then (only if the schema passes) invariant violations; empty means valid."""
    version = recipe.get("schema_version") if isinstance(recipe, dict) else None
    if version not in SCHEMA_VERSIONS:
        return [RecipeError("/schema_version", f"unsupported schema_version {version!r}, supported: {SCHEMA_VERSIONS}")]
    errors = sorted(_validator(version).iter_errors(recipe), key=lambda e: list(e.absolute_path))
    if errors:
        return [RecipeError("".join(f"/{p}" for p in e.absolute_path), e.message) for e in errors]
    from naraclipper.core.recipe.invariants import check

    return [RecipeError(p, m) for p, m in check(recipe)]


class RecipeInvalid(ValueError):
    """422 RECIPE_INVALID: the recipe breaks the schema or an invariant."""

    def __init__(self, errors: list[RecipeError]) -> None:
        super().__init__("; ".join(f"{e.path or '/'}: {e.message}" for e in errors))
        self.errors = errors


def load(recipe: Any) -> dict[str, Any]:
    """Migrate to the latest version and validate; raise RecipeInvalid with field paths."""
    from naraclipper.core.recipe.migrate import migrate

    try:
        recipe = migrate(recipe) if isinstance(recipe, dict) else recipe
    except ValueError as e:
        raise RecipeInvalid([RecipeError("/schema_version", str(e))]) from e
    errors = validate(recipe)
    if errors:
        raise RecipeInvalid(errors)
    out: dict[str, Any] = recipe
    return out
