---
title: Contributing
description: How to set up the repository, run the checks and send a change.
---

Nara Clipper is AGPL-3.0-only. Your first pull request asks you to sign the light [CLA](https://github.com/rekanara/nara-clipper/blob/main/CLA.md) once; you keep your copyright. The canonical guide is [`CONTRIBUTING.md`](https://github.com/rekanara/nara-clipper/blob/main/CONTRIBUTING.md); this page follows it.

## Layout

| Path | What |
| --- | --- |
| `engine/` | Core engine, worker and CLI (Python 3.12, package `naraclipper`) |
| `be/` | Server (Go, Fiber) |
| `fe/` | Dashboard and this site (pnpm workspace) |
| `schema/recipe/` | Clip recipe JSON Schema: the single source for Python, Go and TS types |
| `fixtures/` | Small offline test media and the Indonesian test set |
| `eval/` | Golden set manifest and sample input for the quality metrics |
| `docs/` | Product spec, design, milestone plans, decisions |

## Setup and checks

```bash
docker compose up -d postgres postgres_test redis mailpit minio

# engine (needs FFmpeg >= 6 and uv)
cd engine && uv sync
uv run ruff check && uv run ruff format --check && uv run mypy && uv run pytest

# server
cd be && cp .env.example .env && make migrate seed
make lint test && make test-e2e

# dashboard and site
cd fe && pnpm install
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

Repo-wide checks (also in CI):

```bash
make schema-check            # recipe bindings match schema/recipe/
scripts/spdx.py --check      # every source file has the SPDX header (scripts/spdx.py adds it)
scripts/check-licenses.py    # every dependency is AGPL-3.0 compatible
```

## Rules

- **Recipe changes** start in `schema/recipe/*.schema.json`, then `make schema`, plus examples in `schema/recipe/examples/` and a migrator for incompatible changes. Never edit generated files.
- **New source files** carry the header `SPDX-License-Identifier: AGPL-3.0-only` and `Copyright (c) 2026 Rekanara` (`scripts/spdx.py` adds it).
- **Dependencies** must have an AGPL-3.0 compatible license.
- **No ML models or copyrighted media** in the repo. Models download at runtime with a checksum; large test media go in a manifest with URL, license and sha256.
- **Engine features** must be testable offline with the fixtures in `fixtures/`.
- Backend and dashboard conventions are in `AGENTS.md` and `be/ARCHITECTURE.md`.

## This site

The site lives in `fe/apps/site` (Astro + Starlight). Run it with `pnpm --filter site dev`. The [recipe schema reference](../reference/recipe-schema/) is generated from `schema/recipe/v1.schema.json` at build time.
