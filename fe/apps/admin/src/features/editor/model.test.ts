// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import type { ClipRecipe } from "@app/contracts"
import {
  add,
  cameraAt,
  duration,
  hookParts,
  newParts,
  remap,
  setEdge,
  subtract,
  toClip,
  toSource,
  moveSegEdge,
  nearestClip,
  withHook,
} from "./model"

const seg = (start_ms: number, end_ms: number) => ({ start_ms, end_ms })

// A 10 s clip from source 10–20 s: words every second, keyframes at 0/5/10 s.
const base = {
  schema_version: 1,
  source: {
    id: "s",
    sha256: "x",
    duration_ms: 60_000,
    width: 1920,
    height: 1080,
    fps: 30,
  },
  segments: [seg(10_000, 20_000)],
  outputs: [{ aspect: "9:16", width: 1080, height: 1920, preset: "tiktok" }],
  camera: {
    "9:16": {
      mode: "manual",
      keyframes: [
        { t_ms: 0, cx: 0.2, cy: 0.5, zoom: 1 },
        { t_ms: 5_000, cx: 0.4, cy: 0.5, zoom: 1 },
        { t_ms: 10_000, cx: 0.6, cy: 0.5, zoom: 1 },
      ],
    },
  },
  layout: [
    { from_ms: 0, to_ms: 6_000, type: "crop_follow" },
    { from_ms: 6_000, to_ms: 10_000, type: "full_blur" },
  ],
  captions: {
    style: "karaoke-tebal",
    position: "lower_safe",
    words: Array.from({ length: 10 }, (_, i) => ({
      t0_ms: i * 1000,
      t1_ms: i * 1000 + 800,
      text: i === 3 ? "fixed" : `w${i}`,
    })),
  },
  overlays: [{ type: "title", text: "T", from_ms: 0, to_ms: 3_000 }],
  meta: { language: "id", title: "T" },
  provenance: { created_by: "ai", engine_version: "1.2.0" },
} as ClipRecipe

describe("time maps", () => {
  const segs = [seg(10_000, 15_000), seg(17_000, 20_000)]
  it("maps clip ↔ source across a cut", () => {
    expect(duration(segs)).toBe(8_000)
    expect(toSource(segs, 4_000)).toBe(14_000)
    expect(toSource(segs, 5_000)).toBe(17_000)
    expect(toClip(segs, 18_000)).toBe(6_000)
    expect(toClip(segs, 16_000)).toBeNull()
  })
  it("adds, subtracts and moves edges", () => {
    expect(subtract([seg(0, 10)], 3, 5)).toEqual([seg(0, 3), seg(5, 10)])
    expect(add([seg(0, 3), seg(5, 10)], 3, 5)).toEqual([seg(0, 10)])
    expect(setEdge(segs, "start", 6_000)).toEqual([
      seg(6_000, 15_000),
      seg(17_000, 20_000),
    ])
    expect(setEdge(segs, "start", 18_000)).toEqual([seg(18_000, 20_000)])
    expect(setEdge(segs, "end", 12_000)).toEqual([seg(10_000, 12_000)])
    expect(setEdge(segs, "end", 19_900, 1000)).toEqual([
      seg(10_000, 15_000),
      seg(17_000, 19_900),
    ])
    expect(setEdge(segs, "start", 19_900, 1000)).toEqual([seg(19_000, 20_000)])
  })
})

