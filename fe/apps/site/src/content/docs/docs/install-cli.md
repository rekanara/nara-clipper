---
title: Install the CLI
description: Run Nara Clipper from the terminal, without a server.
---

The CLI runs the whole pipeline on one machine: `naraclipper auto VIDEO --out DIR` gives you a folder of clips.

## With uv

Needs Python 3.12, [uv](https://docs.astral.sh/uv/) and FFmpeg 6 or newer on your `PATH`.

```bash
uv tool install "git+https://github.com/rekanara/nara-clipper@v1.0.0#subdirectory=engine"
naraclipper --version
naraclipper doctor
```

Replace `v1.0.0` with the release you want. To upgrade later, run the same command with the new tag and `--force`.

## With Docker

The worker image contains the CLI, FFmpeg and a Python runtime. Its default entrypoint is the worker, so override it:

```bash
docker run --rm -v "$PWD:/work" -w /work \
  --entrypoint naraclipper ghcr.io/rekanara/nara-clipper-worker:1.0.0 \
  auto podcast.mp4 --out clips
```

Add `--gpus all` and use the `:1.0.0-cuda` tag on a machine with an NVIDIA GPU.

## Make clips

```bash
naraclipper auto podcast.mp4 --out clips
```

Useful options of `auto`:

| Option | Meaning |
| --- | --- |
| `--clips N` | How many clips to make |
| `--min S` / `--max S` | Clip length range in seconds |
| `--aspect 9:16\|1:1\|16:9` | Output aspect ratio (default 9:16) |
| `--style karaoke-tebal\|bersih\|kotak` | Caption style |
| `--language XX` | Force one language (ISO 639-1); by default it is detected per segment |
| `--model NAME` | Whisper model (`tiny`, `small`, `large-v3-turbo`, …); the default depends on the device |
| `--llm SPEC` | `claude[:model[@url]]` or `openai:model[@url]`; without it, moments are picked by offline heuristics |
| `--json` | Print a JSON summary |

The output folder holds one MP4 and one `.srt` per clip, plus the recipes.

## Step by step

The same pipeline is available in parts, so you can edit a recipe and render it again without re-analysing:

```bash
naraclipper analyze podcast.mp4 --out work        # transcript, scenes, faces, signals (cached)
naraclipper moments work --out moments.json       # ranked moments
naraclipper recipe new work --start 120 --end 165 --out clip.json
naraclipper render clip.json --source work/work.mp4 --out clip.mp4   # also writes clip.srt
```

## Offline use

Models are downloaded on first use and verified by checksum. Once they are cached, set `NARACLIPPER_OFFLINE=1` and the CLI never touches the network (an uncached model is then an error instead of a download). Without `--llm`, moment selection is fully offline.

| Variable | Meaning |
| --- | --- |
| `NARACLIPPER_MODELS` | Where models are stored |
| `NARACLIPPER_CACHE` | Where analysis stages are cached |
| `NARACLIPPER_OFFLINE` | `1` = never download |
| `NARACLIPPER_WHISPER_MODEL` | Default Whisper model |
| `NARACLIPPER_LLM` | Default `--llm` spec |
| `ANTHROPIC_API_KEY` / `NARACLIPPER_LLM_API_KEY` | Credentials for the Claude / OpenAI-compatible adapters |
