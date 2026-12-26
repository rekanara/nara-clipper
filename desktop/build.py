#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
"""Build the desktop app installer for this OS (M9c, D53).

macOS (Apple Silicon): dist/nara-clipper-<v>-macos-arm64.dmg
Windows (x64):         dist/nara-clipper-<v>-windows-x64.exe (Inno Setup)

Needs go, uv, the built dashboard (pnpm --filter admin build) and, on
Windows, Inno Setup 6. Third-party binaries come from deps.json, pinned by
SHA-256 and cached in desktop/.cache. Each installer gets a .sha256 file.

    python desktop/build.py [--version 1.2.0] [--out dist]
"""

import argparse
import hashlib
import json
import os
import shutil
import stat
import subprocess
import sys
import tarfile
import urllib.request
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
MAC = sys.platform == "darwin"
OS = "mac" if MAC else "win"


def run(*cmd: str | Path, cwd: Path = ROOT, env: dict[str, str] | None = None) -> None:
    print("+", " ".join(map(str, cmd)), flush=True)
    subprocess.run([str(c) for c in cmd], cwd=cwd, check=True, env={**os.environ, **(env or {})})


def fetch(name: str) -> Path:
    """The pinned download, verified; cached across builds."""
    dep = json.loads((HERE / "deps.json").read_text())[OS][name]
    dest = HERE / ".cache" / f"{OS}-{name}-{dep['sha256'][:12]}"
    if not dest.exists():
        dest.parent.mkdir(exist_ok=True)
        print(f"download {dep['url']}", flush=True)
        tmp = dest.with_suffix(".part")
        # Some mirrors refuse urllib's default User-Agent.
        req = urllib.request.Request(dep["url"], headers={"User-Agent": "nara-clipper-build"})
        with urllib.request.urlopen(req) as r, open(tmp, "wb") as f:
            shutil.copyfileobj(r, f)  # pinned https URL, checked below
        tmp.rename(dest)
    digest = hashlib.sha256(dest.read_bytes()).hexdigest()
    if digest != dep["sha256"]:
        dest.unlink()
        sys.exit(f"{name}: sha256 {digest} does not match deps.json")
    return dest


def unzip(archive: Path, members: str, to: Path) -> None:
    """Extract members under the prefix `members`, keeping modes and symlinks (zipfile drops both)."""
    with zipfile.ZipFile(archive) as z:
        for info in z.infolist():
            if info.filename.startswith(members) and not info.is_dir():
                out = to / info.filename
                out.parent.mkdir(parents=True, exist_ok=True)
                mode = info.external_attr >> 16
                if stat.S_ISLNK(mode):  # macOS dylib version links
                    out.symlink_to(z.read(info).decode())
                    continue
                with z.open(info) as src, open(out, "wb") as dst:
                    shutil.copyfileobj(src, dst)
                if mode:
                    out.chmod(mode & 0o777)


def macho(p: Path) -> bool:
    with open(p, "rb") as f:
        return f.read(4) in (b"\xcf\xfa\xed\xfe", b"\xca\xfe\xba\xbe", b"\xce\xfa\xed\xfe")


def postgres(res: Path) -> None:
    for part in ("bin", "lib", "share"):  # not pgAdmin, docs, headers, StackBuilder
        unzip(fetch("postgres"), f"pgsql/{part}/", res)
    pg = res / "pgsql"
    for f in pg.rglob("*"):
        if f.is_file() and (f.suffix in (".a", ".lib", ".pdb") or "pgxs" in f.parts):
            f.unlink()
    if MAC:  # universal → arm64 only, about half the size
        for f in pg.rglob("*"):
            if f.is_file() and not f.is_symlink() and f.read_bytes()[:4] == b"\xca\xfe\xba\xbe":
                run("lipo", f, "-thin", "arm64", "-output", f)


def engine(res: Path, version: str) -> None:
    with tarfile.open(fetch("python")) as t:
        t.extractall(res, filter="tar")
    (res / "python").rename(res / "engine")
    py = res / "engine" / ("bin/python3" if MAC else "python.exe")
    work = HERE / ".cache" / "engine"
    shutil.rmtree(work, ignore_errors=True)
    req = work / "requirements.txt"
    run("uv", "export", "--frozen", "--no-dev", "--no-emit-project", "-o", req, cwd=ROOT / "engine")
    run("uv", "build", "--wheel", "-o", work, cwd=ROOT / "engine")
    run("uv", "pip", "install", "--python", py, "--require-hashes", "-r", req)
    run("uv", "pip", "install", "--python", py, "--no-deps", *work.glob("naraclipper-*.whl"))
    run(py, "-m", "naraclipper", "--version")


def ffmpeg(res: Path) -> None:
    out = res / "ffmpeg"
    out.mkdir()
    if MAC:
        for name in ("ffmpeg", "ffprobe"):
            unzip(fetch(name), name, out)
            (out / name).chmod(0o755)
        return
    root = "ffmpeg-9.1-essentials_build/"
    unzip(fetch("ffmpeg"), root, out)
    for name in ("ffmpeg.exe", "ffprobe.exe", "LICENSE"):
        (out / root / ("" if name == "LICENSE" else "bin") / name).rename(out / name)
    shutil.rmtree(out / root)


