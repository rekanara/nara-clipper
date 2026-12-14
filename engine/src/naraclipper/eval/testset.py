# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Indonesian speech test set: import clips + reference transcripts, then measure the WER baseline (M1).

Audio never enters the repo: clips are copied to $NARACLIPPER_DATA/id-testset/ and the manifest
(fixtures/id-testset/manifest.json) keeps file name, sha256, license, and reference text.

  python -m naraclipper.eval.testset import-cv <common-voice-id-dir> [--n 30]
  python -m naraclipper.eval.testset baseline [--model small] [--out docs/eval/wer-id.json]
"""

import argparse
import csv
import json
import os
import shutil
import time
from pathlib import Path
from typing import Any

from naraclipper.core import cache
from naraclipper.eval import wer

ROOT = Path(__file__).resolve().parents[4]
MANIFEST = ROOT / "fixtures" / "id-testset" / "manifest.json"


def data_dir() -> Path:
    return Path(os.environ.get("NARACLIPPER_DATA", cache.root() / "data")) / "id-testset"


def import_common_voice(cv_dir: Path, n: int) -> dict[str, Any]:
    """Take the first n clips of validated.tsv (Common Voice is CC0-1.0)."""
    rows = list(
        csv.DictReader((cv_dir / "validated.tsv").open(encoding="utf-8"), delimiter="\t", quoting=csv.QUOTE_NONE)
    )
    dst = data_dir()
    dst.mkdir(parents=True, exist_ok=True)
    clips = []
    for r in rows[:n]:
        src = cv_dir / "clips" / r["path"]
        shutil.copyfile(src, dst / r["path"])
        clips.append(
            {
                "file": r["path"],
                "sha256": cache.file_sha256(src),
                "lang": "id",
                "reference": r["sentence"],
                "source": "Mozilla Common Voice (Indonesian)",
                "license": "CC0-1.0",
            }
        )
    manifest: dict[str, Any] = json.loads(MANIFEST.read_text())
    manifest.update(status="ready", clips=clips)
    MANIFEST.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n")
    return manifest


def baseline(model: str, out: Path) -> dict[str, Any]:
    from naraclipper.core.media import decode_audio
    from naraclipper.core.models import models_dir
    from naraclipper.core.transcribe.adapters import FasterWhisper

    clips = json.loads(MANIFEST.read_text())["clips"]
    if not clips:
        raise SystemExit(f"{MANIFEST} has no clips yet; run import-cv first")
    adapter = FasterWhisper(model, cache_dir=str(models_dir() / "hf"))
    rows, started = [], time.monotonic()
    for c in clips:
        path = data_dir() / c["file"]
        if cache.file_sha256(path) != c["sha256"]:
            raise SystemExit(f"{path}: sha256 mismatch")
        hyp = " ".join(s.text for s in adapter.transcribe(decode_audio(path), None))
        rows.append({"file": c["file"], "wer": round(wer(c["reference"], hyp), 4), "hypothesis": hyp})
    report = {
        "model": model,
        "clips": len(rows),
        "wer_mean": round(sum(r["wer"] for r in rows) / len(rows), 4),
        "seconds": round(time.monotonic() - started, 1),
        "rows": rows,
    }
    out.write_text(json.dumps(report, ensure_ascii=False, indent=1) + "\n")
    return report


def main() -> None:
    p = argparse.ArgumentParser(prog="python -m naraclipper.eval.testset")
    sub = p.add_subparsers(dest="cmd", required=True)
    imp = sub.add_parser("import-cv")
    imp.add_argument("cv_dir", type=Path)
    imp.add_argument("--n", type=int, default=30)
    base = sub.add_parser("baseline")
    base.add_argument("--model", default="small")
    base.add_argument("--out", type=Path, default=ROOT / "docs" / "eval" / "wer-id.json")
    a = p.parse_args()
    if a.cmd == "import-cv":
        print(f"imported {len(import_common_voice(a.cv_dir, a.n)['clips'])} clips")
    else:
        r = baseline(a.model, a.out)
        print(f"WER {r['wer_mean']} over {r['clips']} clips ({a.model}) -> {a.out}")


if __name__ == "__main__":
    main()
