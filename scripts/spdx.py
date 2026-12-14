#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Add or check the SPDX license header on tracked source files.

Usage: scripts/spdx.py [--check]
"""

import subprocess
import sys
from pathlib import Path

SPDX = "SPDX-License-Identifier: AGPL-3.0-only"
COPYRIGHT = "Copyright (c) 2026 Rekanara Digital Labs"
COMMENT = {".go": "//", ".ts": "//", ".tsx": "//", ".js": "//", ".mjs": "//", ".py": "#", ".sh": "#"}
# Generated or vendored files carry their generator's header instead.
SKIP_PARTS = ("node_modules/", "/dist/", "postgres/store/", "routeTree.gen.ts", "generated.ts", "generated.go", "generated.py")


def files() -> list[Path]:
    out = subprocess.run(["git", "ls-files", "--cached", "--others", "--exclude-standard"], capture_output=True, text=True, check=True).stdout
    return [Path(p) for p in out.splitlines() if Path(p).suffix in COMMENT and not p.startswith("docs/") and not any(s in p for s in SKIP_PARTS) and Path(p).exists()]


def add_header(path: Path) -> None:
    c = COMMENT[path.suffix]
    lines = path.read_text().splitlines(keepends=True)
    head = [f"{c} {SPDX}\n", f"{c} {COPYRIGHT}\n"]
    # Keep shebangs first.
    i = 1 if lines and lines[0].startswith("#!") else 0
    # Blank line after the header so Go doc comments stay attached to the package.
    path.write_text("".join(lines[:i] + head + ["\n"] + lines[i:]))


def main() -> int:
    check = "--check" in sys.argv
    missing = [p for p in files() if SPDX not in "".join(p.read_text().splitlines(keepends=True)[:5])]
    if check:
        for p in missing:
            print(f"missing SPDX header: {p}")
        return 1 if missing else 0
    for p in missing:
        add_header(p)
    print(f"added header to {len(missing)} files")
    return 0


if __name__ == "__main__":
    sys.exit(main())
