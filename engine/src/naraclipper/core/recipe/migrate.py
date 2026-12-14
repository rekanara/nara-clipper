# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Recipe migrations old -> new (PRD 1 C.1). Add one function per incompatible schema change."""

from collections.abc import Callable
from typing import Any

LATEST = 1
# MIGRATIONS[n] turns a version-n recipe into version n+1.
MIGRATIONS: dict[int, Callable[[dict[str, Any]], dict[str, Any]]] = {}


def migrate(recipe: dict[str, Any]) -> dict[str, Any]:
    v = recipe.get("schema_version")
    if not isinstance(v, int) or v < 1 or v > LATEST:
        raise ValueError(f"unsupported schema_version {v!r}; this engine reads 1..{LATEST}")
    while v < LATEST:
        recipe = MIGRATIONS[v](recipe)
        v = recipe["schema_version"]
    return recipe
