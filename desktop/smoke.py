# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Smoke test of an installed desktop app (M9c, A15).

Starts the app headless with a fresh data folder, signs in through the
one-time link, uploads VIDEO, waits for a clip, checks it with the bundled
ffprobe, then quits the app the way the uninstaller does and checks the
database stopped. A second start checks that the dashboard loads in the app's
own window. Runs with the app's own Python (it has httpx):

    <app>/engine/bin/python3 desktop/smoke.py APP_BINARY VIDEO
"""

import hashlib
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from pathlib import Path

import httpx

EXE = ".exe" if sys.platform == "win32" else ""


def data(r: httpx.Response) -> dict:
    if r.status_code >= 400:
        sys.exit(f"{r.request.method} {r.request.url}: {r.status_code} {r.text}")
    return r.json()["data"]


def window(app: Path, folder: Path, env: dict[str, str]) -> int:
    """Start like a user does; the launcher logs when the page runs in its window."""
    proc = subprocess.Popen([app], env=env)
    log = folder / "logs" / "app.log"
    log_text = ""
    for _ in range(120):
        time.sleep(1)
        log_text = log.read_text(errors="replace") if log.exists() else ""
        if "dashboard loaded in the app window" in log_text or proc.poll() is not None:
            break
    subprocess.run([app, "--quit"], env=env)
    code = proc.wait(120)
    if "dashboard loaded in the app window" not in log_text:
        print("\n".join(log_text.splitlines()[-60:]))
        sys.exit("the dashboard did not load in the app window")
    print("window ok")
    return code


def main() -> None:
    app, video = Path(sys.argv[1]).resolve(), Path(sys.argv[2])
    res = app.parent.parent / "Resources" if app.parent.name == "MacOS" else app.parent
    folder = Path(tempfile.mkdtemp(prefix="nara smoke "))  # a space, like many real user folders
    env = {**os.environ, "NARA_DATA_DIR": str(folder), "NARACLIPPER_WHISPER_MODEL": "tiny"}
    proc = subprocess.Popen([app, "--headless"], env=env, stdout=subprocess.PIPE, text=True)
    links: list[str] = []
    ready = threading.Event()

    def read() -> None:
        assert proc.stdout
        for line in proc.stdout:
            print("app:", line.rstrip(), flush=True)
            if line.startswith("open: "):
                links.append(line[6:].strip())
                ready.set()

    threading.Thread(target=read, daemon=True).start()
    try:
        for _ in range(300):
            if ready.wait(1) or proc.poll() is not None:
                break
        if not links:
            sys.exit("no sign-in link")
        link = links[0]
        origin = link.split("/api/")[0]
        web = httpx.Client(base_url=origin, timeout=60)
        r = web.get(link)
        if r.status_code != 302 or r.headers["location"] != "/app/new":
            sys.exit(f"sign-in link: {r.status_code} {r.headers.get('location')}")
        token = data(web.post("/api/v1/auth/refresh"))["accessToken"]
        api = httpx.Client(base_url=f"{origin}/api/v1", headers={"Authorization": f"Bearer {token}"}, timeout=60)
        if not data(api.get("/settings/public")).get("desktop"):
            sys.exit("not in desktop mode")

        body = video.read_bytes()
        digest = hashlib.sha256(body).digest()
        up = data(
            api.post(
                "/uploads",
                json={"filename": video.name, "sizeBytes": len(body), "sha256": hashlib.sha256(digest).hexdigest()},
            )
        )
        uid = up["upload"]["id"]
        u = data(api.post(f"/uploads/{uid}/parts/1/url", json={"sha256": digest.hex()}))
        httpx.put(u["url"], content=body, headers=u["headers"]).raise_for_status()
        data(api.post(f"/uploads/{uid}/complete"))
        source = data(api.post("/sources", json={"uploadId": uid}))["source"]["id"]
        run = data(
            api.post(
                "/runs",
                json={"sourceId": source, "clips": 1, "minMs": 5000, "maxMs": 20000},
                headers={"Idempotency-Key": uuid.uuid4().hex},
            )
        )

        deadline, seen, v = time.time() + 600, "", {}
        while time.time() < deadline:
            v = data(api.get(f"/runs/{run['id']}"))
            if v["status"] != seen:
                seen = v["status"]
                print(f"run {seen} {v['progress']:.2f}", flush=True)
            if v["status"] in ("DONE", "DONE_WITH_WARNINGS", "FAILED", "CANCELED") or proc.poll() is not None:
                break
            time.sleep(3)
        ready_clips = [c for c in v.get("clips", []) if c["status"] == "READY"]
        if not ready_clips:
            sys.exit(f"no ready clip: {json.dumps(v)[:2000]}")
        clip = folder / "clip.mp4"
        clip.write_bytes(httpx.get(ready_clips[0]["videoUrl"], timeout=60).raise_for_status().content)
        out = subprocess.run(
            [res / "ffmpeg" / f"ffprobe{EXE}", "-v", "error", "-show_streams", "-of", "json", clip],
            capture_output=True,
            check=True,
        )
        s = next(s for s in json.loads(out.stdout)["streams"] if s["codec_type"] == "video")
        print(f"clip 1: {s['width']}x{s['height']} {s['codec_name']}")
        if (s["width"], s["height"]) != (1080, 1920):
            sys.exit("clip is not 1080x1920")
    except BaseException:
        for log in sorted((folder / "logs").glob("*.log")):
            lines = [x for x in log.read_text(errors="replace").splitlines() if '"GET","path":"/api/v1/runs/' not in x]
            print(f"--- {log.name}\n" + "\n".join(lines[-80:]), flush=True)
        raise
    finally:
        q = subprocess.run([app, "--quit"], env=env)  # what the uninstaller runs
        try:
            code = proc.wait(120)
        except subprocess.TimeoutExpired:
            proc.kill()
            code = -1
        print(f"quit: {q.returncode}, app exit {code}")
    if not (q.returncode or code):
        code = window(app, folder, env)
    pg = subprocess.run([res / "pgsql" / "bin" / f"pg_ctl{EXE}", "status", "-D", folder / "db"], capture_output=True)
    if q.returncode or code or pg.returncode != 3:
        sys.exit(f"app did not stop cleanly (pg_ctl status {pg.returncode})")
    print("smoke ok")


if __name__ == "__main__":
    main()
