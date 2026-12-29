// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { expect, it } from "vitest"
import type { Segment } from "@app/contracts"
import type { Signals, SourceWord } from "./api"
import example from "../../../../../../schema/recipe/examples/tighten.json"
import { bridge, cutOut, find, isCut, putBack, type Cut } from "./tighten"

const ex = example as unknown as Signals & {
  segments: Segment[]
  words: SourceWord[]
  cuts: Cut[]
  kept: Segment[]
}
const quiet = ex.cuts.filter((c) => c.kind !== "sound")

it("finds what the engine finds", () => {
  expect(find(ex.words, ex, ex.segments)).toEqual(ex.cuts)
  expect(cutOut(ex.segments, quiet)).toEqual(ex.kept)
})

it("finds the same cuts once they are out, and puts back one or all", () => {
  const scope = bridge(ex.kept, ex.words)
  expect(scope).toEqual(ex.segments)
  expect(ex.cuts.map((c) => isCut(ex.kept, c))).toEqual([true, true, false])
  expect(putBack(ex.kept, quiet)).toEqual(ex.segments)
  const one = putBack(ex.kept, [quiet[0]])
  expect(ex.cuts.map((c) => isCut(one, c))).toEqual([false, true, false])
})

it("leaves a sentence the user cut alone", () => {
  // "Terus um, dia" is out: a real word lies in the hole.
  const segs = [
    { start_ms: 0, end_ms: 1900 },
    { start_ms: 3450, end_ms: 6600 },
  ]
  expect(bridge(segs, ex.words)).toEqual(segs)
})