def windows_resources(version: str) -> None:
    """The .exe icon (ID 3 is what Wails gives the window), version details and
    manifest, as a .syso the Go linker picks up."""
    fixed = version.split("-")[0] + ".0"
    spec = HERE / ".cache" / "winres.json"
    spec.parent.mkdir(exist_ok=True)
    spec.write_text(
        json.dumps(
            {
                "RT_GROUP_ICON": {"#3": {"0000": "../icons/app.ico"}},
                "RT_MANIFEST": {
                    "#1": {
                        "0409": {
                            "identity": {"name": "NaraClipper", "version": fixed},
                            "description": "Nara Clipper",
                            "minimum-os": "win10",
                            "execution-level": "as invoker",
                            "dpi-awareness": "per monitor v2",
                            "use-common-controls-v6": True,
                        }
                    }
                },
                "RT_VERSION": {
                    "#1": {
                        "0000": {
                            "fixed": {"file_version": fixed, "product_version": fixed},
                            "info": {
                                "0409": {
                                    "CompanyName": "Rekanara Digital Labs",
                                    "FileDescription": "Nara Clipper",
                                    "FileVersion": version,
                                    "ProductName": "Nara Clipper",
                                    "ProductVersion": version,
                                    "LegalCopyright": "© 2026 Rekanara Digital Labs, AGPL-3.0",
                                }
                            },
                        }
                    }
                },
            }
        )
    )
    tool = "github.com/tc-hib/go-winres@v0.3.3"
    run("go", "run", tool, "make", "--in", spec, "--arch", "amd64", "--out", ROOT / "be" / "cmd" / "api" / "rsrc")


def launcher(dest: Path, version: str) -> None:
    flags = f"-s -w -X github.com/rekanara/nara-clipper/be/internal/system/interface/http.Version={version}"
    if not MAC:
        flags += " -H=windowsgui"  # no console window behind the app
        windows_resources(version)
    since = "-mmacosx-version-min=13.0"  # as in Info.plist
    run(
        "go",
        "build",
        "-trimpath",
        "-tags",
        "production",  # Wails: no developer tools in the window
        "-ldflags",
        flags,
        "-o",
        dest,
        "./cmd/api",
        cwd=ROOT / "be",
        env={"CGO_ENABLED": "1", "CGO_CFLAGS": f"-O2 {since}", "CGO_LDFLAGS": since} if MAC else {"CGO_ENABLED": "0"},
    )


def resources(res: Path, version: str, web: Path) -> None:
    if not (web / "index.html").exists():
        sys.exit(f"{web} has no index.html: run `pnpm --filter admin build` in fe/ first")
    shutil.copytree(web, res / "web")
    postgres(res)
    engine(res, version)
    ffmpeg(res)
    shutil.copy(HERE / "THIRD_PARTY.md", res)
    shutil.copy(ROOT / "LICENSE", res / "LICENSE.txt")


def mac(version: str, stage: Path, out: Path, web: Path) -> Path:
    app = stage / "Nara Clipper.app"
    res = app / "Contents" / "Resources"
    res.mkdir(parents=True)
    launcher(app / "Contents" / "MacOS" / "NaraClipper", version)
    plist = (HERE / "Info.plist").read_text().replace("{{VERSION}}", version.split("-")[0])
    (app / "Contents" / "Info.plist").write_text(plist)
    shutil.copy(HERE / "icons" / "AppIcon.icns", res)
    resources(res, version, web)
    # Ad-hoc signatures (no Apple account, D53): every Mach-O inside, then the bundle.
    for f in sorted(app.rglob("*"), key=lambda p: -len(p.parts)):
        if f.is_file() and not f.is_symlink() and macho(f):
            run("codesign", "--force", "--sign", "-", f)
    run("codesign", "--force", "--sign", "-", app)
    (stage / "Applications").symlink_to("/Applications")
    dmg = out / f"nara-clipper-{version}-macos-arm64.dmg"
    dmg.unlink(missing_ok=True)
    run("hdiutil", "create", "-volname", "Nara Clipper", "-srcfolder", stage, "-format", "UDZO", "-fs", "HFS+", dmg)
    return dmg


def win(version: str, stage: Path, out: Path, web: Path) -> Path:
    launcher(stage / "NaraClipper.exe", version)
    resources(stage, version, web)
    webview = fetch("webview2")
    iscc = shutil.which("iscc") or r"C:\Program Files (x86)\Inno Setup 6\ISCC.exe"
    name = f"nara-clipper-{version}-windows-x64"
    run(iscc, f"/DVersion={version}", f"/DStage={stage}", f"/DOut={out}", f"/DName={name}", f"/DWebView={webview}", HERE / "NaraClipper.iss")
    return out / f"{name}.exe"


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--version", help="default: VERSION; a leading v (a tag) is dropped")
    ap.add_argument("--out", type=Path, default=ROOT / "dist")
    ap.add_argument("--web", type=Path, default=ROOT / "fe" / "apps" / "admin" / "dist")
    a = ap.parse_args()
    version = (a.version or (ROOT / "VERSION").read_text().strip()).removeprefix("v")
    out = a.out.resolve()
    stage = out / f"stage-{OS}"
    shutil.rmtree(stage, ignore_errors=True)
    stage.mkdir(parents=True)
    built = (mac if MAC else win)(version, stage, out, a.web.resolve())
    digest = hashlib.sha256(built.read_bytes()).hexdigest()
    Path(f"{built}.sha256").write_text(f"{digest}  {built.name}\n")
    print(f"{built} ({built.stat().st_size >> 20} MB)\nsha256 {digest}")


if __name__ == "__main__":
    main()
