// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import type { ClipRecipe } from "@app/contracts"
import { push, redo, start, undo, type Draft } from "./history"

const d = (n: number): Draft => ({
  base: {} as ClipRecipe,
  segs: [{ start_ms: 0, end_ms: n }],
  splits: [],
  orig: {} as ClipRecipe,
})

describe("history", () => {
  it("undoes and redoes, and a new edit drops the redo steps", () => {
    let h = start(d(1))
    h = push(h, d(2), undefined, 0)
    h = push(h, d(3), undefined, 10)
    h = undo(undo(h))
    expect(h.now.segs[0].end_ms).toBe(1)
    expect(undo(h)).toBe(h)
    h = redo(h)
    expect(h.now.segs[0].end_ms).toBe(2)
    h = push(h, d(4), undefined, 20)
    expect(h.future).toEqual([])
    expect(redo(h)).toBe(h)
  })

  it("merges a quick run of the same edit into one step", () => {
    let h = start(d(1))
    h = push(h, d(2), "drag", 0)
    h = push(h, d(3), "drag", 300)
    h = push(h, d(4), "drag", 600)
    expect(h.past).toHaveLength(1)
    h = push(h, d(5), "drag", 2_000) // a later drag is its own step
    expect(h.past).toHaveLength(2)
    expect(undo(undo(h)).now.segs[0].end_ms).toBe(1)
  })
})