describe("remap", () => {
  it("cutting the middle drops its words and pins the camera at the cut", () => {
    const r = remap(base, [seg(10_000, 13_000), seg(15_000, 20_000)])
    expect(r.captions.words.map((w) => w.text)).toEqual([
      "w0",
      "w1",
      "w2",
      "w5",
      "w6",
      "w7",
      "w8",
      "w9",
    ])
    expect(r.captions.words[3]).toMatchObject({ t0_ms: 3_000, t1_ms: 3_800 })
    const keys = r.camera!["9:16"].keyframes
    expect(cameraAt(keys, 2_999)[0]).toBeCloseTo(
      cameraAt(base.camera!["9:16"].keyframes, 2_999)[0]
    )
    expect(cameraAt(keys, 3_000)[0]).toBeCloseTo(0.4) // source 15 s = old clip 5 s
    expect(r.layout).toEqual([
      { from_ms: 0, to_ms: 3_000, type: "crop_follow" },
      { from_ms: 3_000, to_ms: 4_000, type: "crop_follow" },
      { from_ms: 4_000, to_ms: 8_000, type: "full_blur" },
    ])
    expect(newParts(base.segments, r.segments)).toEqual([])
  })

  it("extending keeps the edited words and leaves the new part for refit", () => {
    const r = remap(base, [seg(8_000, 20_000)])
    expect(r.captions.words[0]).toMatchObject({ t0_ms: 2_000 })
    expect(r.captions.words[3]).toMatchObject({ text: "fixed", t0_ms: 5_000 })
    expect(newParts(base.segments, r.segments)).toEqual([[0, 2_000]])
    expect(r.layout![0]).toMatchObject({ from_ms: 2_000 })
  })

  it("trimming the end cuts the title and keyframes past the clip", () => {
    const r = remap(base, [seg(10_000, 12_000)])
    expect(r.overlays).toEqual([
      { type: "title", text: "T", from_ms: 0, to_ms: 2_000 },
    ])
    expect(r.camera!["9:16"].keyframes.every((k) => k.t_ms <= 2_000)).toBe(true)
    expect(r.captions.words).toHaveLength(2)
  })

  it("bringing a cut part back restores its words from the loaded recipe", () => {
    const cut = [seg(10_000, 13_000), seg(15_000, 20_000)]
    const back = add(cut, 13_000, 15_000)
    expect(remap(base, back).captions.words).toEqual(base.captions.words)
  })
})

describe("trimming on the timeline", () => {
  const two = [seg(1_000, 3_000), seg(5_000, 8_000)]
  it("moves one edge, up to its neighbour and never past itself", () => {
    expect(moveSegEdge(two, 1, "start", 4_000)[1]).toEqual(seg(4_000, 8_000))
    expect(moveSegEdge(two, 0, "end", 2_000)[0]).toEqual(seg(1_000, 2_000))
    expect(moveSegEdge(two, 0, "end", 9_000)).toEqual([seg(1_000, 8_000)])
    expect(moveSegEdge(two, 0, "end", 0)[0]).toEqual(seg(1_000, 1_300))
  })
  it("finds the nearest clip time of a cut", () => {
    expect(nearestClip(two, 0)).toBe(0)
    expect(nearestClip(two, 4_000)).toBe(2_000)
    expect(nearestClip(two, 6_000)).toBe(3_000)
    expect(nearestClip(two, 9_000)).toBe(4_999)
  })
  it("leaves the recipe as it is when no segment changed", () => {
    expect(remap(base, [...base.segments])).toBe(base)
  })
})

describe("hook", () => {
  const hook = { start_ms: 13_000, end_ms: 15_000 }
  const hooked = { ...base, hook }

  it("plays its parts first, then the whole clip", () => {
    const r = withHook(hooked)
    expect(r.segments).toEqual([seg(13_000, 15_000), seg(10_000, 20_000)])
    expect(r.captions.words.map((w) => w.text)).toEqual([
      "fixed",
      "w4",
      ...base.captions.words.map((w) => w.text),
    ])
    expect(r.captions.words[2].t0_ms).toBe(2_000)
    expect(cameraAt(r.camera!["9:16"]!.keyframes, 0)[0]).toBeCloseTo(0.32)
    expect(cameraAt(r.camera!["9:16"]!.keyframes, 2_000)[0]).toBeCloseTo(0.2)
    expect(r.layout!.map((l) => [l.from_ms, l.to_ms])).toEqual([
      [0, 2_000],
      [2_000, 8_000],
      [8_000, 12_000],
    ])
    expect(r.overlays).toEqual(base.overlays)
    expect(withHook(base)).toBe(base)
  })

  it("loses what is cut, and goes when its sentence does", () => {
    const some = remap(hooked, subtract(base.segments, 13_500, 14_000))
    expect(some.hook).toEqual(hook)
    expect(duration(hookParts(some.hook, some.segments))).toBe(1_500)
    const gone = subtract(base.segments, 13_100, 15_000)
    expect(remap(hooked, gone).hook).toBeNull()
    expect(remap({ ...hooked, segments: gone as never }, gone).hook).toBeNull()
  })
})
