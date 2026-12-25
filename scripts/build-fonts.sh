#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

# Rebuilds the bundled caption fonts (SIL OFL 1.1) as static instances from google/fonts at a pinned commit.
set -euo pipefail
COMMIT=97b86ff6f36da243cc5de16185f9e82eebec2970
OUT="$(cd "$(dirname "$0")/.." && pwd)/engine/src/naraclipper/core/captions/fonts"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
get() { curl -sfL "https://github.com/google/fonts/raw/$COMMIT/ofl/$1" -o "$TMP/$2"; }
get "montserrat/Montserrat%5Bwght%5D.ttf" montserrat.ttf
get "inter/Inter%5Bopsz,wght%5D.ttf" inter.ttf
get "notosans/NotoSans%5Bwdth,wght%5D.ttf" noto.ttf
get "montserrat/OFL.txt" OFL-Montserrat.txt
get "inter/OFL.txt" OFL-Inter.txt
get "notosans/OFL.txt" OFL-NotoSans.txt
inst() { uvx --from fonttools fonttools varLib.instancer "$TMP/$1" $2 -q --static -o "$OUT/$3"; }
inst montserrat.ttf "wght=800" Montserrat-ExtraBold.ttf
inst inter.ttf "wght=600 opsz=32" Inter-SemiBold.ttf
inst inter.ttf "wght=700 opsz=32" Inter-Bold.ttf
inst noto.ttf "wght=700 wdth=100" NotoSans-Bold.ttf
cp "$TMP"/OFL-*.txt "$OUT/"
# The editor preview draws captions with the same fonts (fe/apps/admin/public/fonts/captions).
WEB="$(dirname "$OUT")/../../../../../fe/apps/admin/public/fonts/captions"
mkdir -p "$WEB"
cp "$OUT"/Montserrat-ExtraBold.ttf "$OUT"/Inter-SemiBold.ttf "$OUT"/Inter-Bold.ttf "$OUT"/OFL-Montserrat.txt "$OUT"/OFL-Inter.txt "$WEB/"
ls -l "$OUT"
