# Third-party software in the Nara Clipper desktop app

Nara Clipper is AGPL-3.0-only (see LICENSE.txt). The app ships these programs next to it, each
under its own license. Exact versions and download checksums are in `desktop/deps.json` of the
source repository: https://github.com/rekanara/nara-clipper

| Folder | What | License | Source |
| --- | --- | --- | --- |
| `pgsql/` | PostgreSQL 17 (EDB binary build) | PostgreSQL License | https://www.postgresql.org/ftp/source/ |
| `engine/` | CPython 3.12 (python-build-standalone) | PSF License 2.0 and the licenses of its bundled libraries | https://github.com/astral-sh/python-build-standalone |
| `engine/` | Python packages of the Nara Clipper engine (faster-whisper, CTranslate2, ONNX Runtime, OpenCV, yt-dlp and others) | Each package's license, in its `*.dist-info` folder; all AGPL-3.0 compatible (`scripts/check-licenses.py`) | PyPI |
| `ffmpeg/` | FFmpeg 9.1, static build with libx264 and other GPL libraries | GPL-3.0-or-later (`ffmpeg/LICENSE` on Windows) | https://ffmpeg.org/download.html, builds by gyan.dev (Windows) and Martin Riedl (macOS) |
| `NaraClipper` | The app's own Go packages, among them Wails 3 (the window) | MIT, BSD, Apache-2.0 and ISC (`scripts/check-licenses.py`) | https://github.com/wailsapp/wails and `be/go.mod` |
| `web/` | Nara Clipper dashboard and its npm dependencies | AGPL-3.0-only and each dependency's license | this repository |

On Windows the installer also carries Microsoft's WebView2 setup program and runs it only when the
runtime is missing. WebView2 is Microsoft software under Microsoft's own terms; it is not part of
the app: https://developer.microsoft.com/microsoft-edge/webview2/

FFmpeg is a separate program that Nara Clipper runs; its source code is available from the links above.
