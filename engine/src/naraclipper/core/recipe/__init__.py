# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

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
    """Return every schema violation; an empty list means the recipe is valid."""
    version = recipe.get("schema_version") if isinstance(recipe, dict) else None
    if version not in SCHEMA_VERSIONS:
        return [RecipeError("/schema_version", f"unsupported schema_version {version!r}, supported: {SCHEMA_VERSIONS}")]
    errors = sorted(_validator(version).iter_errors(recipe), key=lambda e: list(e.absolute_path))
    return [RecipeError("".join(f"/{p}" for p in e.absolute_path), e.message) for e in errors]
