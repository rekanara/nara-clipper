---
title: Upgrading
description: Versioning and how to move to a new release safely.
---

Nara Clipper uses [semantic versioning](https://semver.org/). The server, dashboard and engine share one version number. Each release has notes in `CHANGELOG.md` and on the GitHub release page.

- **Patch** (`1.0.x`): fixes only.
- **Minor** (`1.x.0`): new features, backwards compatible.
- **Major** (`x.0.0`): may need manual steps, listed in the release notes.

## Steps

```bash
git fetch --tags && git checkout v1.0.1        # the release you want
docker compose -f docker-compose.prod.yml pull
docker compose -f docker-compose.prod.yml run --rm migrate   # backs up first, then migrates
docker compose -f docker-compose.prod.yml up -d
```

## Why this is safe

- **Backup first.** `migrate` takes a database backup before applying anything (see [Backup & restore](../backup-restore/)).
- **Expand, then contract.** A migration only adds columns or tables. Removing old ones happens in a later release, so version N and N−1 of the server can run side by side during a rolling update.
- **Recipe versions.** Server and workers check the recipe schema version. A worker refuses jobs it does not support, and older workers keep being served while their recipe version is still supported. Upgrade workers after the server.

## Images and verification

Release images are signed with [cosign](https://docs.sigstore.dev/) (keyless, GitHub OIDC) and come with an SPDX SBOM:

```bash
cosign verify ghcr.io/rekanara/nara-clipper-server:1.0.0 \
  --certificate-identity-regexp 'https://github.com/rekanara/nara-clipper/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```
