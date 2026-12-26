// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { autosaver, type SaveState } from "./autosave"

beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

it("sends only the last of quick changes, and never two at once", async () => {
  const sent: number[] = []
  let release = () => {}
  const s = autosaver<number>(
    (v) => {
      sent.push(v)
      return new Promise((r) => (release = r))
    },
    () => {},
    100
  )
  s.set(1)
  s.set(2)
  await vi.advanceTimersByTimeAsync(100)
  s.set(3)
  await vi.advanceTimersByTimeAsync(500)
  expect(sent).toEqual([2])
  release()
  await vi.advanceTimersByTimeAsync(0)
  expect(sent).toEqual([2, 3])
  expect(s.pending()).toBe(true)
  release()
  await vi.advanceTimersByTimeAsync(0)
  expect(s.pending()).toBe(false)
})

it("keeps a value that failed and sends it again on flush", async () => {
  const states: SaveState[] = []
  let ok = false
  const sent: string[] = []
  const s = autosaver<string>(
    async (v) => {
      if (!ok) throw new Error("offline")
      sent.push(v)
    },
    (x) => states.push(x),
    100
  )
  s.set("a")
  expect(await s.flush()).toBe(false)
  expect(s.pending()).toBe(true)
  ok = true
  expect(await s.flush()).toBe(true)
  expect(sent).toEqual(["a"])
  expect(states.at(-1)).toBe("saved")
})
