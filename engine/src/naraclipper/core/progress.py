# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""How far the running stage is, 0 to 1. Long loops report; only the worker's stage process listens."""

import time
from collections.abc import Callable, Iterator
from contextlib import contextmanager

_sink: Callable[[float], None] | None = None
_span = (0.0, 1.0)
_last = 0.0


def listen(sink: Callable[[float], None] | None) -> None:
    global _sink, _last
    _sink, _last = sink, 0.0


@contextmanager
def part(start: float, end: float) -> Iterator[None]:
    """Reports inside cover start..end of the stage."""
    global _span
    before, _span = _span, (start, end)
    try:
        yield
    finally:
        _span = before


def report(done: float) -> None:
    """At most twice a second: callers report per frame or segment."""
    global _last
    if _sink is None or (now := time.monotonic()) - _last < 0.5:
        return
    _last = now
    a, b = _span
    _sink(a + (b - a) * min(max(done, 0.0), 1.0))
