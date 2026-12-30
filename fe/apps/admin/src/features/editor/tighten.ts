// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Pauses and filler words the clip can do without (plan M15, D63). The same
// code as engine/src/naraclipper/core/tighten.py, tested with the same example
// (schema/recipe/examples/tighten.json); see there for the why.

import type { Segment } from "@app/contracts"
import type { Signals, SourceWord } from "./api"
import { add, subtract, toClip } from "./model"

const MIN_MS = 600
const PAD_MS = 125
const QUIET_DB = 15
const FILLER = /^(u+m+|u+h+m*|e{2,}h?|e+m+|e+r+m*|h+m+)[.,?!…]*$/i

export interface Cut {
  start_ms: number
  end_ms: number
  /** "sound": something is heard there (laughter, a breath, a missed word), so only the user can tell. */
  kind: "pause" | "filler" | "sound"
}

const isFiller = (w: SourceWord) => FILLER.test(w.text.trim())

/** Cuts inside the segments, in source time. */
export function find(
  words: SourceWord[],
  { energy_db: energy, hop_ms: hop }: Signals,
  segs: Segment[]
): Cut[] {
  const inside = segs.map((s) =>
    words.filter(
      (w) => s.start_ms <= w.t0_ms && w.t1_ms <= s.end_ms && w.text.trim()
    )
  )
  const speech = inside
    .flat()
    .flatMap((w) =>
      energy.slice(Math.floor(w.t0_ms / hop), Math.floor(w.t1_ms / hop) + 1)
    )
    .sort((a, b) => a - b)
  if (!speech.length) return []
  const limit = speech[Math.floor((speech.length - 1) / 2)] - QUIET_DB
  return inside.flatMap((ws) => {
    const real = ws.filter((w) => !isFiller(w))
    return real.slice(1).flatMap((y, i) => {
      const lo = real[i].t1_ms
      const hi = y.t0_ms
      const fillers = ws.filter(
        (w) => isFiller(w) && w.t0_ms >= lo && w.t1_ms <= hi
      )
      return hi - lo > MIN_MS || fillers.length
        ? gap(lo, hi, fillers, energy, hop, limit)
        : []
    })
  })
}

function gap(
  lo: number,
  hi: number,
  fillers: SourceWord[],
  energy: number[],
  hop: number,
  limit: number
): Cut[] {
  const runs: [number, number][] = [] // stretches that are quiet or a filler
  for (let h = Math.floor(lo / hop); h < Math.ceil(hi / hop); h++) {
    const a = Math.max(lo, h * hop)
    const b = Math.min(hi, (h + 1) * hop)
    const quiet = h >= energy.length || energy[h] < limit
    if (quiet || fillers.some((w) => w.t0_ms < b && w.t1_ms > a)) {
      const last = runs[runs.length - 1]
      if (last?.[1] === a) last[1] = b
      else runs.push([a, b])
    }
  }
  const out = runs.flatMap(([a, b]): Cut[] => {
    const said = fillers.filter((w) => w.t0_ms < b && w.t1_ms > a)
    if (said.length)
      return [
        {
          start_ms: Math.min(a + PAD_MS, said[0].t0_ms),
          end_ms: Math.max(b - PAD_MS, said[said.length - 1].t1_ms),
          kind: "filler",
        },
      ]
    return b - a > MIN_MS
      ? [{ start_ms: a + PAD_MS, end_ms: b - PAD_MS, kind: "pause" }]
      : []
  })
  return out.length || hi - lo <= MIN_MS
    ? out
    : [{ start_ms: lo + PAD_MS, end_ms: hi - PAD_MS, kind: "sound" }]
}

/**
 * The segments with the pauses already taken out put back: only a hole with
 * no real word in it is a pause, a sentence the user cut stays cut.
 */
export function bridge(segs: Segment[], words: SourceWord[]): Segment[] {
  return segs.slice(1).reduce((out, s, i) => {
    const from = segs[i].end_ms
    const said = words.some((w) => {
      const mid = (w.t0_ms + w.t1_ms) / 2
      return mid > from && mid < s.start_ms && w.text.trim() && !isFiller(w)
    })
    return said ? out : add(out, from, s.start_ms)
  }, segs)
}

/** Whether the clip plays without this one. */
export const isCut = (segs: Segment[], c: Cut) =>
  toClip(segs, (c.start_ms + c.end_ms) / 2) == null

export const cutOut = (segs: Segment[], cuts: Cut[]) =>
  cuts.reduce((out, c) => subtract(out, c.start_ms, c.end_ms), segs)

/** Every hole a cut lies in is filled whole, whoever made it. */
export const putBack = (segs: Segment[], cuts: Cut[]) =>
  segs
    .slice(1)
    .map((s, i) => [segs[i].end_ms, s.start_ms])
    .filter(([a, b]) => cuts.some((c) => c.start_ms < b && c.end_ms > a))
    .reduce((out, [a, b]) => add(out, a, b), segs)
