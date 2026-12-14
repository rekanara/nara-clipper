# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Stage cache and resource limits (PRD 6.4 "Ketahanan mesin inti").

Each stage writes its artifacts into a directory keyed by
sha256(input hash + engine version + model version + config). A finished key is never recomputed,
which is what makes a crashed analysis resume where it stopped.
"""

import hashlib
import json
import os
import shutil
import sys
import tempfile
from collections.abc import Callable, Iterator
from concurrent.futures import ProcessPoolExecutor
from concurrent.futures import TimeoutError as FutureTimeout
from contextlib import contextmanager
from multiprocessing import get_context
from pathlib import Path
from typing import Any

from naraclipper import __version__
from naraclipper.core.errors import Code, EngineError


def root() -> Path:
    return Path(os.environ.get("NARACLIPPER_CACHE", Path.home() / ".cache" / "naraclipper"))


def file_sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def key(*parts: Any) -> str:
    """Cache key from stage inputs; the engine version is always part of it."""
    blob = json.dumps([__version__, *parts], sort_keys=True, default=str)
    return hashlib.sha256(blob.encode()).hexdigest()[:32]


def stage_dir(stage: str, k: str) -> Path:
    return root() / "stages" / stage / k


def done(stage: str, k: str) -> Path | None:
    d = stage_dir(stage, k)
    return d if (d / ".done").exists() else None


@contextmanager
def build(stage: str, k: str) -> Iterator[Path]:
    """Yield a scratch dir; on success it atomically becomes the stage's cache dir. Always cleaned on failure."""
    final = stage_dir(stage, k)
    final.parent.mkdir(parents=True, exist_ok=True)
    tmp = Path(tempfile.mkdtemp(prefix=f".{k}-", dir=final.parent))
    try:
        yield tmp
        (tmp / ".done").write_text("")
        if final.exists():
            shutil.rmtree(final)
        tmp.rename(final)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


@contextmanager
def workdir() -> Iterator[Path]:
    """Temporary working directory that is always removed, also on failure."""
    d = Path(tempfile.mkdtemp(prefix="naraclipper-"))
    try:
        yield d
    finally:
        shutil.rmtree(d, ignore_errors=True)


def _limit_memory() -> None:
    mb = int(os.environ.get("NARACLIPPER_MEM_LIMIT_MB", "0"))
    if mb and sys.platform == "linux":  # macOS ignores RLIMIT_AS; the time limit still applies there.
        import resource

        resource.setrlimit(resource.RLIMIT_AS, (mb << 20, mb << 20))


def isolated[T](fn: Callable[..., T], *args: Any, timeout: float) -> T:
    """Run fn(*args) in a fresh process with memory (Linux) and time limits."""
    pool = ProcessPoolExecutor(max_workers=1, mp_context=get_context("spawn"), initializer=_limit_memory)
    try:
        return pool.submit(fn, *args).result(timeout=timeout)
    except FutureTimeout as e:
        for p in pool._processes.values():  # noqa: SLF001 - no public way to kill a hung worker
            p.kill()
        raise EngineError(Code.RESOURCE_LIMIT, f"{getattr(fn, '__name__', 'stage')} exceeded {timeout:.0f}s") from e
    except MemoryError as e:
        raise EngineError(Code.RESOURCE_LIMIT, "out of memory") from e
    finally:
        pool.shutdown(wait=False, cancel_futures=True)
