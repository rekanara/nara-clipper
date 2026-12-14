# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""python -m naraclipper.eval INPUT.json OUTPUT.json: compute WER per language and word timing delta."""

import json
import sys
from collections import defaultdict
from pathlib import Path

from naraclipper.eval import wer, word_timing_delta


def main(src: Path, dst: Path) -> None:
    data = json.loads(src.read_text())
    per_lang: dict[str, list[float]] = defaultdict(list)
    for t in data["transcripts"]:
        per_lang[t["lang"]].append(wer(t["reference"], t["hypothesis"]))
    timing = word_timing_delta(data["timings"]["reference_ms"], data["timings"]["predicted_ms"])
    report = {
        "input": src.name,
        "wer": {lang: round(sum(v) / len(v), 4) for lang, v in sorted(per_lang.items())},
        "word_timing_ms": {"median": timing.median_ms, "p90": timing.p90_ms},
    }
    dst.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report))


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
