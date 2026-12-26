# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from typing import Any

import numpy as np
import pytest

from naraclipper.core import cache
from naraclipper.core.analyze import _transcribe_chunks
from naraclipper.core.transcribe import (
    TSegment,
    TWord,
    adapters,
    chunk_cuts,
    filter_hallucinations,
    join_parts,
    merge,
    plan_chunks,
)
from naraclipper.core.transcribe.adapters import OpenAICompatible

MIN = 60_000


def test_join_parts_glues_split_words() -> None:
    w = lambda t0, text, p=0.9: TWord(t0, t0 + 100, text, p)  # noqa: E731
    cached = [
        w(0, "part"),
        w(100, "-time"),
        w(200, "14"),
        w(300, ",000", 0.5),
        w(400, "teman"),
        w(500, "-teman."),
        w(600, "it"),
        w(700, "'s"),
        w(800, "-"),
        w(900, "ok"),
    ]
    got = join_parts(cached)
    assert [x.text for x in got] == ["part-time", "14,000", "teman-teman.", "it's", "-", "ok"]
    assert (got[1].t0_ms, got[1].t1_ms, got[1].prob) == (200, 400, 0.5)
    # Fresh faster-whisper tokens: a leading space starts a word, anything else continues it.
    fresh = [w(0, "re"), w(100, "-pul"), w(200, "led"), w(300, "car")]
    assert [x.text for x in join_parts(fresh, starts=[True, False, False, True])] == ["re-pulled", "car"]


def test_short_audio_is_one_chunk() -> None:
    assert plan_chunks(5 * MIN, []) == [(0, 5 * MIN)]


def test_chunks_cut_at_nearest_pause_with_overlap() -> None:
    speech = [(0, 9 * MIN + 50_000), (9 * MIN + 52_000, 19 * MIN), (19 * MIN + 4_000, 25 * MIN)]
    chunks = plan_chunks(25 * MIN, speech)
    assert chunks == [(0, 9 * MIN + 56_000), (9 * MIN + 46_000, 19 * MIN + 7_000), (19 * MIN - 3_000, 25 * MIN)]
    owned = chunk_cuts(chunks)
    assert owned[0][1] == owned[1][0] and owned[1][1] == owned[2][0]
    assert owned[0][0] == 0 and owned[-1][1] == 25 * MIN


def seg(a: int, b: int, words: list[tuple[int, int, str]], **kw: Any) -> TSegment:
    return TSegment(a, b, " ".join(w[2] for w in words), "id", [TWord(*w) for w in words], **kw)


def test_merge_drops_words_duplicated_in_overlap() -> None:
    chunks = [(0, 20_000), (10_000, 30_000)]  # overlap 10-20 s, cut at 15 s
    first = [seg(0, 19_000, [(1_000, 2_000, "satu"), (14_000, 14_500, "dua"), (16_000, 17_000, "tiga")])]
    second = [seg(0, 15_000, [(4_000, 4_500, "dua"), (6_000, 7_000, "tiga"), (12_000, 13_000, "empat")])]
    out = merge(chunks, [first, second])
    assert [w.text for s in out for w in s.words] == ["satu", "dua", "tiga", "empat"]
    assert [w.t0_ms for s in out for w in s.words] == [1_000, 14_000, 16_000, 22_000]


def test_hallucination_filter() -> None:
    speech = [(0, 10_000)]
    good = seg(0, 2_000, [(0, 500, "halo")])
    segs = [
        good,
        seg(2_000, 4_000, [(2_000, 3_000, "Terima kasih telah menonton!")]),
        seg(20_000, 22_000, [(20_000, 21_000, "di luar ucapan")]),
        seg(4_000, 5_000, [(4_000, 4_500, "ulang")]),
        seg(5_000, 6_000, [(5_000, 5_500, "ulang")]),
        seg(6_000, 7_000, [(6_000, 6_500, "ulang")]),
        seg(7_000, 8_000, [(7_000, 7_500, "x")], compression_ratio=3.0),
        seg(8_000, 9_000, [(8_000, 8_500, "y")], no_speech_prob=0.9),
    ]
    out = filter_hallucinations(segs, speech)
    assert [s.text for s in out] == ["halo", "ulang", "ulang"]


class FakeAdapter:
    name, model = "fake", "fake-1"

    def __init__(self, fail_at: int | None = None) -> None:
        self.calls = 0
        self.fail_at = fail_at

    def transcribe(self, audio: Any, language: str | None) -> list[TSegment]:
        self.calls += 1
        if self.calls == self.fail_at:
            raise RuntimeError("worker killed")
        return [seg(0, 1_000, [(0, 500, f"n{len(audio)}")])]


def test_resume_skips_finished_chunks(tmp_path: Path) -> None:
    np.save(tmp_path / "a.npy", np.zeros(16_000 * 100, dtype=np.float32))
    chunks = [(i * 10_000, (i + 1) * 10_000) for i in range(10)]
    keys = [cache.key("t", c) for c in chunks]
    with pytest.raises(RuntimeError):
        _transcribe_chunks(str(tmp_path / "a.npy"), chunks, keys, None, "id", FakeAdapter(fail_at=7))
    assert [bool(cache.done("transcribe", k)) for k in keys] == [True] * 6 + [False] * 4
    again = FakeAdapter()
    _transcribe_chunks(str(tmp_path / "a.npy"), chunks, keys, None, "id", again)
    assert again.calls == 4
    assert all(cache.done("transcribe", k) for k in keys)


def test_openai_compatible_adapter_parses_word_timestamps() -> None:
    seen: dict[str, Any] = {}

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self) -> None:  # noqa: N802
            seen["path"], seen["auth"] = self.path, self.headers["Authorization"]
            seen["body"] = self.rfile.read(int(self.headers["Content-Length"]))
            body = json.dumps(
                {
                    "language": "indonesian",
                    "duration": 2.0,
                    "segments": [{"start": 0.0, "end": 2.0, "text": " halo semua"}],
                    "words": [{"word": "halo", "start": 0.1, "end": 0.5}, {"word": "semua", "start": 0.6, "end": 1.0}],
                }
            )
            self.send_response(200)
            self.end_headers()
            self.wfile.write(body.encode())

        def log_message(self, *args: Any) -> None:
            pass

    srv = HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=srv.handle_request, daemon=True).start()
    a = OpenAICompatible(f"http://127.0.0.1:{srv.server_port}/v1", "whisper-1", api_key="k")
    out = a.transcribe(np.zeros(32_000, dtype=np.float32), None)
    srv.server_close()
    assert seen["path"] == "/v1/audio/transcriptions" and seen["auth"] == "Bearer k"
    assert b'name="timestamp_granularities[]"' in seen["body"] and b"RIFF" in seen["body"]
    assert out[0].language == "id"
    assert [(w.t0_ms, w.t1_ms, w.text) for w in out[0].words] == [(100, 500, "halo"), (600, 1000, "semua")]


def test_gpu_without_cuda_libraries_uses_the_cpu(monkeypatch: pytest.MonkeyPatch) -> None:
    """A Windows PC with only the NVIDIA driver: the GPU is there, the CUDA 12 libraries are not."""
    import ctranslate2

    monkeypatch.setattr(ctranslate2, "get_cuda_device_count", lambda: 1)
    monkeypatch.setattr(adapters, "CUDA_LIBS", ["no-such-cuda-library"])
    assert adapters.default_model() == ("small", "cpu", "int8")
    monkeypatch.setattr(adapters, "CUDA_LIBS", [])
    assert adapters.default_model() == ("large-v3-turbo", "cuda", "float16")
