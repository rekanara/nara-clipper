#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Fail when a dependency's license is not AGPL-3.0 compatible (PRD 8.4).

Checks Go (be/), Python (engine/, whole venv incl. dev tools) and pnpm production deps (fe/).
Run from the repo root: scripts/check-licenses.py
"""

import json
import os
import re
import subprocess
import sys
import tempfile

# Matched as whole tokens against the license string, so "MIT" accepts "MIT License" and "(MIT OR CC0-1.0)".
ALLOWED = [
    "MIT", "BSD", "BSD-2-Clause", "BSD-3-Clause", "Apache", "Apache-2.0", "ISC", "MPL-2.0", "Mozilla Public License 2.0",
    "LGPL-2.1", "LGPL-3.0", "GPL-3.0", "AGPL-3.0", "CC0-1.0", "Unlicense", "0BSD", "PSF-2.0", "Python Software Foundation",
    "BlueOak-1.0.0", "Zlib", "MIT-CMU", "HPND",
    "OFL-1.1",  # fonts (Inter, JetBrains Mono)
    "CC-BY-4.0",  # caniuse-lite: browser data, not code
]
# Packages whose metadata has no usable license string, checked by hand. name -> reason.
EXCEPTIONS: dict[str, str] = {}


def ok(license_str: str) -> bool:
    return any(re.search(rf"(^|[^\w-]){re.escape(a)}(-only|-or-later|\+)?([^\w-]|$)", license_str) for a in ALLOWED)


def run(cmd: list[str], cwd: str, env: dict[str, str] | None = None) -> str:
    env = {**os.environ, **(env or {})}
    return subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True, check=True).stdout


def go() -> list[tuple[str, str]]:
    # Per system: only the Windows and macOS builds link the app window (Wails).
    with tempfile.TemporaryDirectory() as bin:
        run(["go", "install", "github.com/google/go-licenses/v2@v2.0.1"], "be", {"GOBIN": bin})
        cmd = [f"{bin}/go-licenses", "report", "./...", "--ignore", "github.com/rekanara/nara-clipper"]
        rows = {r for goos in ("linux", "windows") for r in run(cmd, "be", {"GOOS": goos, "CGO_ENABLED": "0"}).splitlines() if r}
    return sorted((row.split(",")[0], row.split(",")[2]) for row in rows)


def python() -> list[tuple[str, str]]:
    out = run(["uv", "run", "--quiet", "pip-licenses", "--format=json", "--from=mixed", "--ignore-packages", "naraclipper"], "engine")
    return [(p["Name"], p["License"]) for p in json.loads(out)]


def pnpm() -> list[tuple[str, str]]:
    out = run(["pnpm", "licenses", "list", "--prod", "--json"], "fe")
    return [(p["name"], lic) for lic, pkgs in json.loads(out).items() for p in pkgs]


def main() -> int:
    bad = []
    for eco, deps in (("go", go()), ("python", python()), ("pnpm", pnpm())):
        for name, lic in deps:
            if name not in EXCEPTIONS and not ok(lic):
                bad.append(f"{eco}: {name}: {lic or 'UNKNOWN'}")
        print(f"{eco}: {len(deps)} dependencies checked")
    for line in bad:
        print(f"not allowed: {line}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
