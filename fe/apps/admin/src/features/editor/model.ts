// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Editing a recipe in the browser (plan M11 A5): segments are source time,
// everything else clip time. Changing the segments moves the clip-time parts
// that survive onto the new segments; parts the old segments never covered are
// left empty for recipe.refit to fill on the server.

import type { ClipRecipe, Keyframe, Segment } from "@app/contracts"

export type Span = [number, number]

/** One stretch of the new clip that the old segments also covered. */
export interface Piece {
  a: number // new clip time, inclusive
  b: number // new clip time, exclusive
  shift: number // old clip time = new clip time + shift
}

export const duration = (segs: Segment[]) =>
  segs.reduce((n, s) => n + s.end_ms - s.start_ms, 0)

/** Clip time → source time. */
export function toSource(segs: Segment[], t: number): number {
  let off = 0
  for (const s of segs) {
    const len = s.end_ms - s.start_ms
    if (t < off + len) return s.start_ms + Math.max(0, t - off)
    off += len
  }
  return segs.length ? segs[segs.length - 1].end_ms : 0
}

/** Source time → clip time, or null when the source time is not in the clip. */
export function toClip(segs: Segment[], s: number): number | null {
  let off = 0
  for (const g of segs) {
    if (s >= g.start_ms && s < g.end_ms) return off + s - g.start_ms
    off += g.end_ms - g.start_ms
  }
  return null
}

/** Source time → the nearest clip time: a cut leads to the part after it. */
export function nearestClip(segs: Segment[], s: number): number {
  let off = 0
  for (const g of segs) {
    if (s < g.end_ms) return off + Math.max(0, s - g.start_ms)
    off += g.end_ms - g.start_ms
  }
  return Math.max(0, off - 1)
}

function norm(segs: Segment[]): Segment[] {
  const out: Segment[] = []
  for (const s of [...segs].sort((x, y) => x.start_ms - y.start_ms)) {
    if (s.end_ms <= s.start_ms) continue
    const last = out[out.length - 1]
    if (last && s.start_ms <= last.end_ms)
      last.end_ms = Math.max(last.end_ms, s.end_ms)
    else out.push({ start_ms: s.start_ms, end_ms: s.end_ms })
  }
  return out
}

/** Segments plus the source range [a, b). */
export const add = (segs: Segment[], a: number, b: number) =>
  norm([...segs, { start_ms: a, end_ms: b }])

/** Segments without the source range [a, b). */
export function subtract(segs: Segment[], a: number, b: number): Segment[] {
  return norm(
    segs.flatMap((s) => [
      { start_ms: s.start_ms, end_ms: Math.min(s.end_ms, a) },
      { start_ms: Math.max(s.start_ms, b), end_ms: s.end_ms },
    ])
  )
}

/** Moves the first start or the last end; the clip keeps at least `min` ms. */
export function setEdge(
  segs: Segment[],
  edge: "start" | "end",
  s: number,
  min = 1000
): Segment[] {
  const first = segs[0].start_ms
  const last = segs[segs.length - 1].end_ms
  if (edge === "start") {
    const at = Math.max(0, Math.min(s, last - min))
    return at < first ? add(segs, at, first) : subtract(segs, -Infinity, at)
  }
  const at = Math.max(s, first + min)
  return at > last ? add(segs, last, at) : subtract(segs, at, Infinity)
}

/** Moves one edge of segment i, up to its neighbour; the segment keeps at least `min` ms. */
export function moveSegEdge(
  segs: Segment[],
  i: number,
  edge: "start" | "end",
  s: number,
  min = 300
): Segment[] {
  const g = segs[i]
  const at = Math.round(
    edge === "start"
      ? Math.max(segs[i - 1]?.end_ms ?? 0, Math.min(s, g.end_ms - min))
      : Math.min(
          segs[i + 1]?.start_ms ?? Infinity,
          Math.max(s, g.start_ms + min)
        )
  )
  return norm(
    segs.map((x, j) =>
      j !== i
        ? x
        : edge === "start"
          ? { ...x, start_ms: at }
          : { ...x, end_ms: at }
    )
  )
}

export function pieces(from: Segment[], to: Segment[]): Piece[] {
  const out: Piece[] = []
  let nOff = 0
  for (const n of to) {
    let oOff = 0
    for (const o of from) {
      const s0 = Math.max(n.start_ms, o.start_ms)
      const s1 = Math.min(n.end_ms, o.end_ms)
      if (s1 > s0) {
        const a = nOff + s0 - n.start_ms
        out.push({ a, b: a + s1 - s0, shift: oOff + s0 - o.start_ms - a })
      }
      oOff += o.end_ms - o.start_ms
    }
    nOff += n.end_ms - n.start_ms
  }
  return out.sort((x, y) => x.a - y.a)
}

function merge(spans: Span[]): Span[] {
  const out: Span[] = []
  for (const [a, b] of [...spans].sort((x, y) => x[0] - y[0])) {
    const last = out[out.length - 1]
    if (last && a <= last[1]) last[1] = Math.max(last[1], b)
    else out.push([a, b])
  }
  return out
}

/** New-clip ranges of `to` that `from` did not cover: these wait for recipe.refit. */
export function newParts(from: Segment[], to: Segment[]): Span[] {
  const kept = merge(pieces(from, to).map((p) => [p.a, p.b]))
  const out: Span[] = []
  let at = 0
  for (const [a, b] of kept) {
    if (a > at) out.push([at, a])
    at = Math.max(at, b)
  }
  const dur = duration(to)
  if (at < dur) out.push([at, dur])
  return out
}

