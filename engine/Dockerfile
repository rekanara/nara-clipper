# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara
#
# Nara Clipper worker, CPU. Debian trixie ships FFmpeg 7.1 (with libx264 and zimg).
#   docker build -t naraclipper-worker engine
#   docker run -e NARACLIPPER_SERVER=https://clips.example.com -e NARACLIPPER_WORKER_TOKEN=ncw_... \
#     -v naraclipper:/data naraclipper-worker
# Models are not baked in: they download (checksum verified) on first use into /data/models.
FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=ghcr.io/astral-sh/uv:0.9 /uv /usr/local/bin/uv
ENV UV_PYTHON_INSTALL_DIR=/opt/python UV_PROJECT_ENVIRONMENT=/opt/venv UV_LINK_MODE=copy UV_COMPILE_BYTECODE=1
WORKDIR /app
COPY pyproject.toml uv.lock README.md ./
RUN uv sync --frozen --no-dev --no-install-project --python 3.12
COPY src ./src
RUN uv sync --frozen --no-dev --python 3.12 \
 && useradd --create-home --uid 10001 worker && mkdir -p /data && chown worker /data
USER worker
ENV PATH=/opt/venv/bin:$PATH NARACLIPPER_CACHE=/data/cache NARACLIPPER_MODELS=/data/models
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s CMD ["python", "-c", "import urllib.request as u; u.urlopen('http://127.0.0.1:8090/health', timeout=3)"]
ENTRYPOINT ["naraclipper", "worker", "--health-addr", "127.0.0.1:8090"]
