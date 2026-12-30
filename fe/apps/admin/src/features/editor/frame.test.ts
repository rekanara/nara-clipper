// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import { cropRect, maxChars, paginate, watermarkBox } from "./frame"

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
    expect(paginate(words, 40, 200).map((p) => p.lines)[0]).toEqual([[0]])
    expect(maxChars(1080, 1920)).toBe(22)
  })
  it("crops the largest output-aspect box, clamped inside the source", () => {
    const c = cropRect(1920, 1080, 1080, 1920, 0.99, 0.5, 1)
    expect(c.w).toBeCloseTo(607.5)
    expect(c.x + c.w).toBeCloseTo(1920)
  })
  // The same numbers as engine tests/test_render.py: preview and render must agree.
  it("places a watermark in every corner and caps its height", () => {
    const at = (a: string, iw = 200, ih = 100) =>
      watermarkBox(iw, ih, a, 0.25, 1000, 2000, 0.1, 0.2)
    expect(at("top_left")).toEqual({ x: 40, y: 100, w: 250, h: 125 })
    expect(at("top_right").x).toBe(710)
    expect(at("center")).toMatchObject({ x: 375, y: 937.5 })
    expect(at("bottom_center").y).toBe(2000 - 200 - 125)
    expect(at("center_left")).toMatchObject({ x: 40, y: 937.5 })
    expect(at("center", 10, 100)).toMatchObject({ w: 80, h: 800 })
  })
})
