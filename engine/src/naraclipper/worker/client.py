# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""HTTPS client for the server's worker API (`/worker/v1`, PRD 6.2). Only outbound connections."""

from pathlib import Path
from threading import Event
from typing import Any

import httpx


class ApiError(Exception):
    def __init__(self, status: int, code: str, message: str) -> None:
        super().__init__(status, code, message)
        self.status, self.code, self.message = status, code, message

    def __str__(self) -> str:
        return f"{self.status} {self.code}: {self.message}"


class Interrupted(Exception):
    """A transfer stopped because the job was canceled, lost, or released."""


class Client:
    def __init__(self, server: str, token: str, timeout: float = 30) -> None:
        self.base = server.rstrip("/") + "/worker/v1"
        self.http = httpx.Client(headers={"Authorization": f"Bearer {token}"}, timeout=timeout)
        self.files = httpx.Client(timeout=httpx.Timeout(timeout, read=600, write=600))  # signed URLs: no token

    def post(self, path: str, body: dict[str, Any]) -> Any:
        r = self.http.post(self.base + path, json=body)
        try:
            env = r.json()
        except ValueError:
            env = {}
        if r.status_code >= 400:
            err = env.get("error") or {}
            msg = (env.get("status") or {}).get("message") or r.reason_phrase
            raise ApiError(r.status_code, err.get("code") or "HTTP_ERROR", err.get("detail") or msg)
        return env.get("data")

    def download(self, url: str, dst: Path, stop: Event) -> None:
        with self.files.stream("GET", url) as r:
            r.raise_for_status()
            with dst.open("wb") as f:
                for block in r.iter_bytes(1 << 20):
                    if stop.is_set():
                        raise Interrupted
                    f.write(block)

    def upload(self, url: str, src: Path, stop: Event) -> None:
        def blocks() -> Any:
            with src.open("rb") as f:
                while block := f.read(1 << 20):
                    if stop.is_set():
                        raise Interrupted
                    yield block

        # S3 refuses chunked uploads on presigned PUT, so the length is sent explicitly.
        r = self.files.put(url, content=blocks(), headers={"Content-Length": str(src.stat().st_size)})
        r.raise_for_status()
