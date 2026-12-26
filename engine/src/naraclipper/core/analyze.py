# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Analyze one source once (PRD 3, 6.4): normalize -> vad/chunk -> transcribe -> align -> vision -> signals.

Each stage is cached under a key of its inputs, engine version, model, and config, so a crashed run
resumes from the last finished stage or transcription chunk. Heavy stages run in a separate process
with time (and on Linux memory) limits.

The same stages are exposed one by one (`prepare`, `transcribe_chunk`, `vision`, `align`) for the worker,
which runs each as its own job with the artifacts in storage (PRD 6.2, decision M5 A1).
"""

import json
import shutil
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import numpy as np

from naraclipper import __version__
from naraclipper.core import cache, ffmpeg, media, progress, signals
from naraclipper.core.errors import Code, Warning
from naraclipper.core.models import YUNET, models_dir
from naraclipper.core.transcribe import (
    FilterOptions,
    Span,
    TranscriberAdapter,
    TSegment,
    TWord,
    filter_hallucinations,
    join_parts,
    merge,
    plan_chunks,
    speech_map,
    speech_ms,
)
from naraclipper.core.transcribe.numbers import Word, normalize_words

MIN_SPEECH_MS = 1000


@dataclass
class Options:
    language: str | None = None  # None = detect per segment
    whisper_model: str | None = None  # None = large-v3-turbo on CUDA, small on CPU
    scene_threshold: float = 10.0
    chunk_ms: int = 600_000
    overlap_ms: int = 5_000
    filters: FilterOptions = field(default_factory=FilterOptions)


@dataclass
class Result:
    out_dir: Path
    warnings: list[Warning]


def _dump(path: Path, data: Any) -> None:
    path.write_text(json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _load(path: Path) -> Any:
    return json.loads(path.read_text())


# --- stages run in a child process (top-level so they pickle) ------------------------------------


def _normalize_stage(src: str, dst: str) -> list[dict[str, Any]]:
    s, d = Path(src), Path(dst)
    info = media.probe(s)
    track = media.pick_audio_track(s, info, speech_ms)
    with progress.part(0, 0.7):
        warnings = media.normalize(s, info, track, d / "work.mp4")
    work = media.probe(d / "work.mp4")
    with progress.part(0.7, 0.95):
        media.proxy(d / "work.mp4", d / "proxy.mp4", work.duration_ms)
    np.save(d / "audio.npy", media.decode_audio(d / "work.mp4"))
    _dump(d / "media.json", {"source": info.to_json(), "work": work.to_json(), "audio_track": track})
    return [w.to_json() for w in warnings]


def _vision_stage(work: str, width: int, height: int, duration_ms: int, threshold: float, dst: str) -> None:
    # Imported here so OpenCV's bundled FFmpeg never shares a process with faster-whisper's PyAV (macOS clash).
    from naraclipper.core import vision

    v = vision.analyze(Path(work), width, height, duration_ms, threshold)
    _dump(Path(dst) / "scenes.json", v.scenes_json())
    _dump(Path(dst) / "faces.json", v.faces_json())


def _transcribe_chunks(
    audio_npy: str,
    chunks: list[Span],
    keys: list[str],
    model: str | None,
    language: str | None,
    adapter: TranscriberAdapter | None = None,
) -> None:
    """Transcribe each chunk not cached yet; every finished chunk is cached immediately."""
    audio = np.load(audio_npy, mmap_mode="r")
    todo = [(c, k) for c, k in zip(chunks, keys, strict=True) if not cache.done("transcribe", k)]
    if not todo:
        return
    if adapter is None:
        from naraclipper.core.transcribe.adapters import FasterWhisper

        adapter = FasterWhisper(model, cache_dir=str(models_dir() / "hf"))
    for span, k in todo:
        with cache.build("transcribe", k) as d:
            _write_segments(adapter, chunk_audio(audio, span), language, d / "segments.json")


def chunk_audio(audio: np.ndarray[Any, Any], span: Span) -> np.ndarray[Any, Any]:
    a, b = span
    return np.ascontiguousarray(audio[a * media.SAMPLE_RATE // 1000 : b * media.SAMPLE_RATE // 1000])


def _write_segments(adapter: TranscriberAdapter, audio: Any, language: str | None, path: Path) -> None:
    _dump(path, [s.to_json() for s in adapter.transcribe(audio, language)])


def split(audio: np.ndarray[Any, Any], duration_ms: int, opts: Options) -> tuple[list[Span], list[Span]]:
    """Speech map and transcription chunks; no chunks when there is too little speech to transcribe."""
    speech = speech_map(np.ascontiguousarray(audio))
    if sum(e - s for s, e in speech) < MIN_SPEECH_MS:
        return speech, []
    return speech, plan_chunks(duration_ms, speech, opts.chunk_ms, opts.overlap_ms)


def transcript(
    chunks: list[Span],
    speech: list[Span],
    results: list[list[TSegment]],
    model: str,
    transcriber: str,
    filters: FilterOptions,
) -> tuple[dict[str, Any], list[Warning]]:
    """Merge chunk results into transcript.json: overlap merge, hallucination filter, numbers."""
    if not chunks:
        no_speech = Warning(Code.NO_SPEECH, "no speech found; moments will use audio/visual heuristics")
        return _transcript_json([], model, transcriber, speech), [no_speech]
    segments = filter_hallucinations(merge(chunks, results), speech, filters)
    for s in segments:
        s.words = join_parts(s.words)
        norm_words = normalize_words([Word(w.t0_ms, w.t1_ms, w.text) for w in s.words])
        s.words = [TWord(w.t0_ms, w.t1_ms, w.text, 1.0 if w.raw else _prob(s.words, w), w.raw) for w in norm_words]
        s.text = " ".join(w.text for w in s.words) or s.text
    return _transcript_json(segments, model, transcriber, speech), []


# --- single stages for the worker (one job each; artifacts named as in the worker contract) -------


def prepare(src: Path, out: Path, opts: Options | None = None) -> tuple[list[Span], int, list[Warning]]:
    """media.prepare: work copy, proxy, media.json, chunks.json, signals.json and audio-NNN.npy per chunk."""
    opts = opts or Options()
    out.mkdir(parents=True, exist_ok=True)
    ws = [Warning(Code(w["code"]), w["message"]) for w in _normalize_stage(str(src), str(out))]
    info = _load(out / "media.json")
    _dump(out / "media.json", {**info, "sha256": cache.file_sha256(src), "engine_version": __version__})
    audio = np.load(out / "audio.npy")
    dur = info["work"]["duration_ms"]
    speech, chunks = split(audio, dur, opts)
    _dump(out / "chunks.json", {"speech": [list(s) for s in speech], "chunks": [list(c) for c in chunks]})
    _dump(out / "signals.json", signals.compute(audio, speech, dur).to_json())
    for i, c in enumerate(chunks):
        np.save(out / f"audio-{i:03}.npy", chunk_audio(audio, c))
    (out / "audio.npy").unlink()
    return chunks, dur, ws


def transcribe_chunk(
    audio_npy: Path, out: Path, model: str | None, language: str | None, adapter: TranscriberAdapter | None = None
) -> str:
    """analysis.transcribe: one chunk slice -> segments JSON. Returns the model id used."""
    if adapter is None:
        from naraclipper.core.transcribe.adapters import FasterWhisper

        adapter = FasterWhisper(model, cache_dir=str(models_dir() / "hf"))
    _write_segments(adapter, np.load(audio_npy), language, out)
    return adapter.model


def vision(work: Path, media_json: Path, out: Path, threshold: float = 10.0) -> list[Warning]:
    """analysis.vision: scenes.json + faces.json."""
    w = _load(media_json)["work"]
    _vision_stage(str(work), w["width"], w["height"], w["duration_ms"], threshold, str(out))
    if _load(out / "faces.json")["tracks"]:
        return []
    return [Warning(Code.FACE_NONE, "no faces found; layouts will fall back to full frame with blur")]


def align(
    chunks_json: Path,
    segment_files: list[Path],
    out: Path,
    model: str,
    transcriber: str = "faster-whisper",
    opts: Options | None = None,
) -> tuple[str | None, list[Warning]]:
    """analysis.align: chunk results -> transcript.json. Returns the main language."""
    plan = _load(chunks_json)
    chunks = [(a, b) for a, b in plan["chunks"]]
    speech = [(a, b) for a, b in plan["speech"]]
    data, ws = transcript(
        chunks, speech, [_segments(p) for p in segment_files], model, transcriber, (opts or Options()).filters
    )
    _dump(out, data)
    return next(iter(data["languages"]), None), ws


def _segments(path: Path) -> list[TSegment]:
    out = []
    for s in _load(path):
        words = [TWord(**w) for w in s.pop("words")]
        out.append(TSegment(**s, words=words))
    return out


# --- orchestration ---------------------------------------------------------------------------------


def run(src: Path, out_dir: Path, opts: Options | None = None, adapter: TranscriberAdapter | None = None) -> Result:
    """Analyze `src` into `out_dir`. A custom adapter runs in-process (tests, alternative providers)."""
    opts = opts or Options()
    warnings: list[Warning] = []
    src_hash = cache.file_sha256(src)

    # normalize: probe + working copy + proxy + 16 kHz audio
    k_norm = cache.key("normalize", src_hash, ffmpeg.has_filter("zscale"))
    norm = cache.done("normalize", k_norm)
    if norm is None:
        with cache.build("normalize", k_norm) as d:
            ws = cache.isolated(_normalize_stage, str(src), str(d), timeout=24 * 3600)
            _dump(d / "warnings.json", ws)
        norm = cache.stage_dir("normalize", k_norm)
    info = _load(norm / "media.json")
    warnings += [Warning(Code(w["code"]), w["message"]) for w in _load(norm / "warnings.json")]
    work = info["work"]
    audio = np.load(norm / "audio.npy", mmap_mode="r")

    # vad + chunks
    speech, chunks = split(audio, work["duration_ms"], opts)

    # transcribe per chunk, then merge + filter + numbers + align
    if adapter is not None:
        model_id = adapter.model
    else:
        from naraclipper.core.transcribe.adapters import default_model

        model_id = opts.whisper_model or default_model()[0]
    transcriber = getattr(adapter, "name", "faster-whisper")
    keys = [cache.key("transcribe", k_norm, c, transcriber, model_id, opts.language) for c in chunks]
    if chunks and adapter is None:
        cache.isolated(
            _transcribe_chunks,
            str(norm / "audio.npy"),
            chunks,
            keys,
            opts.whisper_model,
            opts.language,
            timeout=24 * 3600,
        )
    elif chunks:
        _transcribe_chunks(str(norm / "audio.npy"), chunks, keys, None, opts.language, adapter)
    results = [_segments(cache.stage_dir("transcribe", k) / "segments.json") for k in keys]
    transcript_data, tw = transcript(chunks, speech, results, model_id, transcriber, opts.filters)
    warnings += tw

    # vision
    k_vis = cache.key("vision", k_norm, opts.scene_threshold, YUNET.sha256)
    vis = cache.done("vision", k_vis)
    if vis is None:
        with cache.build("vision", k_vis) as d:
            cache.isolated(
                _vision_stage,
                str(norm / "work.mp4"),
                work["width"],
                work["height"],
                work["duration_ms"],
                opts.scene_threshold,
                str(d),
                timeout=24 * 3600,
            )
        vis = cache.stage_dir("vision", k_vis)
    faces = _load(vis / "faces.json")
    if not faces["tracks"]:
        warnings.append(Warning(Code.FACE_NONE, "no faces found; layouts will fall back to full frame with blur"))

    # signals (cheap, not cached)
    sig = signals.compute(np.ascontiguousarray(audio), speech, work["duration_ms"])

    out_dir.mkdir(parents=True, exist_ok=True)
    for name in ("work.mp4", "proxy.mp4"):
        shutil.copyfile(norm / name, out_dir / name)
    _dump(out_dir / "media.json", {**info, "sha256": src_hash, "engine_version": __version__})
    _dump(out_dir / "transcript.json", transcript_data)
    shutil.copyfile(vis / "scenes.json", out_dir / "scenes.json")
    shutil.copyfile(vis / "faces.json", out_dir / "faces.json")
    _dump(out_dir / "signals.json", sig.to_json())
    _dump(out_dir / "warnings.json", [w.to_json() for w in warnings])
    return Result(out_dir, warnings)


def _prob(original: list[TWord], w: Word) -> float:
    return next((o.prob for o in original if o.t0_ms == w.t0_ms), 1.0)


def _transcript_json(segments: list[TSegment], model: str, transcriber: str, speech: list[Span]) -> dict[str, Any]:
    dur: dict[str, int] = {}
    for s in segments:
        dur[s.language] = dur.get(s.language, 0) + s.end_ms - s.start_ms
    total = sum(dur.values()) or 1
    return {
        "engine_version": __version__,
        "transcriber": {"name": transcriber, "model": model},
        "languages": {k: round(v / total, 3) for k, v in sorted(dur.items(), key=lambda kv: -kv[1])},
        "aligned": False,  # decision A5: whisper word timestamps, no forced alignment yet
        "speech": [list(s) for s in speech],
        "segments": [s.to_json() for s in segments],
    }
