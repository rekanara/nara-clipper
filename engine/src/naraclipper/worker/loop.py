# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Claim -> work -> report loop (PRD 6.2, 6.5; decision M5 A9).

One job at a time. The job runs in its own process group; a heartbeat thread extends the lease and
picks up a cancel, which kills the group within one heartbeat. SIGTERM stops claiming, lets the running
job finish within the grace period, or releases it back to the queue.
"""

import contextlib
import json
import logging
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

import httpx

from naraclipper import __version__
from naraclipper.worker.client import ApiError, Client, Interrupted
from naraclipper.worker.stage import KINDS

log = logging.getLogger("naraclipper.worker")
SCHEMA_VERSIONS = [1]


class Fatal(Exception):
    """The server refused this worker (bad token, unsupported version): retrying will not help."""


@dataclass
class _Job:
    id: str
    cancel: threading.Event = field(default_factory=threading.Event)  # server asked to stop
    lost: threading.Event = field(default_factory=threading.Event)  # lease gone: drop silently
    stop: threading.Event = field(default_factory=threading.Event)  # any of the above, or release
    progress: float = 0.0


def capabilities(kinds: list[str]) -> dict[str, Any]:
    gpu, vram = False, 0.0
    try:
        from naraclipper.core.transcribe.adapters import cuda_devices

        gpu = cuda_devices() > 0
    except Exception:  # noqa: BLE001 - no CUDA runtime means CPU
        pass
    if gpu and shutil.which("nvidia-smi"):
        out = subprocess.run(
            ["nvidia-smi", "--query-gpu=memory.total", "--format=csv,noheader,nounits"],
            capture_output=True, text=True, check=False,
        ).stdout  # fmt: skip
        vram = round(max((float(x) for x in out.split()), default=0) / 1024, 1)
    encoders: list[str] = []
    try:
        from naraclipper.core.render import pick_encoder

        encoders = [pick_encoder()]
    except Exception:  # noqa: BLE001 - reported to the server as "no encoder"
        pass
    from naraclipper.core.models import ASD, YUNET, models_dir

    have = {"yunet": YUNET, "lr-asd": ASD}
    models = [k for k, m in have.items() if (models_dir() / m.sha256[:16] / m.name).exists()]
    return {
        "engine_version": __version__,
        "schema_versions": SCHEMA_VERSIONS,
        # render.watermark is no job: it tells the server this engine draws watermarks (D60).
        "kinds": [*kinds, *(["render.watermark"] if "render.final" in kinds else []), "render.hook"],
        "gpu": gpu,
        "vram_gb": vram,
        "encoders": encoders,
        "models": models,
    }


class Worker:
    def __init__(
        self,
        client: Client,
        kinds: list[str] | None = None,
        grace_s: float = 120,
        poll: tuple[float, float] = (2, 10),
    ) -> None:
        self.client = client
        self.kinds = kinds or KINDS
        self.grace_s = grace_s
        self.poll = poll
        self.heartbeat_s = 10.0
        self.stopping = threading.Event()
        self.deadline: float | None = None  # monotonic time the running job must be released by
        self.job: _Job | None = None

    # --- lifecycle -------------------------------------------------------------------------------

    def shutdown(self, *_: Any) -> None:
        """SIGTERM: stop claiming; the running job gets `grace_s` to finish."""
        if not self.stopping.is_set():
            log.info("stopping: no new jobs, %ss grace for the running one", self.grace_s)
            self.deadline = time.monotonic() + self.grace_s
            self.stopping.set()

    def register(self) -> None:
        try:
            data = self.client.post("/register", capabilities(self.kinds))
        except ApiError as e:
            if e.status in (401, 403, 426):
                raise Fatal(str(e)) from e
            raise
        self.heartbeat_s = float(data.get("heartbeat_s", 10))
        log.info("registered as %s (engine %s)", data.get("worker_id"), __version__)

    def run(self) -> None:
        self.register()
        wait = self.poll[0]
        while not self.stopping.is_set():
            try:
                job = self.client.post("/claim", {})
            except ApiError as e:
                if e.status in (401, 403, 426):
                    raise Fatal(str(e)) from e
                log.warning("claim failed: %s", e)
                job = None
            except httpx.TransportError as e:
                log.warning("server unreachable: %s", e)
                job = None
            if job is None:
                self.stopping.wait(wait)
                wait = min(wait * 2, self.poll[1])
                continue
            wait = self.poll[0]
            self.work(job)

    # --- one job ---------------------------------------------------------------------------------

    def work(self, job: dict[str, Any]) -> None:
        j = self.job = _Job(job["id"])
        logger = logging.LoggerAdapter(log, {"job_id": j.id, "kind": job["kind"]})
        done, started = threading.Event(), time.monotonic()
        hb = threading.Thread(target=self._heartbeat, args=(j, done), daemon=True)
        hb.start()
        wd = Path(tempfile.mkdtemp(prefix="naraclipper-job-"))
        try:
            outcome = self._execute(job, j, wd)
        finally:
            done.set()
            hb.join()
            shutil.rmtree(wd, ignore_errors=True)
            self.job = None
        if j.lost.is_set():
            logger.warning("lease lost; result dropped")
            return
        path, body = outcome
        try:
            self.client.post(f"/jobs/{j.id}/{path}", body)
        except (ApiError, httpx.TransportError) as e:
            logger.warning("%s not accepted: %s", path, e)  # the lease expires and the server retries
            return
        outcome_text = path if path == "complete" else f"fail {body.get('code')}"
        logger.info("%s %s after %.0f s", job["kind"], outcome_text, time.monotonic() - started)

    def _heartbeat(self, j: _Job, done: threading.Event) -> None:
        while not done.wait(self.heartbeat_s):
            try:
                data = self.client.post(f"/jobs/{j.id}/heartbeat", {"progress": round(j.progress, 3)})
            except ApiError as e:
                if e.status in (404, 409):
                    j.lost.set()
                    j.stop.set()
                    return
                log.warning("heartbeat failed: %s", e)
                continue
            except httpx.TransportError as e:
                log.warning("heartbeat failed: %s", e)
                continue
            if data and data.get("cancel"):
                j.cancel.set()
                j.stop.set()

    def _released(self) -> bool:
        return self.deadline is not None and time.monotonic() >= self.deadline

    def _execute(self, job: dict[str, Any], j: _Job, wd: Path) -> tuple[str, dict[str, Any]]:
        try:
            (wd / "in").mkdir()
            for name, url in (job.get("inputs") or {}).items():
                self._check(j)
                self.client.download(url, wd / "in" / name, j.stop)
            j.progress = 0.1
            (wd / "job.json").write_text(json.dumps({"kind": job["kind"], "params": job.get("params") or {}}))
            res = self._stage(wd, j)
            if "error" in res:
                log.warning("%s: %s", job["kind"], res["error"].get("message"))
                return "fail", res["error"]
            j.progress = 0.9
            out = sorted(p for p in (wd / "out").iterdir() if p.is_file())
            if out:
                urls = self.client.post(f"/jobs/{j.id}/uploads", {"files": [p.name for p in out]})["urls"]
                for p in out:
                    self._check(j)
                    self.client.upload(urls[p.name], p, j.stop)
            return "complete", {"result": res["result"]}
        except Interrupted:
            if j.cancel.is_set():
                return "fail", {"code": "CANCELED", "message": "canceled"}
            return "fail", {"code": "INTERNAL", "message": "worker shutting down", "released": True}
        except (httpx.HTTPError, ApiError, OSError) as e:
            return "fail", {"code": "INTERNAL", "message": f"transfer failed: {e}"[:500], "retryable": True}

    def _check(self, j: _Job) -> None:
        if self._released():
            j.stop.set()
        if j.stop.is_set():
            raise Interrupted

    def _stage(self, wd: Path, j: _Job) -> dict[str, Any]:
        p = _spawn([sys.executable, "-m", "naraclipper.worker.stage", str(wd)])
        try:
            while True:
                try:
                    p.wait(timeout=0.5)
                    break
                except subprocess.TimeoutExpired:
                    self._check(j)
                    # Transfers are the first and last tenth. No file yet, or caught mid-write: next time.
                    with contextlib.suppress(OSError, ValueError):
                        j.progress = 0.1 + 0.8 * float((wd / "progress").read_text())
        except Interrupted:
            _kill_tree(p)
            p.wait()
            raise
        result = wd / "result.json"
        if not result.exists():
            msg = f"stage process exited with code {p.returncode}"
            return {"error": {"code": "INTERNAL", "message": msg, "retryable": True}}
        out: dict[str, Any] = json.loads(result.read_text())
        return out


def _spawn(cmd: list[str]) -> "subprocess.Popen[bytes]":
    """Start a stage in its own process group, so it and its FFmpeg can be killed together.

    Its stdin is empty, never ours: ours may be the desktop lifeline pipe, and on
    Windows starting a process that inherits a pipe another thread is reading hangs.
    """
    if sys.platform == "win32":
        flags = subprocess.CREATE_NEW_PROCESS_GROUP | subprocess.CREATE_NO_WINDOW
        return subprocess.Popen(cmd, stdin=subprocess.DEVNULL, creationflags=flags)
    return subprocess.Popen(cmd, stdin=subprocess.DEVNULL, start_new_session=True)


def _kill_tree(p: "subprocess.Popen[bytes]") -> None:
    if sys.platform == "win32":
        # No process groups to signal on Windows: taskkill /T walks the tree.
        subprocess.run(["taskkill", "/T", "/F", "/PID", str(p.pid)], capture_output=True, check=False)
    else:
        os.killpg(p.pid, signal.SIGKILL)


class _Health(BaseHTTPRequestHandler):
    worker: Worker

    def do_GET(self) -> None:  # noqa: N802 - http.server API
        if self.path != "/health":
            self.send_error(404)
            return
        job = self.worker.job
        body = json.dumps({"status": "stopping" if self.worker.stopping.is_set() else "ok",
                           "job": job.id if job else None}).encode()  # fmt: skip
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_: Any) -> None:
        pass


def serve_health(worker: Worker, addr: str) -> ThreadingHTTPServer:
    host, _, port = addr.rpartition(":")
    handler = type("Health", (_Health,), {"worker": worker})
    srv = ThreadingHTTPServer((host or "127.0.0.1", int(port)), handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


def main(server: str, token: str, kinds: list[str] | None, health_addr: str | None, grace_s: float) -> int:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
    logging.getLogger("httpx").setLevel(logging.WARNING)  # request lines carry signed URLs
    w = Worker(Client(server, token), kinds, grace_s)
    signal.signal(signal.SIGTERM, w.shutdown)
    signal.signal(signal.SIGINT, w.shutdown)
    if os.environ.get("NARACLIPPER_LIFELINE") == "stdin":
        # The desktop launcher holds our stdin open; EOF means it quit or died,
        # so stop too instead of polling a server that is gone. Works on Windows,
        # where a windowless process gets no SIGTERM. The pipe moves to a private
        # (non-inheritable) fd and stdin becomes empty: on Windows, starting any
        # child that inherits a pipe another thread is reading hangs.
        lifeline = os.dup(0)
        null = os.open(os.devnull, os.O_RDONLY)
        os.dup2(null, 0)
        os.close(null)

        def watch() -> None:
            while os.read(lifeline, 4096):
                pass
            w.shutdown()

        threading.Thread(target=watch, daemon=True).start()
    if health_addr:
        serve_health(w, health_addr)
    try:
        w.run()
    except Fatal as e:
        log.error("refused by server: %s", e)
        return 1
    return 0
