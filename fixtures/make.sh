#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

# Regenerates the synthetic media fixtures in fixtures/media/ with FFmpeg only.
# Output is deterministic enough for structure tests (duration, streams, rotation, fps);
# byte-identical output across FFmpeg versions is not promised.
set -euo pipefail
cd "$(dirname "$0")/media"
ff() { ffmpeg -hide_banner -loglevel error -y "$@"; }
enc=(-c:v libx264 -preset veryfast -crf 32 -pix_fmt yuv420p -g 25 -c:a aac -b:a 48k -ar 48000 -map_metadata -1 -fflags +bitexact)

# 6 s, 3 hard scene cuts (2 s each), 440 Hz tone, 320x180 @ 25 fps.
ff -f lavfi -i "testsrc2=s=320x180:r=25:d=2" -f lavfi -i "smptebars=s=320x180:r=25:d=2" \
   -f lavfi -i "mandelbrot=s=320x180:r=25,trim=duration=2" -f lavfi -i "sine=f=440:d=6" \
   -filter_complex "[0:v][1:v][2:v]concat=n=3:v=1:a=0[v]" -map "[v]" -map 3:a "${enc[@]}" scenes.mp4

# 3 s landscape frames tagged with a 90 degree display rotation (phone video).
ff -f lavfi -i "testsrc2=s=320x180:r=30:d=3" -f lavfi -i "sine=f=330:d=3" "${enc[@]}" rot-tmp.mp4
ff -display_rotation 90 -i rot-tmp.mp4 -c copy rotated.mp4 && rm rot-tmp.mp4

# 4 s variable frame rate: 30 fps then 15 fps, timestamps kept as-is.
ff -f lavfi -i "testsrc2=s=320x180:r=30:d=2" -f lavfi -i "testsrc2=s=320x180:r=15:d=2" -f lavfi -i "sine=f=550:d=4" \
   -filter_complex "[0:v][1:v]concat=n=2:v=1:a=0[v]" -map "[v]" -map 2:a -fps_mode vfr "${enc[@]}" vfr.mp4

# 3 s video without any audio stream (E_NO_SPEECH path).
ff -f lavfi -i "testsrc2=s=320x180:r=25:d=3" -an -c:v libx264 -preset veryfast -crf 32 -pix_fmt yuv420p -fflags +bitexact no-audio.mp4

# Text file disguised as video (must be rejected by probe, E_MEDIA_UNSUPPORTED).
printf 'this is not a video\n' > not-a-video.mp4

ls -l
