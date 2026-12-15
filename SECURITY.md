# Security policy

## Supported versions

The latest release and the minor release before it receive security fixes (for example, when 1.3 is current, 1.3.x and 1.2.x are supported).

## Reporting a vulnerability

Please do not open a public issue. Report privately through GitHub: **Security → Report a vulnerability** on https://github.com/rekanara/nara-clipper.

Include the affected version or commit, how to reproduce, and the impact you see. We aim to acknowledge within 3 working days and to agree on a disclosure date with you.

## Verifying release images

Release images are signed with cosign (keyless, GitHub OIDC) and ship an SPDX SBOM:

```sh
cosign verify ghcr.io/rekanara/nara-clipper-server:1.1.0 \
  --certificate-identity-regexp 'https://github.com/rekanara/nara-clipper/.github/workflows/release.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The security review done for v1.0 is in [`docs/security-review-v1.md`](docs/security-review-v1.md).
