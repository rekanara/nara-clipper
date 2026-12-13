// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { describe, expect, it } from "vitest"
import { errorCode, stageMeta, statusTag } from "./status"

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
    expect(errorCode("E_RENDER_FAILED: boom")).toBe("E_RENDER_FAILED")
  })
})
