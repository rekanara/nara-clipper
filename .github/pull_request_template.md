## What and why

<!-- What this changes and the problem it solves. Link the issue: "Closes #123". -->

## How it was tested

<!-- Commands you ran, and for UI changes a screenshot or short clip. -->

## Checklist

- [ ] The checks for the parts I touched pass locally ([CONTRIBUTING.md](https://github.com/rekanara/nara-clipper/blob/main/CONTRIBUTING.md) lists them: engine, server, dashboard).
- [ ] Recipe change: started in `schema/recipe/`, ran `make schema`, added an example and a migrator if incompatible.
- [ ] Endpoint change: updated `internal/platform/docs/openapi.json` and the TS client.
- [ ] Schema change: a new goose migration, never an edited one.
- [ ] User-visible change: a line under `## [Unreleased]` in `CHANGELOG.md`.
- [ ] No API keys, tokens, ML models or copyrighted media in the diff.

<!-- Leave a box unticked when it does not apply. -->
