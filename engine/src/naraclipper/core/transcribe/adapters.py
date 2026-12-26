# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""TranscriberAdapter implementations: local faster-whisper (default) and OpenAI-compatible HTTP APIs."""

import ctypes
import io
import json
import os
import sys
import uuid
import wave
from typing import Any
from urllib import request

import numpy as np

from naraclipper.core import progress
from naraclipper.core.media import SAMPLE_RATE
from naraclipper.core.transcribe import Audio, TSegment, TWord, join_parts

# Pinned model revisions (all MIT); huggingface_hub verifies file sha256 on download.
# The turbo repo moved from mobiuslabsgmbh to dropbox-dash.
WHISPER_MODELS = {
    "tiny": ("Systran/faster-whisper-tiny", "d90ca5fe260221311c53c58e660288d3deb8d356"),
    "small": ("Systran/faster-whisper-small", "536b0662742c02347bc0e980a01041f333bce120"),
    "large-v3-turbo": ("dropbox-dash/faster-whisper-large-v3-turbo", "0a363e9161cbc7ed1431c9597a8ceaf0c4f78fcf"),
}


# What CTranslate2 loads on first use and its wheel does not bring. The NVIDIA driver alone makes
# the GPU count, so without this check a PC with just the driver picks CUDA and then fails.
CUDA_LIBS = ["cublas64_12.dll", "cudnn_ops64_9.dll"] if sys.platform == "win32" else ["libcublas.so.12"]


def cuda_devices() -> int:
    """NVIDIA GPUs Whisper can really use: 0 when the CUDA 12 libraries are missing."""
    import ctranslate2

    n = int(ctranslate2.get_cuda_device_count())
    if n > 0:
        try:
            for lib in CUDA_LIBS:
                ctypes.CDLL(lib, winmode=0)  # 0 = search PATH too, as CTranslate2 does
        except OSError:
            return 0
    return n


def default_model() -> tuple[str, str, str]:
    """(model, device, compute_type): large-v3-turbo on CUDA, small int8 on CPU (decision A3)."""
    if cuda_devices() > 0:
        return "large-v3-turbo", "cuda", "float16"
    return "small", "cpu", "int8"


class FasterWhisper:
    name = "faster-whisper"

    def __init__(
        self,
        model: str | None = None,
        device: str | None = None,
        compute_type: str | None = None,
        cache_dir: str | None = None,
    ) -> None:
        from faster_whisper import WhisperModel
        from huggingface_hub import snapshot_download

        d_model, d_device, d_compute = default_model()
        self.model = model or os.environ.get("NARACLIPPER_WHISPER_MODEL") or d_model
        repo, rev = WHISPER_MODELS.get(self.model, (self.model, None))
        path = snapshot_download(repo, revision=rev, cache_dir=cache_dir)
        self._m = WhisperModel(path, device=device or d_device, compute_type=compute_type or d_compute)

    def _language(self, audio: Audio) -> str:
        lang, _, _ = self._m.detect_language(audio)
        return str(lang)

    def transcribe(self, audio: Audio, language: str | None) -> list[TSegment]:
        segments, info = self._m.transcribe(
            audio,
            language=language,
            word_timestamps=True,
            vad_filter=False,
            temperature=0.0,
            beam_size=5,
            condition_on_previous_text=False,
        )
        out: list[TSegment] = []
        for s in segments:
            progress.report(s.end * SAMPLE_RATE / len(audio))
            seg_audio = audio[int(s.start * SAMPLE_RATE) : int(s.end * SAMPLE_RATE)]
            # Language per segment; short segments inherit the previous one (detection is unreliable < 1.5 s).
            lang = language or (
                self._language(seg_audio) if s.end - s.start >= 1.5 else (out[-1].language if out else info.language)
            )
            raw = [w for w in (s.words or []) if w.word.strip()]
            starts = [w.word[:1].isspace() for w in raw]
            words = join_parts(
                [
                    TWord(round(w.start * 1000), round(w.end * 1000), w.word.strip(), round(w.probability, 3))
                    for w in raw
                ],
                # Scripts without spaces (Chinese, Japanese) mark no word starts: fall back to the piece shapes.
                starts if sum(starts) * 2 > len(starts) else None,
            )
            out.append(
                TSegment(
                    round(s.start * 1000),
                    round(s.end * 1000),
                    s.text.strip(),
                    lang,
                    words,
                    s.avg_logprob,
                    s.compression_ratio,
                    s.no_speech_prob,
                )
            )
        return out


def _wav(audio: Audio) -> bytes:
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(SAMPLE_RATE)
        w.writeframes((np.clip(audio, -1, 1) * 32767).astype("<i2").tobytes())
    return buf.getvalue()


class OpenAICompatible:
    """POST {base_url}/audio/transcriptions (OpenAI, Groq, OpenRouter, local servers) with word timestamps."""

    name = "openai-compatible"

    def __init__(self, base_url: str, model: str, api_key: str | None = None, timeout: float = 600) -> None:
        self.base_url, self.model, self.api_key, self.timeout = base_url.rstrip("/"), model, api_key, timeout

    def transcribe(self, audio: Audio, language: str | None) -> list[TSegment]:
        fields: dict[str, str] = {"model": self.model, "response_format": "verbose_json"}
        if language:
            fields["language"] = language
        boundary = uuid.uuid4().hex
        body = b"".join(
            f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode()
            for k, v in fields.items()
        )
        for g in ("word", "segment"):
            part = f'Content-Disposition: form-data; name="timestamp_granularities[]"\r\n\r\n{g}\r\n'
            body += f"--{boundary}\r\n{part}".encode()
        body += (
            (
                f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="audio.wav"\r\n'
                "Content-Type: audio/wav\r\n\r\n"
            ).encode()
            + _wav(audio)
            + f"\r\n--{boundary}--\r\n".encode()
        )
        req = request.Request(f"{self.base_url}/audio/transcriptions", data=body, method="POST")
        req.add_header("Content-Type", f"multipart/form-data; boundary={boundary}")
        if self.api_key:
            req.add_header("Authorization", f"Bearer {self.api_key}")
        with request.urlopen(req, timeout=self.timeout) as resp:  # noqa: S310 - base_url comes from admin config
            data: dict[str, Any] = json.loads(resp.read())
        return self._parse(data, language)

    @staticmethod
    def _parse(data: dict[str, Any], language: str | None) -> list[TSegment]:
        lang = language or _iso(data.get("language", ""))
        words = [
            TWord(round(w["start"] * 1000), round(w["end"] * 1000), str(w["word"]).strip())
            for w in data.get("words", [])
        ]
        segs = data.get("segments") or [{"start": 0, "end": data.get("duration", 0), "text": data.get("text", "")}]
        out = []
        for s in segs:
            a, b = round(s["start"] * 1000), round(s["end"] * 1000)
            out.append(
                TSegment(
                    a,
                    b,
                    str(s.get("text", "")).strip(),
                    lang,
                    [w for w in words if a <= w.t0_ms < b],
                    float(s.get("avg_logprob", 0.0)),
                    float(s.get("compression_ratio", 1.0)),
                    float(s.get("no_speech_prob", 0.0)),
                )
            )
        return out


def _iso(name: str) -> str:
    """OpenAI returns language names ("indonesian"); store ISO 639-1 like faster-whisper."""
    return {"indonesian": "id", "english": "en", "javanese": "jw", "sundanese": "su", "malay": "ms"}.get(
        name.lower(), name.lower()
    )
