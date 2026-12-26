// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Edits other than cutting (plan M11c). They change the `base` recipe: the
// opened version in its own clip time. The editor shows remap(base, segments),
// so a change of position or caption survives any later cut, and a part cut
// and restored comes back with its edits.

import type {
  ClipRecipe,
  ClipWatermark,
  Keyframe,
  LayoutSpan,
  Overlay,
  Rect,
  Segment,
  Word,
} from "@app/contracts"
import { cameraAt, pieces, type Span } from "./model"

type Kind = Omit<LayoutSpan, "from_ms" | "to_ms">

/**
 * Base clip-time range of the part playing at clip time t: the kept piece
 * around t, narrowed to the layout span there. Null in a part that is new
 * (it waits for recipe.refit).
 */
export function partAt(
  base: ClipRecipe,
  segs: Segment[],
  t: number,
  /** Extra part boundaries in base time (the editor's "split here"). */
  splits: number[] = []
): Span | null {
  const p = pieces(base.segments, segs).find((x) => x.a <= t && t < x.b)
  if (!p) return null
  const bt = t + p.shift
  let a = p.a + p.shift
  let b = p.b + p.shift
  const l = base.layout?.find((x) => x.from_ms <= bt && bt < x.to_ms)
  if (l) {
    a = Math.max(a, l.from_ms)
    b = Math.min(b, l.to_ms)
  }
  for (const x of splits) {
    if (x > a && x <= bt) a = x
    else if (x > bt && x < b) b = x
  }
  return [a, b]
}

const kindOf = (s: LayoutSpan) => JSON.stringify({ ...s, from_ms: 0, to_ms: 0 })

/** Layout spans in order, touching identical neighbours merged (engine refit._join). */
function join(spans: LayoutSpan[]): LayoutSpan[] {
  const out: LayoutSpan[] = []
  for (const s of [...spans].sort((x, y) => x.from_ms - y.from_ms)) {
    const prev = out[out.length - 1]
    if (prev && prev.to_ms === s.from_ms && kindOf(prev) === kindOf(s))
      prev.to_ms = s.to_ms
    else out.push({ ...s })
  }
  return out
}

/** Spans cut to [a, b). */
const within = (spans: LayoutSpan[], a: number, b: number) =>
  spans.flatMap((s) => {
    const lo = Math.max(s.from_ms, a)
    const hi = Math.min(s.to_ms, b)
    return hi > lo ? [{ ...s, from_ms: lo, to_ms: hi }] : []
  })

/** Spans without [a, b). */
const outside = (spans: LayoutSpan[], a: number, b: number) => [
  ...within(spans, -Infinity, a),
  ...within(spans, b, Infinity),
]

/** Keyframes outside [a, b) plus `inner`, with the path outside pinned at a-1 and b. */
function spliceKeys(
  keys: Keyframe[],
  [a, b]: Span,
  inner: Keyframe[],
  dur: number
) {
  const pin = (t: number): Keyframe => {
    const [cx, cy, zoom] = cameraAt(keys, t)
    return { t_ms: t, cx, cy, zoom }
  }
  const out = keys.filter((k) => k.t_ms < a - 1 || k.t_ms > b)
  if (a > 0) out.push(pin(a - 1))
  if (b < dur) out.push(pin(b))
  const byT = new Map(out.map((k) => [k.t_ms, k]))
  for (const k of inner) byT.set(k.t_ms, k)
  return [...byT.values()].sort((x, y) => x.t_ms - y.t_ms)
}

const clipDur = (r: ClipRecipe) =>
  r.segments.reduce((n, s) => n + s.end_ms - s.start_ms, 0)

/** Layout of the part [a, b) set to `kind`. */
export function setLayout(r: ClipRecipe, [a, b]: Span, kind: Kind): ClipRecipe {
  const spans = r.layout ?? []
  return {
    ...r,
    layout: join([
      ...outside(spans, a, b),
      { ...kind, from_ms: a, to_ms: b } as LayoutSpan,
    ]),
  }
}

