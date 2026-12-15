# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Model files downloaded on first use into the cache, verified by sha256 (PRD 1 B2.4). Never in the repo."""

import hashlib
import os
import tempfile
from dataclasses import dataclass
from pathlib import Path
from urllib import request

from naraclipper.core import cache


@dataclass(frozen=True)
class ModelFile:
    name: str
    url: str
    sha256: str
    license: str


YUNET = ModelFile(
    "face_detection_yunet_2023mar.onnx",
    "https://github.com/opencv/opencv_zoo/raw/f12e12798e8314f7c074a6656816c048dcc95b7a/models/face_detection_yunet/face_detection_yunet_2023mar.onnx",
    "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4",
    "MIT",
)


def models_dir() -> Path:
    """Shared across stage caches; NARACLIPPER_MODELS overrides (tests keep models while wiping stages)."""
    return Path(os.environ.get("NARACLIPPER_MODELS", cache.root() / "models"))


def fetch(m: ModelFile) -> Path:
    """Path to a verified local copy, downloading it once. Offline runs need it cached already."""
    dst = models_dir() / m.sha256[:16] / m.name
    if dst.exists():
        return dst
    if os.environ.get("NARACLIPPER_OFFLINE") == "1":
        raise FileNotFoundError(f"{m.name} is not cached and NARACLIPPER_OFFLINE=1")
    dst.parent.mkdir(parents=True, exist_ok=True)
    with (
        tempfile.NamedTemporaryFile(dir=dst.parent, delete=False) as tmp,
        request.urlopen(m.url, timeout=120) as resp,  # noqa: S310 - pinned https URL
    ):
        tmp.write(resp.read())
    digest = hashlib.sha256(Path(tmp.name).read_bytes()).hexdigest()
    if digest != m.sha256:
        os.unlink(tmp.name)
        raise ValueError(f"{m.name}: sha256 mismatch ({digest} != {m.sha256})")
    os.replace(tmp.name, dst)
    return dst


# LR-ASD active speaker model (MIT, Junhua Liao), AVA weights, exported by scripts/export-asd.py (decision D51).
ASD = ModelFile(
    "lr-asd-ava.onnx",
    "https://github.com/rekanara/nara-clipper/releases/download/models-asd-1/lr-asd-ava.onnx",
    "762f69d41cbd186ea9ea8b0aa4ed51b0dffddc2bbb3f2b82724b07159d17f9da",
    "MIT",
)
