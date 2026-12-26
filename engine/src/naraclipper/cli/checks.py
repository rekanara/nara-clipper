# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""`naraclipper doctor`: check the machine a worker or the CLI runs on (PRD 6.5).

Each check prints ok / warn / fail with how to fix it. Only fail makes the exit code 1.
"""

import json
import os
import shutil
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from urllib import error, request

from naraclipper.core import cache

MIN_FFMPEG = 6
MIN_FREE_GB, WARN_FREE_GB = 2, 10


@dataclass
class Check:
    name: str
    status: str  # ok | warn | fail
    detail: str
    fix: str = ""


def ffmpeg_check(major: int | None) -> Check:
    if major is None:
        return Check(
            "ffmpeg", "fail", "not found", "Install FFmpeg >= 6 (https://ffmpeg.org/download.html) and put it on PATH."
        )
    if major < MIN_FFMPEG:
        return Check("ffmpeg", "fail", f"version {major}", f"Upgrade FFmpeg to >= {MIN_FFMPEG}.")
    return Check("ffmpeg", "ok", f"version {major}")


def encoder_check() -> Check:
    from naraclipper.core.errors import EngineError
    from naraclipper.core.render import pick_encoder

    try:
        name = pick_encoder()
    except EngineError:
        return Check(
            "encoder",
            "fail",
            "no H.264 encoder works",
            "Install an FFmpeg build with libx264 (or NVENC/QSV/VideoToolbox).",
        )
    if name == "libx264":
        return Check("encoder", "ok", "libx264 (CPU); hardware encoders not available")
    return Check("encoder", "ok", f"{name} (hardware)")


def zscale_check() -> Check:
    from naraclipper.core import ffmpeg

    if ffmpeg.has_filter("zscale"):
        return Check("zscale", "ok", "HDR sources are tone-mapped")
    return Check(
        "zscale",
        "warn",
        "missing: HDR videos keep their colors untouched",
        "Use an FFmpeg build with libzimg (most static builds have it).",
    )


def gpu_check() -> Check:
    try:
        import ctranslate2

        from naraclipper.core.transcribe.adapters import cuda_devices

        n, found = cuda_devices(), ctranslate2.get_cuda_device_count()
    except Exception as e:  # noqa: BLE001 - a broken CUDA install must not crash doctor
        return Check(
            "gpu",
            "warn",
            f"CUDA check failed: {e}",
            "Reinstall the NVIDIA driver and CUDA 12 runtime, or ignore to run on CPU.",
        )
    if n > 0:
        return Check("gpu", "ok", f"{n} CUDA device(s): whisper large-v3-turbo")
    if found > 0:
        return Check(
            "gpu",
            "warn",
            "NVIDIA GPU found, but not the CUDA 12 libraries: transcribing on the CPU with whisper small",
            "Install the CUDA 12 runtime and cuDNN 9 to use the GPU, or ignore to stay on the CPU.",
        )
    return Check(
        "gpu",
        "warn",
        "CPU only: whisper small, slower transcription",
        "Optional: an NVIDIA GPU with CUDA 12 speeds up transcription.",
    )


def models_check() -> Check:
    from naraclipper.core.models import ASD, YUNET, models_dir
    from naraclipper.core.transcribe.adapters import WHISPER_MODELS

    missing = []
    if not (models_dir() / YUNET.sha256[:16] / YUNET.name).exists():
        missing.append("YuNet face model")
    if not (models_dir() / ASD.sha256[:16] / ASD.name).exists():
        missing.append("LR-ASD active speaker model")
    try:
        from huggingface_hub import try_to_load_from_cache

        repo, rev = WHISPER_MODELS[os.environ.get("NARACLIPPER_WHISPER_MODEL") or "small"]
        if not isinstance(try_to_load_from_cache(repo, "model.bin", revision=rev), str):
            missing.append(f"whisper ({repo})")
    except Exception:  # noqa: BLE001 - cache layout lookup only
        missing.append("whisper")
    if missing:
        return Check(
            "models",
            "warn",
            "not cached: " + ", ".join(missing),
            "They download (checksum verified) on the first analyze; needs internet once.",
        )
    return Check("models", "ok", "cached")


def disk_check(root: Path | None = None) -> Check:
    path = root or cache.root()
    probe = next((p for p in [path, *path.parents] if p.exists()), Path("/"))
    free_gb = shutil.disk_usage(probe).free / 2**30
    detail = f"{free_gb:.0f} GB free at {path}"
    if free_gb < MIN_FREE_GB:
        return Check("disk", "fail", detail, "Free space or point NARACLIPPER_CACHE to a bigger disk.")
    if free_gb < WARN_FREE_GB:
        return Check("disk", "warn", detail, "Long videos need ~2x their size; free space or move NARACLIPPER_CACHE.")
    return Check("disk", "ok", detail)


def llm_check(spec: str | None) -> Check:
    if not spec:
        return Check("llm", "ok", "none: moments use offline heuristics")
    if "," in spec:  # a fallback chain (decision D50): the worst entry decides
        rank = {"ok": 0, "warn": 1, "fail": 2}
        return max((llm_check(s.strip()) for s in spec.split(",") if s.strip()), key=lambda c: rank[c.status])
    kind = spec.partition(":")[0]
    if kind == "claude":
        if os.environ.get("ANTHROPIC_API_KEY") or shutil.which("ant"):
            return Check("llm", "ok", "Claude credentials found")
        return Check(
            "llm", "warn", "Claude selected but no credentials", "Run `ant auth login`, or set ANTHROPIC_API_KEY."
        )
    if kind == "openai":
        return Check("llm", "ok", f"OpenAI-compatible ({spec})")
    return Check("llm", "fail", f"unknown spec {spec!r}", "Use claude[:model] or openai:model[@url].")


def server_check(url: str, opener: Callable[..., object] = request.urlopen) -> Check:
    health = url.rstrip("/") + "/api/v1/health"
    try:
        with opener(health, timeout=10) as resp:  # type: ignore[attr-defined]
            body = json.loads(resp.read())
        if body.get("data", {}).get("status") == "ok":
            return Check("server", "ok", f"{url} reachable")
        return Check(
            "server", "fail", f"{health} answered unexpectedly", "Check the URL points at the Nara Clipper API."
        )
    except (error.URLError, TimeoutError, ValueError, OSError) as e:
        return Check(
            "server",
            "fail",
            f"{health}: {e}",
            "Check the URL, network and TLS; the API must answer GET /api/v1/health.",
        )


def run(major: int | None, server: str | None = None, llm: str | None = None) -> int:
    checks = [ffmpeg_check(major)]
    if checks[0].status == "ok":  # the rest needs a working ffmpeg
        checks += [encoder_check(), zscale_check()]
    checks += [gpu_check(), models_check(), disk_check(), llm_check(llm)]
    if server:
        checks.append(server_check(server))
    for c in checks:
        print(f"{c.status:<4} {c.name}: {c.detail}" + (f"\n     fix: {c.fix}" if c.fix else ""))
    return 1 if any(c.status == "fail" for c in checks) else 0
