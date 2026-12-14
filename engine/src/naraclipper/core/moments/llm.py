# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""`LlmAdapter`s for moment selection (PRD 6.3, decision M3 A1).

- `claude`: Anthropic Messages API through the official SDK (any Claude-compatible endpoint via base URL).
- `openai`: OpenAI-compatible chat completions over urllib (Ollama, vLLM, LM Studio, Groq, OpenRouter, OpenAI).

Adapters return the model's JSON text; callers validate it. `LlmUnavailable` means the model could not
be reached at all (whole run falls back to heuristics); anything else is treated as invalid output.
"""

import json
import os
import time
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Any, Protocol

CLAUDE_MODEL = "claude-opus-5-5"
OLLAMA_URL = "http://localhost:11434/v1"
SEED = 7


class LlmUnavailable(Exception):
    pass


class LlmAdapter(Protocol):
    @property
    def name(self) -> str: ...

    def complete(self, system: str, user: str, schema: dict[str, Any]) -> str: ...


@dataclass
class Claude:
    model: str = CLAUDE_MODEL
    base_url: str | None = None
    effort: str = "medium"
    api_key: str | None = None  # None: the SDK's own lookup (ANTHROPIC_API_KEY, `ant` sign-in)

    @property
    def name(self) -> str:
        return f"claude:{self.model}"

    def complete(self, system: str, user: str, schema: dict[str, Any]) -> str:
        import anthropic
        from anthropic.types.beta import BetaMessageParam, BetaOutputConfigParam

        messages: list[BetaMessageParam] = [{"role": "user", "content": user}]
        config: BetaOutputConfigParam = {"effort": self.effort, "format": {"type": "json_schema", "schema": schema}}  # type: ignore[typeddict-item]
        try:
            client = anthropic.Anthropic(base_url=self.base_url, api_key=self.api_key)
            # temperature is not accepted by current Claude models; repeat runs are kept identical by the stage cache.
            resp = client.beta.messages.create(
                model=self.model,
                max_tokens=16000,
                system=system,
                messages=messages,
                output_config=config,
                betas=["server-side-fallback-2026-07-01"],
                fallbacks="default",  # re-run a refused request on a fallback model inside the same call
            )
        except (anthropic.APIConnectionError, anthropic.AuthenticationError, anthropic.PermissionDeniedError) as e:
            raise LlmUnavailable(f"{self.name}: {e}") from e
        except (anthropic.NotFoundError, anthropic.RateLimitError, anthropic.InternalServerError) as e:
            raise LlmUnavailable(f"{self.name}: {e}") from e
        except anthropic.AnthropicError as e:  # no credentials configured, bad request, ...
            raise LlmUnavailable(f"{self.name}: {e}") from e
        if resp.stop_reason == "refusal":
            raise ValueError("model refused the request")
        return next((b.text for b in resp.content if b.type == "text"), "")


@dataclass
class OpenAICompatible:
    model: str
    base_url: str = OLLAMA_URL
    api_key: str | None = None
    timeout: float = 600

    @property
    def name(self) -> str:
        return f"openai:{self.model}@{self.base_url}"

    def _post(self, body: dict[str, Any]) -> dict[str, Any]:
        headers = {"Content-Type": "application/json"}
        if self.api_key:
            headers["Authorization"] = f"Bearer {self.api_key}"
        req = urllib.request.Request(
            self.base_url.rstrip("/") + "/chat/completions", json.dumps(body).encode(), headers, method="POST"
        )
        with urllib.request.urlopen(req, timeout=self.timeout) as r:  # noqa: S310 - URL comes from user config
            out: dict[str, Any] = json.loads(r.read())
            return out

    def complete(self, system: str, user: str, schema: dict[str, Any]) -> str:
        body: dict[str, Any] = {
            "model": self.model,
            "messages": [{"role": "system", "content": system}, {"role": "user", "content": user}],
            "temperature": 0,
            "seed": SEED,
            "response_format": {"type": "json_schema", "json_schema": {"name": "moments", "schema": schema}},
        }
        try:
            try:
                out = self._post(body)
            except urllib.error.HTTPError as e:
                if e.code != 400:
                    raise
                body["response_format"] = {"type": "json_object"}  # servers without JSON-schema support
                out = self._post(body)
        except urllib.error.HTTPError as e:
            raise LlmUnavailable(f"{self.name}: HTTP {e.code}") from e
        except (urllib.error.URLError, TimeoutError, ConnectionError) as e:
            raise LlmUnavailable(f"{self.name}: {e}") from e
        content: str = out["choices"][0]["message"]["content"] or ""
        return content


PING_SCHEMA: dict[str, Any] = {
    "type": "object",
    "additionalProperties": False,
    "required": ["ok"],
    "properties": {"ok": {"type": "boolean"}},
}


def ping(adapter: LlmAdapter) -> dict[str, Any]:
    """One tiny structured request: can this model be reached and does it answer JSON? (decision D50)"""
    model = getattr(adapter, "model", adapter.name)
    start = time.monotonic()
    try:
        raw = adapter.complete('Answer with the JSON object {"ok": true}.', "ping", PING_SCHEMA)
        if json.loads(raw).get("ok") is not True:
            raise ValueError(f"unexpected answer {raw[:100]!r}")
    except LlmUnavailable as e:
        return {"ok": False, "model": model, "error": str(e)[:500]}
    except (ValueError, AttributeError) as e:  # JSON errors are ValueErrors; a non-object has no .get
        return {"ok": False, "model": model, "error": f"{adapter.name}: invalid answer: {e}"[:500]}
    return {"ok": True, "model": model, "latency_ms": round((time.monotonic() - start) * 1000)}


def from_spec(spec: str) -> LlmAdapter:
    """`claude`, `claude:MODEL`, `claude:MODEL@BASE_URL`, `openai:MODEL`, `openai:MODEL@BASE_URL`."""
    kind, _, rest = spec.partition(":")
    model, _, url = rest.partition("@")
    if kind == "claude":
        return Claude(model or CLAUDE_MODEL, url or None)
    if kind == "openai" and model:
        return OpenAICompatible(model, url or OLLAMA_URL, os.environ.get("NARACLIPPER_LLM_API_KEY"))
    raise ValueError(f"unknown LLM spec {spec!r}; use claude[:model] or openai:model[@url]")