/** A fixed manual focus (cx, cy at the current zoom) over the part [a, b). */
export function setFocus(
  r: ClipRecipe,
  part: Span,
  cx: number,
  cy: number,
  /** Kept as it is at the part's start when not given. */
  zoom?: number
): ClipRecipe {
  const aspect = r.outputs[0].aspect
  const cam = r.camera?.[aspect] ?? {
    mode: "track_face" as const,
    keyframes: [],
  }
  zoom ??= cameraAt(cam.keyframes, part[0])[2]
  const k = (t: number) => ({ t_ms: t, cx: round(cx), cy: round(cy), zoom })
  const keyframes = spliceKeys(
    cam.keyframes,
    part,
    [k(part[0]), k(Math.max(part[0], part[1] - 1))],
    clipDur(r)
  )
  return {
    ...r,
    camera: { ...r.camera, [aspect]: { ...cam, mode: "manual", keyframes } },
  }
}

const round = (x: number) => Math.round(Math.min(Math.max(x, 0), 1) * 1e4) / 1e4

/** Layout and camera of the part [a, b) as in `from` (the opened version). */
export function resetPart(
  r: ClipRecipe,
  from: ClipRecipe,
  part: Span
): ClipRecipe {
  const [a, b] = part
  const aspect = r.outputs[0].aspect
  const cam = r.camera?.[aspect]
  const orig = from.camera?.[aspect]
  const out: ClipRecipe = {
    ...r,
    layout: join([
      ...outside(r.layout ?? [], a, b),
      ...within(from.layout ?? [], a, b),
    ]),
  }
  if (cam && orig) {
    const at = (t: number): Keyframe => {
      const [cx, cy, zoom] = cameraAt(orig.keyframes, t)
      return { t_ms: t, cx, cy, zoom }
    }
    const inner = [
      at(a),
      ...orig.keyframes.filter((k) => k.t_ms > a && k.t_ms < b - 1),
      at(Math.max(a, b - 1)),
    ]
    out.camera = {
      ...r.camera,
      [aspect]: {
        ...cam,
        keyframes: spliceKeys(cam.keyframes, part, inner, clipDur(r)),
      },
    }
  }
  return out
}

/** Whether the part's layout or camera differs from `from`. */
export function partChanged(r: ClipRecipe, from: ClipRecipe, [a, b]: Span) {
  const aspect = r.outputs[0].aspect
  const keys = (x: ClipRecipe) =>
    [a, (a + b) / 2, b - 1].map((t) =>
      cameraAt(x.camera?.[aspect]?.keyframes ?? [], t).join()
    )
  return (
    JSON.stringify(within(r.layout ?? [], a, b)) !==
      JSON.stringify(within(from.layout ?? [], a, b)) ||
    keys(r).join() !== keys(from).join()
  )
}

/** Caption word i of the base changed; a blank text is ignored. */
export function setWord(
  r: ClipRecipe,
  i: number,
  patch: Partial<Word>
): ClipRecipe {
  if (patch.text != null && !patch.text.trim()) return r
  const words = r.captions.words.map((w, j) =>
    j === i ? { ...w, ...patch } : w
  )
  return { ...r, captions: { ...r.captions, words } }
}

export interface Title {
  text: string
  /** null = the whole clip */
  to_ms: number | null
  anchor: "top_left" | "center"
}

export const titleOf = (r: ClipRecipe): Title | null => {
  const o = r.overlays?.find((x) => x.type === "title")
  return o
    ? {
        text: o.text ?? "",
        to_ms: o.to_ms,
        anchor: o.anchor === "center" ? "center" : "top_left",
      }
    : null
}

/** The title overlay set (from the clip start) or removed when its text is blank. */
export function setTitle(r: ClipRecipe, t: Title): ClipRecipe {
  const rest = (r.overlays ?? []).filter((o) => o.type !== "title")
  const title: Overlay = {
    type: "title",
    text: t.text,
    from_ms: 0,
    to_ms: t.to_ms,
    anchor: t.anchor,
  }
  return { ...r, overlays: t.text.trim() ? [title, ...rest] : rest }
}

/** What the engine takes for a watermark that leaves these out (core/watermark.py). */
export const WATERMARK_DEFAULTS = {
  anchor: "top_right",
  width: 0.25,
  opacity: 0.85,
} as const

