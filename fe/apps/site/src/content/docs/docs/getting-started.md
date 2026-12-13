---
title: Getting started
description: What Nara Clipper does and which way of running it fits you.
---

Nara Clipper turns a long video (a podcast, a stream, a talk) into vertical clips with word-by-word captions. You upload a file or paste a YouTube link, press **Create clips**, and download MP4 clips, their `.srt` captions and a ZIP of everything.

It is open source (AGPL-3.0) and self-hosted. Every AI step has a local path: transcription runs Whisper on your machine, and moment selection works offline with heuristics or with an LLM you configure (Claude, or any OpenAI-compatible endpoint such as Ollama).

## Pick a setup

| Setup | Use it when | Guide |
| --- | --- | --- |
| **CLI only** | You clip on one computer and don't need a dashboard. Works without internet once models are cached. | [Install the CLI](../install-cli/) |
| **Single machine** | You want the dashboard on a laptop or one VPS, with a CPU worker next to it. | [Single machine](../single-machine/) |
| **Server + GPU worker** | The server runs on a small VPS without a GPU; a PC with a GPU (no public IP needed) does the heavy work. | [Server + GPU worker](../server-and-worker/) |

## How the pieces fit

- **Engine** (`naraclipper`, Python): analysis (transcript, scenes, faces), moment selection, and rendering with FFmpeg. The CLI and the worker are the same package.
- **Server** (Go): accounts, the job queue, and signed storage URLs. It never processes video, and video bytes never pass through the API.
- **Worker**: pulls jobs from the server over outbound HTTPS with a worker token, transfers media directly to and from S3-compatible storage, and reports progress.
- **Dashboard**: the web app where you create clips, watch progress live and download results.
- **Clip recipe**: a versioned JSON document describing one clip. It is the only contract between the server and the engine; see the [recipe schema](../reference/recipe-schema/).

## Requirements

- FFmpeg 6 or newer (bundled in the worker images).
- For the CLI: Python 3.12 and [uv](https://docs.astral.sh/uv/).
- For the server: Docker with Compose, or Postgres 16 + S3-compatible storage (MinIO works) if you run the binaries yourself.
- A GPU is optional. Without one, transcription and rendering run on the CPU, only slower.

Run `naraclipper doctor` on any machine to check FFmpeg, encoders, GPU, cached models, disk space, LLM credentials and, with `--server URL`, the connection to your server.
