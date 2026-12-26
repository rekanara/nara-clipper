# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Drives the app window on Windows (M12): what WebView2 does by itself there
and unit tests cannot show. WebView2 can be steered like Chromium, so CI runs

    uv run --no-project --with playwright==1.66.1 python desktop/window.py NaraClipper.exe VIDEO

on the installed app: make a clip from VIDEO, save it to Downloads, answer a
confirm(), follow a link out, close the window, open it again, quit. On a Mac
the window is WebKit and cannot be driven this way; those parts were tested by hand.
"""

import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

from playwright.sync_api import sync_playwright

PORT = 9333


def main() -> None:
    app, video = Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve()
    folder = Path(tempfile.mkdtemp(prefix="nara window "))
    args = f"--remote-debugging-port={PORT}"
    env = {**os.environ, "NARA_DATA_DIR": str(folder), "NARACLIPPER_WHISPER_MODEL": "tiny"}
    proc = subprocess.Popen([app], env={**env, "NARA_WEBVIEW_ARGS": args})
    downloads = Path.home() / "Downloads"
    before = set(downloads.glob("clip-01*.mp4"))
    failed: list[str] = []

    def check(what: str, ok: object) -> None:
        print("ok:" if ok else "FAILED:", what, flush=True)
        if not ok:
            failed.append(what)

    def visible() -> bool:
        ps = f"(Get-Process -Id {proc.pid}).MainWindowHandle"
        return subprocess.run(["powershell", "-c", ps], capture_output=True, text=True).stdout.strip() != "0"

    def until(what: str, ok, seconds: int = 60) -> None:
        for _ in range(seconds * 2):
            if ok():
                break
            time.sleep(0.5)
        else:
            return check(what, False)
        check(what, True)

    try:
        with sync_playwright() as p:
            browser, why = None, None
            for _ in range(60):
                try:
                    browser = p.chromium.connect_over_cdp(f"http://127.0.0.1:{PORT}")
                    break
                except Exception as e:  # not up yet
                    why = e
                    time.sleep(1)
            if not browser:
                sys.exit(f"cannot reach the window: {why}")
            page = browser.contexts[0].pages[0]
            # Playwright sends downloads to its own folder; give them back to WebView2.
            browser.new_browser_cdp_session().send("Browser.setDownloadBehavior", {"behavior": "default"})
            page.on("download", lambda d: print("download started:", d.suggested_filename, flush=True))
            page.wait_for_url("**/app/new", timeout=120_000)
            print("ok: signed in inside the window")
            page.set_input_files("input[type=file]", video)
            page.click("button[type=submit]:enabled")
            page.wait_for_url("**/app/runs/*", timeout=60_000)
            save = page.locator("button[aria-label^='Download MP4:'], button[aria-label^='Unduh MP4:']").first
            save.wait_for(timeout=300_000)
            print("ok: clip made")

            save.click()
            until("clip saved to Downloads", lambda: set(downloads.glob("clip-01*.mp4")) - before)
            page.on("dialog", lambda d: d.accept())
            until("confirm() answers", lambda: page.evaluate("confirm('Leave?')"), 5)

            here = page.url
            page.evaluate(
                """() => { const a = document.createElement("a"); a.href = "https://example.com/"; a.target = "_blank";
                document.body.append(a); a.click(); a.remove() }"""
            )
            time.sleep(3)
            # edge://downloads-hub is WebView2's own list of downloads
            open_pages = [x.url for x in browser.contexts[0].pages if not x.url.startswith("edge://")]
            check(f"a link out does not open in the app: {open_pages}", open_pages == [here])

            until("the window shows", visible, 10)
            subprocess.run(["powershell", "-c", f"(Get-Process -Id {proc.pid}).CloseMainWindow()"], capture_output=True)
            until("closing hides the window", lambda: not visible(), 15)
            check("the app keeps running when its window closes", proc.poll() is None)
            subprocess.run([app], env=env, timeout=30)  # like clicking the icon again
            until("the icon brings it back", visible, 15)
            check("the page is still the same", page.url == here)
        if failed:
            print("Downloads:", [x.name for x in downloads.iterdir()])
            sys.exit(f"{len(failed)} checks failed")
    except BaseException:
        for log in sorted((folder / "logs").glob("*.log")):
            lines = [x for x in log.read_text(errors="replace").splitlines() if '"msg":"http"' not in x]
            print(f"--- {log.name}\n" + "\n".join(lines[-60:]), flush=True)
        raise
    finally:
        q = subprocess.run([app, "--quit"], env=env)
        code = proc.wait(120)
    if q.returncode or code:
        sys.exit(f"the app did not stop cleanly: {q.returncode}, {code}")
    print("window driver ok")


if __name__ == "__main__":
    main()
