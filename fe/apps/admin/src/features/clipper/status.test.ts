// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import {
  aiProblem,
  errorCode,
  pickedBy,
  stageMeta,
  statusTag,
  steadyUrl,
} from "./status"

describe("run status helpers", () => {
  it("maps statuses to DESIGN 2.5 tags", () => {
    expect(statusTag("DONE")).toEqual({ tone: "ok", key: "run.status.done" })
    expect(statusTag("TRANSCRIBING")).toEqual({
      tone: "run",
      key: "stage.transcribe",
    })
    expect(statusTag("FAILED").tone).toBe("bad")
    expect(statusTag("CANCELED").tone).toBe("muted")
  })
  it("describes stage progress with real numbers", () => {
    const s = {
      key: "transcribe",
      status: "running",
      progress: 0.3,
      done: 3,
      total: 10,
    } as const
    expect(stageMeta(s)).toEqual({
      key: "stage.meta.parts",
      vars: { done: 3, total: 10 },
    })
    expect(stageMeta({ ...s, key: "select", status: "waiting" })).toEqual({
      key: "stage.meta.waiting",
    })
    expect(stageMeta({ ...s, key: "download", total: 0 })).toEqual({
      key: "stage.meta.percent",
      vars: { percent: 30 },
    })
    expect(stageMeta({ ...s, status: "queued" })).toEqual({
      key: "stage.meta.queued",
    })
    expect(errorCode("E_RENDER_FAILED: boom")).toBe("E_RENDER_FAILED")
  })

  it("names the model that picked the moments", () => {
    const clip = (model: string | null) => ({ model }) as never
    expect(
      pickedBy({
        clips: [
          clip("claude:claude-opus-5-5"),
          clip("openai:qwen3@http://gpu:11434/v1"),
        ],
        warnings: [{ code: "W_LLM_FALLBACK", message: "" }],
      })
    ).toEqual({
      models: ["claude-opus-5-5", "qwen3"],
      heuristic: false,
      fallback: true,
    })
    expect(pickedBy({ clips: [clip(null)], warnings: [] })).toEqual({
      models: [],
      heuristic: true,
      fallback: false,
    })
  })
  it("keeps a player's URL when only the signature changed", () => {
    const a = "http://h/v1-clip.mp4?exp=1&sig=a"
    expect(steadyUrl(a, "http://h/v1-clip.mp4?exp=6&sig=b")).toBe(a)
    const v2 = "http://h/v2-clip.mp4?exp=6&sig=c"
    expect(steadyUrl(a, v2)).toBe(v2)
  })
})

describe("aiProblem", () => {
  it.each([
    ["claude:x: Error code: 401 - {'type': 'authentication_error'}", "key"],
    ["claude:x: Error code: 400 - Your credit balance is too low", "credit"],
    ["openai:gpt@https://x/v1: HTTP 404", "model"],
    ["E_LLM_UNAVAILABLE: openai:gpt@https://x/v1: HTTP 429", "busy"],
    ["claude:x: Connection error.", "network"],
    ["E_LLM_INVALID: the model wrote nothing for this clip", "answer"],
  ])("%s", (error, key) => {
    expect(aiProblem(error)).toBe(`ai.problem.${key}`)
  })
  it("leaves what it does not know to the message", () => {
    expect(aiProblem("CANCELED: the run was stopped")).toBeNull()
    expect(aiProblem(null)).toBeNull()
  })
})
