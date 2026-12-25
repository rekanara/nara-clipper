# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Drive clip runs through a real server and a real worker (M5 + M6 acceptance).

Signs in, creates a worker token, uploads VIDEO through the resumable upload
API, starts a run, launches the worker (local process or a container on its own
network), waits for the run to finish and checks a rendered clip. Then asks for
the ZIP (built by the worker) and checks its files, and reruns with another
aspect and another duration, checking that the analysis is not redone. Then
kills the worker (SIGKILL) while it holds a render job, starts it again and
checks the run still finishes (PRD 8.2). Last, runs `naraclipper auto` offline
on the same video with the models the worker already downloaded.

Usage: python scripts/worker_e2e.py API_URL VIDEO [--docker IMAGE --host-addr IP]
"""

import argparse
import atexit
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
    model = os.environ.get("NARACLIPPER_WHISPER_MODEL", "tiny")
    net = f"nc-e2e-{uuid.uuid4().hex[:6]}"
    data_vol = net  # docker: models + HF cache shared by both worker runs and the offline CLI
    if a.docker:
        subprocess.run(["docker", "network", "create", net], check=True, capture_output=True)
        atexit.register(lambda: [subprocess.run(["docker", k, "rm", net], capture_output=True) for k in ("network", "volume")])
        server = f"http://{a.host_addr}:{root.rsplit(':', 1)[1]}"
        print(f"worker: container on network {net}, no published ports, server {server}", flush=True)

    def start(n: int) -> subprocess.Popen[bytes]:
        if a.docker:
            cmd = ["docker", "run", "--rm", "--name", f"{net}-{n}", "--network", net, "-v", f"{data_vol}:/data",
                   "--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
                   "-e", f"NARACLIPPER_SERVER={server}", "-e", f"NARACLIPPER_WORKER_TOKEN={worker_token}",
                   "-e", f"NARACLIPPER_WHISPER_MODEL={model}", a.docker]  # fmt: skip
            return subprocess.Popen(cmd)  # noqa: S603
        env = {**os.environ, "NARACLIPPER_WORKER_TOKEN": worker_token, "NARACLIPPER_CACHE": cache, "NARACLIPPER_WHISPER_MODEL": model}
        cmd = ["uv", "run", "--project", "engine", "naraclipper", "worker", "--server", root]
        return subprocess.Popen(cmd, env=env, start_new_session=True)  # noqa: S603 - own group: kill uv and its child

    def kill(p: subprocess.Popen[bytes], n: int) -> None:
        if a.docker:
            subprocess.run(["docker", "kill", f"{net}-{n}"], capture_output=True)
        else:
            os.killpg(p.pid, signal.SIGKILL)
        p.wait(timeout=60)

    workers = [start(0)]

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
            if workers[-1].poll() is not None:
                sys.exit(f"worker exited with {workers[-1].returncode}")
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

        # Editor (M11): clip 1 one second shorter with a title; it renders again as version 2.
        c1 = ready[0]
        ed = data(api.get(f"/runs/{run['id']}/clips/{c1['id']}/editor"))
        rec = ed["recipe"]
        rec["segments"][-1]["end_ms"] -= 1000
        dur_ms = sum(s["end_ms"] - s["start_ms"] for s in rec["segments"])
        rec["captions"]["words"] = [
            {**w, "t1_ms": min(w["t1_ms"], dur_ms)} for w in rec["captions"]["words"] if w["t0_ms"] < dur_ms
        ]
        rec["layout"] = [{**s, "to_ms": min(s["to_ms"], dur_ms)} for s in rec.get("layout", []) if s["from_ms"] < dur_ms]
        for cam in rec.get("camera", {}).values():
            cam["keyframes"] = [k for k in cam["keyframes"] if k["t_ms"] <= dur_ms]
        rec["overlays"] = [{"type": "title", "text": "Edit e2e", "from_ms": 0, "to_ms": 2000, "anchor": "top_left"}]
        data(api.put(f"/runs/{run['id']}/clips/{c1['id']}/recipe", json={"version": ed["clip"]["version"], "recipe": rec}))

        def edited(v: dict) -> bool:
            c = next(x for x in v["clips"] if x["id"] == c1["id"])
            return c["version"] == 2 and c["status"] in ("READY", "FAILED")

        c = next(x for x in wait(run["id"], edited)["clips"] if x["id"] == c1["id"])
        got = float(probe(c["videoUrl"])["format"]["duration"]) if c["status"] == "READY" else 0
        print(f"edit: clip 1 v{c['version']} {c['status']}, {got:.2f}s (want {dur_ms / 1000:.2f}s)", flush=True)
        ok &= c["status"] == "READY" and abs(got - dur_ms / 1000) < 0.3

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

        # Worker dies mid-render, comes back: the lease expires, the job is requeued and the run still finishes.
        r3 = data(api.post(f"/runs/{run['id']}/rerun", json={"aspect": "16:9"}, headers={"Idempotency-Key": uuid.uuid4().hex}))
        deadline = time.time() + a.timeout
        while time.time() < deadline:
            held = api.get("/jobs", params={"runId": r3["id"], "kind": "render.final", "status": "RUNNING"}).json()["data"]
            held = held or api.get("/jobs", params={"runId": r3["id"], "kind": "render.final", "status": "CLAIMED"}).json()["data"]
            if held:
                break
            time.sleep(0.1)
        else:
            sys.exit("render job never started")
        kill(workers[-1], len(workers) - 1)
        print(f"killed worker holding {held[0]['id']} ({held[0]['status']}); restarting", flush=True)
        workers.append(start(len(workers)))
        finished(r3["id"])
        jobs = api.get("/jobs", params={"runId": r3["id"], "kind": "render.final"}).json()["data"]
        job = next(j for j in jobs if j["id"] == held[0]["id"])
        print(f"  killed job: {job['status']} after {job['attempts']} attempts", flush=True)
        ok &= job["status"] == "SUCCEEDED" and job["attempts"] >= 2
    finally:
        last = workers[-1]
        if a.docker:
            subprocess.run(["docker", "stop", "-t", "130", f"{net}-{len(workers) - 1}"], capture_output=True)
        else:
            os.killpg(last.pid, signal.SIGTERM)
        last.wait(timeout=180)
    print(f"worker exit {last.returncode}")

    # Offline CLI (PRD 8.3): same video, models from the worker's cache, no network.
    out = Path(tempfile.mkdtemp(prefix="nc-cli-"))
    args = ["auto", "--clips", "2", "--min", "5", "--max", "20", "--model", model, "--json"]
    if a.docker:
        out.chmod(0o777)
        cmd = ["docker", "run", "--rm", "--network", "none", "-e", "HF_HUB_OFFLINE=1", "-e", "NARACLIPPER_CACHE=/out/cache",
               "-v", f"{data_vol}:/data", "-v", f"{a.video.resolve()}:/in/{a.video.name}:ro", "-v", f"{out}:/out",
               "--entrypoint", "naraclipper", a.docker, *args, f"/in/{a.video.name}", "--out", "/out/clips"]  # fmt: skip
        env = None
    else:
        cmd = ["uv", "run", "--project", "engine", "naraclipper", *args, str(a.video), "--out", str(out / "clips")]
        env = {**os.environ, "HF_HUB_OFFLINE": "1", "NARACLIPPER_CACHE": str(out / "cache")}
    cli = subprocess.run(cmd, env=env, capture_output=True, text=True)  # noqa: S603
    try:
        res = json.loads(cli.stdout.strip().splitlines()[-1])
        ready = [c for c in res.get("clips", []) if c.get("status") == "READY"]
    except (IndexError, json.JSONDecodeError):
        ready = []
    print(f"cli offline: exit {cli.returncode}, {len(ready)} ready clips", flush=True)
    if not ready:
        print(cli.stdout[-2000:], cli.stderr[-2000:], sep="\n")
    ok &= bool(ready)
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
