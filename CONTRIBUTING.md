# Contributing to Nara Clipper

Nara Clipper is AGPL-3.0-only. Your first pull request asks you to sign the light [CLA](CLA.md) once (you keep your copyright). Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## Layout

| Path | What |
|---|---|
| `engine/` | Core engine, worker and CLI (Python 3.12, package `naraclipper`) |
| `be/` | Server (Go, Fiber) |
| `fe/` | Dashboard (Vite + React, pnpm workspace) |
| `schema/recipe/` | Clip recipe JSON Schema: the single source for Python, Go and TS types |
| `fixtures/` | Small offline test media and the Indonesian test set |
| `eval/` | Golden set manifest and sample input for the metrics in `naraclipper.eval` |
| `docs/` | PRD, design, milestone plans (`docs/plan/`), decisions (`docs/decisions.md`) |

## Setup and checks

```bash
docker compose up -d postgres postgres_test redis mailpit minio

# engine (needs FFmpeg >= 6 and uv)
cd engine && uv sync
uv run ruff check && uv run ruff format --check && uv run mypy && uv run pytest

# server
cd be && cp .env.example .env && make migrate seed
make lint test && make test-e2e

# dashboard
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

- **Recipe changes** start in `schema/recipe/*.schema.json`, then `make schema`, plus examples in `schema/recipe/examples/` and a migrator for incompatible changes. Never edit generated files (`generated.py`, `generated.go`, `recipe.generated.ts`, the copied `v1.schema.json`).
- **New source files** carry the header (`scripts/spdx.py` adds it):
  `SPDX-License-Identifier: AGPL-3.0-only` and `Copyright (c) 2026 Rekanara Digital Labs`.
- **Dependencies** must have an AGPL-3.0 compatible license; `scripts/check-licenses.py` lists what is allowed.
- **No ML models or copyrighted media** in the repo. Models download at runtime with a checksum; large test media go in a manifest with URL, license and sha256.
- **Engine features** must be testable offline with the fixtures in `fixtures/`.
- Backend and dashboard conventions are in `AGENTS.md` and `be/ARCHITECTURE.md`.
- Product behavior follows `docs/PRD-Nara-Clipper.md`; UI follows `docs/DESIGN.md`.
