---
title: Server + GPU worker
description: Run the server on a small VPS and the heavy work on a GPU PC without a public IP.
---

The server only manages accounts, the queue and storage URLs; it never touches video. Workers do the work and need no inbound ports. They poll the server over HTTPS, so a PC behind home NAT works.

## Server

Follow [Single machine](../single-machine/) without the `worker` profile:

```bash
docker compose -f docker-compose.prod.yml --profile storage up -d
```

Make sure both of these are reachable from the worker's network over HTTPS:

- the API (e.g. `https://clips.example.com`);
- storage at `MINIO_PUBLIC_ENDPOINT` (e.g. `https://s3.example.com`). Workers download sources and upload results there directly through signed URLs.

## Worker token

In the dashboard, open **Workers** and create a worker. The token (`ncw_…`) is shown once, together with the command to run. A worker token is only valid on the worker API (`/worker/v1`); it cannot call user endpoints.

## GPU worker with Docker

Needs the NVIDIA driver and the NVIDIA Container Toolkit.

```bash
docker run -d --name nara-worker --restart unless-stopped --gpus all \
  -e NARACLIPPER_SERVER=https://clips.example.com \
  -e NARACLIPPER_WORKER_TOKEN=ncw_... \
  -v nara-worker:/data \
  --stop-timeout 130 \
  ghcr.io/rekanara/nara-clipper-worker:1.0.0-cuda
```

The `/data` volume keeps downloaded models and caches between restarts. On `docker stop` the worker gets up to 120 seconds to finish its job, or it hands the job back to the queue; `--stop-timeout 130` leaves room for that.

## Worker without Docker

With the [CLI installed](../install-cli/):

```bash
naraclipper doctor --server https://clips.example.com
naraclipper worker --server https://clips.example.com --token ncw_...
```

`NARACLIPPER_SERVER` and `NARACLIPPER_WORKER_TOKEN` work instead of the flags. Other options:

- `--kinds` restricts the worker to some job kinds;
- `--health-addr 127.0.0.1:8090` serves `GET /health`;
- `--grace S` sets how long a running job may finish after SIGTERM.

## What happens if a worker dies

Each claimed job has a lease that the worker renews with heartbeats. If the worker disappears, the lease expires and the job goes back to the queue for another worker. A late result from the old worker is rejected. Clips that finished before the crash are kept.