export const watermarkOf = (r: ClipRecipe): ClipWatermark | null => {
  const o = r.overlays?.find((x) => x.type === "watermark" && x.asset)
  return o
    ? {
        asset: o.asset!,
        anchor: o.anchor ?? WATERMARK_DEFAULTS.anchor,
        width: o.width ?? WATERMARK_DEFAULTS.width,
        opacity: o.opacity ?? WATERMARK_DEFAULTS.opacity,
      }
    : null
}

/** The watermark over the whole clip, or taken off (null). */
export function setWatermark(
  r: ClipRecipe,
  w: ClipWatermark | null
): ClipRecipe {
  const rest = (r.overlays ?? []).filter((o) => o.type !== "watermark")
  return {
    ...r,
    overlays: w
      ? [...rest, { type: "watermark", ...w, from_ms: 0, to_ms: null }]
      : rest,
  }
}

// --- faces (engine faces.json, source time, 0..1 boxes) ------------------------

export interface Box {
  t_ms: number
  x: number
  y: number
  w: number
  h: number
}
export interface FaceTrack {
  id: number
  boxes: Box[]
}
/** A face seen in a source range: its median box and how often it was seen. */
export interface Face {
  id: number
  n: number
  box: Box
  boxes: Box[]
}

const median = (xs: number[]) =>
  [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)]

/** Faces seen in source [a, b), most seen first. */
export function facesIn(tracks: FaceTrack[], a: number, b: number): Face[] {
  return tracks
    .map((tr) => {
      const bs = tr.boxes.filter((x) => a <= x.t_ms && x.t_ms < b)
      if (!bs.length) return null
      const box = {
        t_ms: median(bs.map((x) => x.t_ms)),
        x: median(bs.map((x) => x.x)),
        y: median(bs.map((x) => x.y)),
        w: median(bs.map((x) => x.w)),
        h: median(bs.map((x) => x.h)),
      }
      return { id: tr.id, n: bs.length, box, boxes: bs }
    })
    .filter((f): f is Face => f != null)
    .sort((x, y) => y.n - x.n)
}

const STACK_HEADROOM = 3.0 // engine reframe.py
const STACK_MAX_SCALE = 2.0

/** engine reframe.stack_rects for two chosen faces (left one on top). */
export function stackRects(
  two: [Face, Face],
  sw: number,
  sh: number,
  ow: number,
  oh: number
): { top: Rect; bottom: Rect } {
  const aspect = ow / (oh / 2)
  const r4 = (v: number) => Math.round(v * 1e4) / 1e4
  const [top, bottom] = [...two]
    .sort((p, q) => p.box.x - q.box.x)
    .map(({ box: m }) => {
      let hp = Math.max(m.h * sh * STACK_HEADROOM, oh / 2 / STACK_MAX_SCALE)
      let wp = hp * aspect
      if (wp > sw) [wp, hp] = [sw, sw / aspect]
      if (hp > sh) [hp, wp] = [sh, sh * aspect]
      const cx = (m.x + m.w / 2) * sw
      const cy = (m.y + m.h / 2) * sh + 0.1 * hp
      const x = Math.min(Math.max(cx - wp / 2, 0), sw - wp)
      const y = Math.min(Math.max(cy - hp / 2, 0), sh - hp)
      return { x: r4(x / sw), y: r4(y / sh), w: r4(wp / sw), h: r4(hp / sh) }
    })
  return { top, bottom }
}

/** engine reframe.plan_layout facecam box: 2.5× the face, centred on it. */
export function facecamRect(f: Face): Rect {
  const bs = f.boxes
  const fx = bs.reduce((n, b) => n + b.x + b.w / 2, 0) / bs.length
  const fy = bs.reduce((n, b) => n + b.y + b.h / 2, 0) / bs.length
  const w = Math.min(1, Math.max(...bs.map((b) => b.w)) * 2.5)
  const h = Math.min(1, Math.max(...bs.map((b) => b.h)) * 2.5)
  const r4 = (v: number) => Math.round(v * 1e4) / 1e4
  return {
    x: r4(Math.min(Math.max(fx - w / 2, 0), 1 - w)),
    y: r4(Math.min(Math.max(fy - h / 2, 0), 1 - h)),
    w: r4(w),
    h: r4(h),
  }
}
