# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
import os
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

import pytest
from conftest import MEDIA
from test_transcribe import FakeAdapter

from naraclipper.core import analyze, ffmpeg, progress
from naraclipper.core.errors import Code, EngineError
from naraclipper.core.sources import YtDlp
from naraclipper.worker import loop, stage
from naraclipper.worker.client import Client
from naraclipper.worker.loop import Worker

# --- stage split parity -----------------------------------------------------------------------------


def test_stages_match_analyze_run(tmp_path: Path, yunet: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    # The fixture is a test tone; pretend it is all speech so chunks and transcription really run.
    monkeypatch.setattr(analyze, "speech_map", lambda audio, **kw: [(0, len(audio) * 1000 // 16_000)])
    opts = analyze.Options(chunk_ms=2_000, overlap_ms=500)
    whole = analyze.run(MEDIA / "scenes.mp4", tmp_path / "whole", opts, adapter=FakeAdapter()).out_dir

    d = tmp_path / "stages"
    chunks, _, _ = analyze.prepare(MEDIA / "scenes.mp4", d, opts)
    assert len(chunks) > 1 and not (d / "audio.npy").exists()
    segs = []
    for n in range(len(chunks)):
        segs.append(d / f"segments-{n:03}.json")
        analyze.transcribe_chunk(d / f"audio-{n:03}.npy", segs[-1], None, None, FakeAdapter())
    analyze.align(d / "chunks.json", segs, d / "transcript.json", "fake-1", "fake")
    analyze.vision(d / "work.mp4", d / "media.json", d)
    for name in ("media", "transcript", "signals", "scenes", "faces"):
        assert json.loads((d / f"{name}.json").read_text()) == json.loads((whole / f"{name}.json").read_text()), name


# --- yt-dlp adapter (no network) ---------------------------------------------------------------------


def fake_ytdlp(meta: dict[str, Any], calls: list[list[str]]) -> Any:
    def run(cmd: list[str], **kw: Any) -> subprocess.CompletedProcess[str]:
        calls.append(cmd)
        if "--dump-single-json" in cmd:
            return subprocess.CompletedProcess(cmd, 0, json.dumps(meta), "")
        out = Path(cmd[cmd.index("-o") + 1].replace("%(ext)s", "mp4"))
        out.write_bytes(b"x" * 10)
        return subprocess.CompletedProcess(cmd, 0, "", "")

    return run


def test_ytdlp_checks_limits_before_download(tmp_path: Path) -> None:
    calls: list[list[str]] = []
    yt = YtDlp(fake_ytdlp({"id": "abc", "title": "Kajian: bagian 1/2", "duration": 4000}, calls))
    with pytest.raises(EngineError) as e:
        yt.fetch("https://youtu.be/abc", tmp_path, max_duration_s=3600, max_bytes=100)
    assert e.value.code == Code.DOWNLOAD_FAILED and not e.value.retryable
    assert len(calls) == 1  # metadata only, nothing downloaded

    big = YtDlp(fake_ytdlp({"id": "abc", "duration": 60, "filesize_approx": 10**9}, calls))
    with pytest.raises(EngineError):
        big.fetch("https://youtu.be/abc", tmp_path, 3600, 100)

    calls.clear()
    d = YtDlp(fake_ytdlp({"id": "abc", "title": "Kajian: bagian 1/2", "duration": 61.5}, calls)).fetch(
        "https://youtu.be/abc", tmp_path, 3600, 100
    )
    assert d.duration_ms == 61_500 and d.filename == "Kajian_ bagian 1_2.mp4" and d.path.read_bytes() == b"x" * 10
    assert all("--no-playlist" in c and "--ignore-config" in c for c in calls)


def test_ytdlp_falls_back_to_1080p_when_the_larger_file_is_over_the_limit(tmp_path: Path) -> None:
    calls: list[list[str]] = []

    def run(cmd: list[str], **kw: Any) -> subprocess.CompletedProcess[str]:
        big = "height<=1440" in cmd[cmd.index("-f") + 1]
        meta = {"id": "a", "duration": 60, "height": 1440 if big else 1080, "filesize_approx": 200 if big else 50}
        return fake_ytdlp(meta, calls)(cmd, **kw)  # type: ignore[no-any-return]

    YtDlp(run).fetch("https://youtu.be/a", tmp_path, 3600, max_bytes=100)
    assert "height<=1080" in calls[-1][calls[-1].index("-f") + 1]


# --- stage error mapping ------------------------------------------------------------------------------


def _job(tmp_path: Path, kind: str, params: dict[str, Any] | None = None) -> Path:
    (tmp_path / "in").mkdir(exist_ok=True)
    (tmp_path / "job.json").write_text(json.dumps({"kind": kind, "params": params or {}}))
    return tmp_path


def test_stage_maps_errors(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    def boom(code: Code, retryable: bool = True) -> Any:
        def h(*_: Any) -> Any:
            raise EngineError(code, "x", retryable)

        return h

    monkeypatch.setitem(stage.HANDLERS, "render.final", boom(Code.TOO_SHORT))
    assert stage.run(_job(tmp_path, "render.final"))["error"] == {
        "code": "E_TOO_SHORT", "message": "x", "retryable": False
    }  # fmt: skip
    monkeypatch.setitem(stage.HANDLERS, "render.final", boom(Code.RENDER_FAILED))
    assert stage.run(tmp_path)["error"]["retryable"] is True
    monkeypatch.setitem(stage.HANDLERS, "render.final", boom(Code.DOWNLOAD_FAILED, retryable=False))
    assert stage.run(tmp_path)["error"]["retryable"] is False
    assert stage.run(_job(tmp_path, "analysis.align", {"model": "tiny"}))["error"]["code"] == "INTERNAL"


def test_bundle_zips_clips_and_recipes(tmp_path: Path) -> None:
    import zipfile

    wd = _job(tmp_path, "bundle.zip", {"hash": "h", "recipes": {"clip-01.recipe.json": {"schema_version": 1}}})
    (wd / "in" / "clip-01.mp4").write_bytes(b"video")
    (wd / "in" / "clip-01.srt").write_text("1\n00:00:00,000 --> 00:00:01,000\nhai\n")
    out = stage.run(wd)["result"]
    assert out["files"] == 3
    with zipfile.ZipFile(wd / "out" / "bundle.zip") as z:
        assert sorted(z.namelist()) == ["clip-01.mp4", "clip-01.recipe.json", "clip-01.srt"]
        assert json.loads(z.read("clip-01.recipe.json")) == {"schema_version": 1}
    (tmp_path / "empty").mkdir()
    assert stage.run(_job(tmp_path / "empty", "bundle.zip"))["error"]["code"] == "E_RENDER_FAILED"


def test_suggest_with_candidates_skips_selection(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    from naraclipper.core import moments
    from naraclipper.core.recipe import build as builder

    def no_pick(*_: Any, **__: Any) -> Any:
        raise AssertionError("moments must not be picked again")

    built: list[tuple[Any, ...]] = []
    monkeypatch.setattr(moments, "pick", no_pick)

    def fake_build(i: Path, segs: Any, aspect: str, style: str, **kw: Any) -> Any:
        built.append((segs, aspect, style))
        return {"r": 1}, []

    monkeypatch.setattr(builder, "build", fake_build)
    cand = {
        "start_ms": 1000,
        "end_ms": 31_000,
        "score": 0.8,
        "title": "T",
        "reason": "R",
        "hashtags": [],
        "method": "llm",
    }
    params = {"aspect": "1:1", "style": "kotak", "candidates": [cand]}
    job = _job(tmp_path, "moments.suggest", params)
    (job / "in" / "transcript.json").write_text(json.dumps({"language": "id", "speech": [], "segments": []}))
    (job / "in" / "signals.json").write_text(json.dumps({"hop_ms": 100, "energy_db": []}))
    out = stage.run(job)["result"]
    assert built == [([{"start_ms": 1000, "end_ms": 31_000}], "1:1", "kotak")]
    c = out["clips"][0]
    assert (c["start_ms"], c["end_ms"], c["title"], c["method"], c["recipe"]) == (1000, 31_000, "T", "llm", {"r": 1})


def test_suggest_passes_the_model_chain_in_order(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    from naraclipper.core import moments

    got: list[Any] = []

    def fake_pick(i: Path, settings: Any, adapter: Any) -> Any:
        got.append(adapter)
        return moments.Result([])

    monkeypatch.setattr(moments, "pick", fake_pick)
    llms = [
        {"protocol": "claude", "model": "opus", "api_key": "k1", "base_url": None},
        {"protocol": "openai", "model": "qwen3", "api_key": "", "base_url": "http://gpu:11434/v1"},
    ]
    stage.run(_job(tmp_path, "moments.suggest", {"llms": llms}))
    assert [a.name for a in got[0]] == ["claude:opus", "openai:qwen3@http://gpu:11434/v1"]
    (tmp_path / "none").mkdir()
    stage.run(_job(tmp_path / "none", "moments.suggest", {"llms": None}))
    assert got[1] == []


def test_ping_stage_reports_instead_of_failing(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    from naraclipper.core.moments import llm

    def down(self: Any, system: str, user: str, schema: dict[str, Any]) -> str:
        raise llm.LlmUnavailable(f"{self.name}: HTTP 401")

    monkeypatch.setattr(llm.OpenAICompatible, "complete", down)
    out = stage.run(
        _job(tmp_path, "llm.ping", {"llm": {"protocol": "openai", "model": "qwen3", "base_url": "http://x/v1"}})
    )
    assert out["result"] == {"ok": False, "model": "qwen3", "error": "openai:qwen3@http://x/v1: HTTP 401"}


# --- worker loop against a fake server ---------------------------------------------------------------


class FakeServer:
    def __init__(self, jobs: list[dict[str, Any]], files: dict[str, bytes], cancel_after: int | None = None) -> None:
        self.jobs, self.files, self.cancel_after = jobs, files, cancel_after
        self.calls: list[tuple[str, Any]] = []
        self.uploaded: dict[str, bytes] = {}
        self.heartbeats = 0
        srv = self

        class H(BaseHTTPRequestHandler):
            def _send(self, data: Any, status: int = 200) -> None:
                body = json.dumps({"data": data, "status": {"code": status}}).encode()
                self.send_response(status)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_POST(self) -> None:  # noqa: N802
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])) or b"{}")
                path = self.path.removeprefix("/worker/v1")
                srv.calls.append((path, body))
                if path == "/register":
                    return self._send({"worker_id": "w1", "heartbeat_s": 0.2, "lease_s": 60})
                if path == "/claim":
                    return self._send(srv.jobs.pop(0) if srv.jobs else None)
                if path.endswith("/heartbeat"):
                    srv.heartbeats += 1
                    cancel = srv.cancel_after is not None and srv.heartbeats >= srv.cancel_after
                    return self._send({"lease_until": "x", "cancel": cancel})
                if path.endswith("/uploads"):
                    return self._send({"urls": {f: f"{srv.url}/put/{f}" for f in body["files"]}})
                return self._send(None)

            def do_GET(self) -> None:  # noqa: N802
                data = srv.files[self.path.removeprefix("/get/")]
                self.send_response(200)
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def do_PUT(self) -> None:  # noqa: N802
                srv.uploaded[self.path.removeprefix("/put/")] = self.rfile.read(int(self.headers["Content-Length"]))
                self._send(None)

            def log_message(self, *_: Any) -> None:
                pass

        self.httpd = ThreadingHTTPServer(("127.0.0.1", 0), H)
        self.url = f"http://127.0.0.1:{self.httpd.server_address[1]}"
        threading.Thread(target=self.httpd.serve_forever, daemon=True).start()

    def finished(self) -> list[tuple[str, Any]]:
        return [(p, b) for p, b in self.calls if p.endswith(("/complete", "/fail"))]


def run_one(srv: FakeServer, **kw: Any) -> Worker:
    w = Worker(Client(srv.url, "ncw_test"), poll=(0.05, 0.05), **kw)
    w.register()
    w.work(srv.jobs.pop(0))
    return w


def test_happy_path_uploads_and_completes(tmp_path: Path) -> None:
    files = {"chunks.json": json.dumps({"speech": [], "chunks": []}).encode()}
    job = {"id": "j1", "kind": "analysis.align", "inputs": {"chunks.json": "/get/chunks.json"},
           "params": {"model": "tiny"}}  # fmt: skip
    srv = FakeServer([], files)
    job["inputs"] = {"chunks.json": f"{srv.url}/get/chunks.json"}
    srv.jobs.append(job)
    run_one(srv)
    [(path, body)] = srv.finished()
    assert path == "/jobs/j1/complete"
    assert body["result"]["warnings"][0]["code"] == "E_NO_SPEECH" and body["result"]["language"] is None
    assert json.loads(srv.uploaded["transcript.json"])["segments"] == []
    assert ("/jobs/j1/uploads", {"files": ["transcript.json"]}) in srv.calls


@pytest.fixture
def slow_stage(monkeypatch: pytest.MonkeyPatch) -> None:
    """The stage process sleeps instead of working, so only a kill ends it early."""
    spawn = loop._spawn
    monkeypatch.setattr(loop, "_spawn", lambda cmd: spawn([sys.executable, "-c", "import time; time.sleep(30)"]))


def test_cancel_via_heartbeat_kills_stage(slow_stage: None) -> None:
    srv = FakeServer([{"id": "j2", "kind": "render.final", "inputs": {}, "params": {}}], {}, cancel_after=2)
    t = time.monotonic()
    run_one(srv)
    assert time.monotonic() - t < 5
    assert srv.finished() == [("/jobs/j2/fail", {"code": "CANCELED", "message": "canceled"})]


def test_sigterm_releases_job_after_grace(slow_stage: None) -> None:
    srv = FakeServer([{"id": "j3", "kind": "render.final", "inputs": {}, "params": {}}], {})
    w = Worker(Client(srv.url, "ncw_test"), grace_s=0.5)
    w.register()
    threading.Timer(0.3, w.shutdown).start()
    t = time.monotonic()
    w.work(srv.jobs.pop(0))
    assert time.monotonic() - t < 5
    [(path, body)] = srv.finished()
    assert path == "/jobs/j3/fail" and body["released"] is True
    w.run()  # stopping: returns at once without claiming
    assert not any(p == "/claim" for p, _ in srv.calls)


def test_lifeline_stdin_registers_and_stops(tmp_path: Path) -> None:
    """Desktop mode: the worker registers while its stdin lifeline is open (on
    Windows a pipe read by another thread used to hang every child start) and
    stops once the launcher closes it."""
    srv = FakeServer([], {})
    env = {**os.environ, "NARACLIPPER_LIFELINE": "stdin", "NARACLIPPER_WORKER_TOKEN": "ncw_test",
           "NARACLIPPER_SERVER": srv.url, "NARACLIPPER_CACHE": str(tmp_path)}  # fmt: skip
    cmd = [sys.executable, "-m", "naraclipper", "worker", "--grace", "1"]
    p = subprocess.Popen(cmd, stdin=subprocess.PIPE, env=env)
    try:
        deadline = time.monotonic() + 30
        while not any(path == "/register" for path, _ in srv.calls) and time.monotonic() < deadline:
            time.sleep(0.1)
        assert any(path == "/register" for path, _ in srv.calls)
        assert p.poll() is None
        assert p.stdin
        p.stdin.close()
        assert p.wait(20) == 0
    finally:
        if p.poll() is None:
            p.kill()


def test_stage_progress_reaches_the_heartbeat(monkeypatch: pytest.MonkeyPatch) -> None:
    code = "import sys, time, pathlib; pathlib.Path(sys.argv[1], 'progress').write_text('0.5'); time.sleep(30)"
    spawn = loop._spawn
    monkeypatch.setattr(loop, "_spawn", lambda cmd: spawn([sys.executable, "-c", code, cmd[-1]]))
    srv = FakeServer([{"id": "j5", "kind": "media.prepare", "inputs": {}, "params": {}}], {}, cancel_after=10)
    run_one(srv)
    assert {"progress": 0.5} in [b for p, b in srv.calls if p.endswith("/heartbeat")]


def test_ffmpeg_reports_progress_and_keeps_its_errors(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    seen: list[float] = []
    monkeypatch.setattr(progress, "_last", -1e9)
    monkeypatch.setattr(progress, "_sink", seen.append)
    src = ["-f", "lavfi", "-i", "testsrc=s=320x180:r=30:d=4"]
    with progress.part(0.5, 1.0):
        # -re plays in real time, so there is something to report on a fast machine
        assert ffmpeg.run(["-re", *src, "-f", "null", "-"], 60, duration_ms=4000).returncode == 0
    assert len(seen) >= 3 and seen == sorted(seen) and seen[0] >= 0.5 and 0.8 < seen[-1] <= 1.0
    bad = ffmpeg.run(["-i", str(tmp_path / "missing.mp4"), "-f", "null", "-"], 60, duration_ms=4000)
    assert bad.returncode != 0 and "missing.mp4" in bad.stderr
    with pytest.raises(EngineError) as e:
        ffmpeg.run(["-re", *src, "-f", "null", "-"], 0.5, duration_ms=4000)
    assert e.value.code == Code.RESOURCE_LIMIT


def test_download_progress_counts_the_files_on_disk(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    seen: list[float] = []
    monkeypatch.setattr(progress, "_last", -1e9)
    monkeypatch.setattr(progress, "_sink", seen.append)

    def run(cmd: list[str], **kw: Any) -> subprocess.CompletedProcess[str]:
        if "--dump-single-json" in cmd:
            assert "height<=1440" in cmd[cmd.index("-f") + 1]  # sized for the format we download
            return subprocess.CompletedProcess(cmd, 0, json.dumps({"id": "a", "duration": 60, "filesize_approx": 100}))
        (tmp_path / "download.f137.mp4.part").write_bytes(b"x" * 25)
        time.sleep(1.3)
        (tmp_path / "download.f137.mp4.part").rename(tmp_path / "download.mp4")
        return subprocess.CompletedProcess(cmd, 0, "", "")

    YtDlp(run).fetch("https://youtu.be/a", tmp_path, max_duration_s=3600, max_bytes=1000)
    assert seen == [0.25]


def test_workers_say_what_they_draw() -> None:
    assert loop.capabilities(["render.final"])["kinds"] == ["render.final", "render.watermark", "render.hook"]
    assert loop.capabilities(["moments.suggest"])["kinds"] == ["moments.suggest", "render.hook"]