/** Old clip range [from, to) in new clip time. */
function mapRange(ps: Piece[], from: number, to: number): Span[] {
  const out: Span[] = []
  for (const p of ps) {
    const x0 = Math.max(from, p.a + p.shift)
    const x1 = Math.min(to, p.b + p.shift)
    if (x1 > x0) out.push([x0 - p.shift, x1 - p.shift])
  }
  return out
}

/** (cx, cy, zoom) at clip time t, linear between keyframes (engine render.camera_at). */
export function cameraAt(
  keys: Keyframe[],
  t: number
): [number, number, number] {
  if (!keys.length) return [0.5, 0.5, 1]
  let a = keys[0]
  let b: Keyframe | undefined
  for (const k of keys) {
    if (k.t_ms <= t) a = k
    else {
      b = k
      break
    }
  }
  if (!b || a.t_ms > t) return [a.cx, a.cy, a.zoom]
  const u = (t - a.t_ms) / (b.t_ms - a.t_ms)
  return [
    a.cx + (b.cx - a.cx) * u,
    a.cy + (b.cy - a.cy) * u,
    a.zoom + (b.zoom - a.zoom) * u,
  ]
}

export const sameSegs = (a: Segment[], b: Segment[]) =>
  a.length === b.length &&
  a.every((s, i) => s.start_ms === b[i].start_ms && s.end_ms === b[i].end_ms)

/** Shorter than this, what is left of a hook after a cut is not worth playing. */
export const HOOK_MIN = 500

/** The parts of the clip its hook plays first: the hook's range without what was cut (engine invariants.hook_parts). */
export function hookParts(hook: ClipRecipe["hook"], segs: Segment[]) {
  if (!hook) return []
  const parts = segs.flatMap((s) => {
    const start_ms = Math.max(s.start_ms, hook.start_ms)
    const end_ms = Math.min(s.end_ms, hook.end_ms)
    return end_ms > start_ms ? [{ start_ms, end_ms }] : []
  })
  return duration(parts) < HOOK_MIN ? [] : parts
}

/** What is played: the hook's parts, then the clip (engine retime.with_hook). Overlays keep their times. */
export function withHook(r: ClipRecipe): ClipRecipe {
  const parts = hookParts(r.hook, r.segments)
  if (!parts.length) return r
  const out = remap({ ...r, hook: null }, [...parts, ...r.segments])
  return { ...out, overlays: r.overlays }
}

/** The recipe moved onto new segments (see the top of this file). A hook whose sentence was cut is left out. */
export function remap(r: ClipRecipe, segs: Segment[]): ClipRecipe {
  if (r.hook && !hookParts(r.hook, segs).length) r = { ...r, hook: null }
  if (sameSegs(r.segments, segs)) return r
  const ps = pieces(r.segments, segs)
  const dur = duration(segs)
  // By part, since a hook plays some of them twice.
  const words = ps.flatMap((p) =>
    r.captions.words
      .filter((w) => w.t0_ms >= p.a + p.shift && w.t0_ms < p.b + p.shift)
      .map((w) => {
        const t0 = w.t0_ms - p.shift
        return {
          ...w,
          t0_ms: t0,
          t1_ms: Math.max(t0, Math.min(w.t1_ms - p.shift, p.b)),
        }
      })
  )
  const layout = (r.layout ?? [])
    .flatMap((l) =>
      mapRange(ps, l.from_ms, l.to_ms).map(([from_ms, to_ms]) => ({
        ...l,
        from_ms,
        to_ms,
      }))
    )
    .sort((x, y) => x.from_ms - y.from_ms)
  const camera = Object.fromEntries(
    Object.entries(r.camera ?? {}).map(([aspect, cam]) => {
      // Each kept piece is pinned at its edges, so the path never slides across a cut.
      const keys = new Map<number, Keyframe>()
      for (const p of ps) {
        for (const t of [p.a, Math.max(p.a, p.b - 1)]) {
          const [cx, cy, zoom] = cameraAt(cam.keyframes, t + p.shift)
          if (!keys.has(t)) keys.set(t, { t_ms: t, cx, cy, zoom })
        }
        for (const k of cam.keyframes) {
          const t = k.t_ms - p.shift
          if (t > p.a && t < p.b - 1) keys.set(t, { ...k, t_ms: t })
        }
      }
      const sorted = [...keys.values()]
        .filter((k) => k.t_ms <= dur)
        .sort((x, y) => x.t_ms - y.t_ms)
      return [aspect, { ...cam, keyframes: sorted }]
    })
  )
  const overlays = (r.overlays ?? [])
    .filter((o) => o.from_ms < dur)
    .map((o) => ({
      ...o,
      to_ms: o.to_ms == null ? null : Math.min(o.to_ms, dur),
    }))
  const out: ClipRecipe = {
    ...r,
    segments: segs as ClipRecipe["segments"],
    captions: { ...r.captions, words },
    layout,
    camera,
    overlays,
  }
  if (r.audio?.bleep)
    out.audio = {
      ...r.audio,
      bleep: r.audio.bleep
        .flatMap((b) =>
          mapRange(ps, b.start_ms, b.end_ms).map(([start_ms, end_ms]) => ({
            start_ms,
            end_ms,
          }))
        )
        .sort((x, y) => x.start_ms - y.start_ms),
    }
  return out
}
