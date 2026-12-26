# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Engine error codes (PRD 6.4). Fatal ones raise EngineError; the rest become warnings."""

from dataclasses import asdict, dataclass
from enum import IntEnum, StrEnum
from typing import Any


class Code(StrEnum):
    MEDIA_UNSUPPORTED = "E_MEDIA_UNSUPPORTED"
    MEDIA_CORRUPT = "E_MEDIA_CORRUPT"
    NO_SPEECH = "E_NO_SPEECH"
    TOO_SHORT = "E_TOO_SHORT"
    DOWNLOAD_FAILED = "E_DOWNLOAD_FAILED"
    LLM_UNAVAILABLE = "E_LLM_UNAVAILABLE"
    LLM_INVALID = "E_LLM_INVALID"
    FACE_NONE = "E_FACE_NONE"
    RENDER_TIMEOUT = "E_RENDER_TIMEOUT"
    RENDER_FAILED = "E_RENDER_FAILED"
    RESOURCE_LIMIT = "E_RESOURCE_LIMIT"
    # Not in the PRD table: HDR source kept without tone mapping because FFmpeg lacks zscale.
    HDR_NOT_TONEMAPPED = "W_HDR_NOT_TONEMAPPED"
    # Not in the PRD table: a model in the chain failed and the next one took over (decision D50).
    LLM_FALLBACK = "W_LLM_FALLBACK"
    SPEAKER_UNAVAILABLE = "W_SPEAKER_UNAVAILABLE"
    WATERMARK_SKIPPED = "W_WATERMARK_SKIPPED"


class ExitCode(IntEnum):
    """CLI exit codes (PRD 6.5): 0 ok, 2 ok with warnings, >= 10 per fatal error code."""

    OK = 0
    WARNINGS = 2
    MEDIA_UNSUPPORTED = 10
    MEDIA_CORRUPT = 11
    NO_SPEECH = 12
    TOO_SHORT = 13
    DOWNLOAD_FAILED = 14
    LLM_UNAVAILABLE = 15
    LLM_INVALID = 16
    FACE_NONE = 17
    RENDER_TIMEOUT = 18
    RENDER_FAILED = 19
    RESOURCE_LIMIT = 20


def exit_code(code: Code) -> int:
    return int(ExitCode[code.name]) if code.name in ExitCode.__members__ else 1


class EngineError(Exception):
    def __init__(self, code: Code, message: str, retryable: bool = True) -> None:
        super().__init__(code, message, retryable)  # all args, so the error pickles across the stage process boundary
        self.code = code
        self.message = message
        self.retryable = retryable  # False: the worker tells the server not to try again (PRD 6.2)

    def __str__(self) -> str:
        return f"{self.code}: {self.message}"


@dataclass(frozen=True)
class Warning:
    code: Code
    message: str

    def to_json(self) -> dict[str, Any]:
        return asdict(self)
