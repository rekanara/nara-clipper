# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

# Recipe schema is the single source: regenerate every language binding from it.
SCHEMA := schema/recipe/v1.schema.json
GO_JSONSCHEMA := github.com/atombender/go-jsonschema@v0.20.0

.PHONY: schema schema-check version-check

schema:
	cp $(SCHEMA) engine/src/naraclipper/core/recipe/v1.schema.json
	cd engine && uv run datamodel-codegen --input ../$(SCHEMA) --input-file-type jsonschema \
		--output-model-type pydantic_v2.BaseModel --target-python-version 3.12 \
		--disable-timestamp --use-schema-description --formatters ruff-format --field-constraints --use-annotated --capitalise-enum-members --output src/naraclipper/core/recipe/generated.py
	cp $(SCHEMA) be/internal/recipe/domain/v1.schema.json
	cd be && go run $(GO_JSONSCHEMA) --package domain --only-models --tags json \
		--schema-root-type https://github.com/rekanara/nara-clipper/schema/recipe/v1.schema.json=ClipRecipe --output internal/recipe/domain/generated.go ../$(SCHEMA)
	cd fe && pnpm --filter @app/contracts exec json2ts --input ../../../$(SCHEMA) \
		--output src/recipe.generated.ts --additionalProperties false

# CI: fail when committed bindings drift from the schema.
schema-check: schema
	git diff --exit-code -- engine/src/naraclipper/core/recipe be/internal/recipe fe/packages/contracts/src/recipe.generated.ts

# One release version (VERSION) across engine, admin and the API spec.
version-check:
	@v=$$(cat VERSION); \
	grep -q "^version = \"$$v\"" engine/pyproject.toml && \
	grep -q "__version__ = \"$$v\"" engine/src/naraclipper/__init__.py && \
	grep -q "\"version\": \"$$v\"" fe/apps/admin/package.json && \
	grep -q "\"version\": \"$$v\"" be/internal/platform/docs/openapi.json || \
	{ echo "version drift: VERSION=$$v"; exit 1; }
