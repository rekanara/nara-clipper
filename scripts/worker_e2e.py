# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara

"""Drive clip runs through a real server and a real worker (M5 + M6 acceptance).

Signs in, creates a worker token, uploads VIDEO through the resumable upload
API, starts a run, launches the worker (local process or a container on its own
network), waits for the run to finish and checks a rendered clip. Then asks for
the ZIP (built by the worker) and checks its files, and reruns with another
aspect and another duration, checking that the analysis is not redone.

Usage: python scripts/worker_e2e.py API_URL VIDEO [--docker IMAGE --host-addr IP]
"""

import argparse
import hashlib
import io
import json
import os
import signal
import subprocess
import sys
import tempfile
import time
import uuid
import zipfile
from collections.abc import Callable
from pathlib import Path

import httpx

PART = 16 << 20


def data(r: httpx.Response) -> dict:
    if r.status_code >= 400:
        sys.exit(f"{r.request.method} {r.request.url}: {r.status_code} {r.text}")
    return r.json()["data"]


def upload(api: httpx.Client, video: Path) -> str:
    body = video.read_bytes()
    parts = [body[i : i + PART] for i in range(0, len(body), PART)]
    digests = [hashlib.sha256(p).digest() for p in parts]
    whole = hashlib.sha256(b"".join(digests)).hexdigest()
    up = data(api.post("/uploads", json={"filename": video.name, "sizeBytes": len(body), "sha256": whole}))
    if up.get("source"):
        return str(up["source"]["id"])
    uid = up["upload"]["id"]
    for n, (p, d) in enumerate(zip(parts, digests, strict=True), 1):
        u = data(api.post(f"/uploads/{uid}/parts/{n}/url", json={"sha256": d.hex()}))
        httpx.put(u["url"], content=p, headers=u["headers"]).raise_for_status()
    data(api.post(f"/uploads/{uid}/complete"))
    return str(data(api.post("/sources", json={"uploadId": uid}))["source"]["id"])


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("api")
    ap.add_argument("video", type=Path)
    ap.add_argument("--docker", help="run the worker from this image on an isolated network")
    ap.add_argument("--host-addr", help="address the container uses to reach the API (no inbound to the worker)")
    ap.add_argument("--timeout", type=int, default=900)
    a = ap.parse_args()

    root = a.api.rstrip("/")
    login = httpx.post(f"{root}/api/v1/auth/login", json={"email": os.environ["SUPER_ADMIN_EMAIL"], "password": os.environ["SUPER_ADMIN_PASSWORD"]})
    tok = data(login)["accessToken"]
    api = httpx.Client(base_url=f"{root}/api/v1", headers={"Authorization": f"Bearer {tok}"}, timeout=60)

    worker_token = data(api.post("/workers", json={"name": f"e2e-{uuid.uuid4().hex[:6]}"}))["token"]
    source = upload(api, a.video)
    run = data(api.post("/runs", json={"sourceId": source, "clips": 2, "minMs": 5000, "maxMs": 20000}, headers={"Idempotency-Key": uuid.uuid4().hex}))
    print(f"run {run['id']} {run['status']}", flush=True)

    cache = tempfile.mkdtemp(prefix="nc-e2e-")
    if a.docker:
        net = f"nc-e2e-{uuid.uuid4().hex[:6]}"
        subprocess.run(["docker", "network", "create", net], check=True, capture_output=True)
        server = f"http://{a.host_addr}:{root.rsplit(':', 1)[1]}"
        cmd = ["docker", "run", "--rm", "--name", net, "--network", net, "-e", f"NARACLIPPER_SERVER={server}",
               "-e", f"NARACLIPPER_WORKER_TOKEN={worker_token}", "-e", "NARACLIPPER_WHISPER_MODEL=" + os.environ.get("NARACLIPPER_WHISPER_MODEL", "tiny"),
               a.docker]  # fmt: skip
        print(f"worker: container on network {net}, no published ports, server {server}", flush=True)
    else:
        net = ""
        env = {**os.environ, "NARACLIPPER_WORKER_TOKEN": worker_token, "NARACLIPPER_CACHE": cache}
        env.setdefault("NARACLIPPER_WHISPER_MODEL", "tiny")
        cmd = ["uv", "run", "--project", "engine", "naraclipper", "worker", "--server", root]
    proc = subprocess.Popen(cmd, env=None if a.docker else env)  # noqa: S603

    terminal = ("DONE", "DONE_WITH_WARNINGS", "FAILED", "CANCELED")

    def wait(run_id: str, done: Callable[[dict], bool]) -> dict:
        seen, v = "", {}
        deadline = time.time() + a.timeout
        while time.time() < deadline:
            v = data(api.get(f"/runs/{run_id}"))
            if v["status"] != seen:
                seen = v["status"]
                print(f"  {seen} {v['progress']:.2f}", flush=True)
            if done(v):
                return v
            if proc.poll() is not None:
                sys.exit(f"worker exited with {proc.returncode}")
            time.sleep(2)
        sys.exit(f"timeout waiting for run {run_id}")

    def finished(run_id: str) -> dict:
        v = wait(run_id, lambda v: v["status"] in terminal)
        print(json.dumps({k: v.get(k) for k in ("status", "warnings", "error")}, ensure_ascii=False))
        if v["status"] not in ("DONE", "DONE_WITH_WARNINGS") or not any(c["status"] == "READY" for c in v["clips"]):
            sys.exit("run did not produce a ready clip")
        return v

    def analysis_jobs() -> int:
        kinds = ("media.prepare", "analysis.transcribe", "analysis.vision", "analysis.align")
        return sum(int(api.get("/jobs", params={"kind": k, "limit": 1}).json()["meta"]["total"]) for k in kinds)

    def probe(url: str) -> dict:
        with tempfile.NamedTemporaryFile(suffix=".mp4") as f:
            f.write(httpx.get(url).raise_for_status().content)
            f.flush()
            out = subprocess.run(["ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", f.name], capture_output=True, check=True)
        return json.loads(out.stdout)

    ok = True
    try:
        v = finished(run["id"])
        ready = [c for c in v["clips"] if c["status"] == "READY"]
        p = probe(ready[0]["videoUrl"])
        video = next(s for s in p["streams"] if s["codec_type"] == "video")
        print(f"clip 1: {video['width']}x{video['height']} {video['codec_name']}, {len(ready)} ready of {len(v['clips'])}")
        ok &= (video["width"], video["height"]) == (1080, 1920)

        # ZIP built by the worker (PRD 6.5): MP4 + SRT + recipe per ready clip.
        r = api.post(f"/runs/{run['id']}/bundle")
        print(f"bundle: {r.status_code} {data(r)['status']}", flush=True)
        b = wait(run["id"], lambda v: v["bundle"]["status"] in ("READY", "FAILED"))["bundle"]
        if b["status"] != "READY":
            sys.exit("bundle failed")
        with zipfile.ZipFile(io.BytesIO(httpx.get(b["url"]).raise_for_status().content)) as z:
            names = sorted(z.namelist())
        want = sorted(f"clip-{c['rank']:02d}.{ext}" for c in ready for ext in ("mp4", "srt", "recipe.json"))
        print(f"zip: {names}")
        ok &= names == want

        # Rerun: other aspect keeps the moments, other duration picks again; no new analysis either way.
        before = analysis_jobs()
        for body in ({"aspect": "1:1"}, {"minMs": 15000, "maxMs": 30000}):
            r2 = data(api.post(f"/runs/{run['id']}/rerun", json=body, headers={"Idempotency-Key": uuid.uuid4().hex}))
            print(f"rerun {body}: {r2['id']} {r2['status']}", flush=True)
            v2 = finished(r2["id"])
            c = next(c for c in v2["clips"] if c["status"] == "READY")
            vs = next(s for s in probe(c["videoUrl"])["streams"] if s["codec_type"] == "video")
            dur = c["durationMs"] / 1000
            print(f"  clip: {vs['width']}x{vs['height']}, {dur:.1f}s", flush=True)
            if "aspect" in body:
                ok &= vs["width"] == vs["height"] and [x["startMs"] for x in v2["clips"]] == [x["startMs"] for x in v["clips"]]
            else:
                ok &= dur <= 30.5
        after = analysis_jobs()
        print(f"analysis jobs before/after reruns: {before}/{after}")
        ok &= after == before
    finally:
        if a.docker:
            subprocess.run(["docker", "stop", "-t", "130", net], capture_output=True)
            subprocess.run(["docker", "network", "rm", net], capture_output=True)
        else:
            proc.send_signal(signal.SIGTERM)
        proc.wait(timeout=180)
    print(f"worker exit {proc.returncode}; {'PASS' if ok else 'FAIL'}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
