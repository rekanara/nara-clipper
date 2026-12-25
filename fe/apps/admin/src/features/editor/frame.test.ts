// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import { cropRect, maxChars, paginate } from "./frame"

const w = (t0_ms: number, text: string) => ({ t0_ms, t1_ms: t0_ms + 200, text })

describe("engine ports", () => {
  it("paginates like core/captions: line limit, two lines, pause and punctuation breaks", () => {
    const words = [
      w(0, "satu"),
      w(200, "dua"),
      w(400, "tiga."),
      w(600, "empat"),
      w(1400, "lima"),
    ]
    expect(paginate(words, 9).map((p) => p.lines)).toEqual([
      [[0, 1], [2]],
      [[3]],
      [[4]],
    ])
    expect(maxChars(1080, 1920)).toBe(22)
  })
  it("crops the largest output-aspect box, clamped inside the source", () => {
    const c = cropRect(1920, 1080, 1080, 1920, 0.99, 0.5, 1)
    expect(c.w).toBeCloseTo(607.5)
    expect(c.x + c.w).toBeCloseTo(1920)
  })
})
