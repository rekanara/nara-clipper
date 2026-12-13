---
title: Security
description: Supported versions and how to report a vulnerability.
---

## Supported versions

The latest release and the minor release before it receive security fixes.

## Reporting a vulnerability

Please do not open a public issue. Report privately through GitHub: **Security → Report a vulnerability** on [the repository](https://github.com/rekanara/nara-clipper/security). Include the affected version or commit, how to reproduce, and the impact you see. We aim to acknowledge within 3 working days and to agree on a disclosure date with you. The policy is in [`SECURITY.md`](https://github.com/rekanara/nara-clipper/blob/main/SECURITY.md).

## How Nara Clipper is built to be safe

- **Video never passes through the API.** Uploads and downloads use short-lived signed storage URLs bound to one file.
- **Worker tokens** are stored hashed, only work on the worker API, and can be revoked in the dashboard.
- **Tenant isolation.** Every table carries a workspace id with Postgres row-level security, and the server runs as a role that cannot bypass it.
- **Secrets at rest** (AI provider keys) are encrypted with rotatable application keys.
- **Link downloads** run in the worker with size, duration and time limits; playlists and live streams are refused, and the server rejects non-YouTube and internal addresses before a job exists.
- **Release images** are scanned, signed with cosign and shipped with an SBOM. See [Upgrading](../upgrading/#images-and-verification).
