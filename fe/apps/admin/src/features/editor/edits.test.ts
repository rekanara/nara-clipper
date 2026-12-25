// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import type { ClipRecipe } from "@app/contracts"
import {
  facecamRect,
  facesIn,
  partAt,
  partChanged,
  resetPart,
  setFocus,
  setLayout,
  setTitle,
  setWord,
  stackRects,
  titleOf,
} from "./edits"
import { cameraAt, remap } from "./model"

const seg = (start_ms: number, end_ms: number) => ({ start_ms, end_ms })

// A 10 s clip from source 10–20 s, one crop_follow span, camera moving 0.2 → 0.6.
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
      mode: "track_face",
      keyframes: [
        { t_ms: 0, cx: 0.2, cy: 0.5, zoom: 1 },
        { t_ms: 10_000, cx: 0.6, cy: 0.5, zoom: 1 },
      ],
    },
  },
  layout: [{ from_ms: 0, to_ms: 10_000, type: "crop_follow" }],
  captions: {
    style: "karaoke-tebal",
    position: "lower_safe",
    words: [{ t0_ms: 0, t1_ms: 500, text: "halo" }],
  },
  overlays: [],
  meta: { language: "id", title: "AI" },
  provenance: { created_by: "ai", engine_version: "1.3.0" },
} as ClipRecipe

const keys = (r: ClipRecipe) => r.camera!["9:16"].keyframes

describe("parts", () => {
  it("is the kept piece around the playhead, in base time", () => {
    const segs = [seg(10_000, 14_000), seg(16_000, 20_000)] // cut 4–6 s
    expect(partAt(base, segs, 1_000)).toEqual([0, 4_000])
    expect(partAt(base, segs, 5_000)).toEqual([6_000, 10_000])
    expect(partAt(base, [seg(8_000, 20_000)], 1_000)).toBeNull() // new part
    expect(partAt(base, base.segments, 5_000, [3_000, 7_000])).toEqual([
      3_000, 7_000,
    ])
    expect(partAt(base, base.segments, 8_000, [3_000, 7_000])).toEqual([
      7_000, 10_000,
    ])
  })
})

describe("layout and focus", () => {
  it("sets the layout of one part and merges it back on reset", () => {
    const r = setLayout(base, [6_000, 10_000], { type: "full_blur" })
    expect(r.layout).toEqual([
      { from_ms: 0, to_ms: 6_000, type: "crop_follow" },
      { from_ms: 6_000, to_ms: 10_000, type: "full_blur" },
    ])
    expect(partChanged(r, base, [6_000, 10_000])).toBe(true)
    const back = resetPart(r, base, [6_000, 10_000])
    expect(back.layout).toEqual(base.layout)
    expect(partChanged(back, base, [6_000, 10_000])).toBe(false)
  })

  it("fixes the focus in the part and leaves the path outside as it was", () => {
    const r = setFocus(base, [4_000, 8_000], 0.9, 0.3)
    const k = keys(r)
    expect(r.camera!["9:16"].mode).toBe("manual")
    expect(cameraAt(k, 5_000)).toEqual([0.9, 0.3, 1])
    expect(cameraAt(k, 7_999)).toEqual([0.9, 0.3, 1])
    expect(cameraAt(k, 2_000)[0]).toBeCloseTo(0.28) // unchanged before
    expect(cameraAt(k, 9_000)[0]).toBeCloseTo(0.56) // unchanged after
    expect(
      cameraAt(keys(setFocus(base, [4_000, 8_000], 0.5, 0.5, 2)), 6_000)[2]
    ).toBe(2)
    const back = resetPart(r, base, [4_000, 8_000])
    expect(cameraAt(keys(back), 6_000)[0]).toBeCloseTo(0.44)
  })

  it("keeps a focus edit through a cut, and gets it back when the cut is restored", () => {
    const r = setFocus(base, [0, 10_000], 0.9, 0.5)
    const cut = remap(r, [seg(10_000, 12_000), seg(15_000, 20_000)])
    expect(cameraAt(keys(cut), 3_000)[0]).toBeCloseTo(0.9)
    expect(cameraAt(keys(remap(r, r.segments)), 4_000)[0]).toBeCloseTo(0.9)
  })
})

describe("captions and title", () => {
  it("edits a word and ignores a blank text", () => {
    const r = setWord(base, 0, { text: "Halo!", emphasis: true })
    expect(r.captions.words[0]).toMatchObject({ text: "Halo!", emphasis: true })
    expect(setWord(r, 0, { text: "  " })).toBe(r)
  })

  it("adds, changes and removes the title", () => {
    const r = setTitle(base, { text: "Judul", to_ms: 3_000, anchor: "center" })
    expect(r.overlays).toEqual([
      {
        type: "title",
        text: "Judul",
        from_ms: 0,
        to_ms: 3_000,
        anchor: "center",
      },
    ])
    expect(titleOf(r)).toEqual({
      text: "Judul",
      to_ms: 3_000,
      anchor: "center",
    })
    expect(
      setTitle(r, { text: "", to_ms: null, anchor: "top_left" }).overlays
    ).toEqual([])
  })
})

describe("faces", () => {
  const tracks = [
    {
      id: 1,
      boxes: [0, 500, 1000].map((t) => ({
        t_ms: t,
        x: 0.6,
        y: 0.3,
        w: 0.1,
        h: 0.2,
      })),
    },
    {
      id: 2,
      boxes: [0, 500].map((t) => ({ t_ms: t, x: 0.2, y: 0.3, w: 0.1, h: 0.2 })),
    },
    { id: 3, boxes: [{ t_ms: 5_000, x: 0.5, y: 0.5, w: 0.1, h: 0.1 }] },
  ]
  it("finds the faces of a range, most seen first", () => {
    expect(facesIn(tracks, 0, 2_000).map((f) => f.id)).toEqual([1, 2])
  })
  it("puts the left face on top (engine stack_rects)", () => {
    const [a, b] = facesIn(tracks, 0, 2_000)
    const r = stackRects([a, b], 1920, 1080, 1080, 1920)
    expect(r.top.x).toBeLessThan(r.bottom.x)
    expect(r.top.h).toBeCloseTo(0.6)
    expect(facecamRect(a)).toEqual({ x: 0.525, y: 0.15, w: 0.25, h: 0.5 })
  })
})
