// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Preview frames on a canvas, ported from the engine (core/render.py compose,
// core/captions). Close to the render, not identical: fonts come from the
// browser and the proxy is 720p. The render stays the reference (plan M11 A6).

import type { ClipRecipe, LayoutSpan, Rect, Word } from "@app/contracts"
import { WATERMARK_DEFAULTS } from "./edits"
import { cameraAt, duration } from "./model"

// engine/src/naraclipper/core/recipe/presets.py
const SAFE: Record<string, [top: number, bottom: number, side: number]> = {
  square: [0.08, 0.12, 0.08],
  portrait: [0.08, 0.14, 0.08],
  landscape: [0.06, 0.1, 0.05],
}
const safe = (preset: string) => SAFE[preset] ?? [0.12, 0.18, 0.08]

// engine core/captions STYLES (colours from the design tokens).
interface Style {
  font: string
  fill: string
  active?: string
  stroke?: string
  box?: string
  upper?: boolean
  lower?: boolean
}
const STYLES: Record<string, Style> = {
  "karaoke-tebal": {
    font: "800 {s}px 'NC Montserrat', Montserrat, sans-serif",
    fill: "#F4F4F2",
    active: "#42F5C8",
    stroke: "#0B0B0C",
    upper: true,
  },
  bersih: {
    font: "600 {s}px 'NC Inter', Inter, sans-serif",
    fill: "#F4F4F2",
    stroke: "#0B0B0C",
    lower: true,
  },
  kotak: {
    font: "700 {s}px 'NC Inter', Inter, sans-serif",
    fill: "#0B0B0C",
    box: "#F4F4F2",
  },
}
// The engine's bundled caption fonts (scripts/build-fonts.sh copies them to public/).
const FONTS: [family: string, file: string, weight: string][] = [
  ["NC Montserrat", "Montserrat-ExtraBold.ttf", "800"],
  ["NC Inter", "Inter-SemiBold.ttf", "600"],
  ["NC Inter", "Inter-Bold.ttf", "700"],
]
let fonts: Promise<unknown> | undefined

/** Loads the caption fonts once; resolves when they can be drawn (failures fall back to system fonts). */
export function loadFonts() {
  fonts ??= Promise.allSettled(
    FONTS.map(([family, file, weight]) =>
      new FontFace(family, `url(/fonts/captions/${file})`, { weight })
        .load()
        .then((f) => document.fonts.add(f))
    )
  )
  return fonts
}

const font = (st: Style, size: number) => st.font.replace("{s}", String(size))
const cased = (st: Style, t: string) =>
  st.upper ? t.toUpperCase() : st.lower ? t.toLowerCase() : t

const PAUSE_MS = 250
const MAX_LINES = 2
const BREAK_AFTER = /[.,!?;:…]$/

export interface Page {
  lines: number[][]
  t0: number
  t1: number
}

export const maxChars = (w: number, h: number) => {
  const r = w / h
  return r >= 0.9 && r <= 1.1 ? 16 : r > 1.1 ? 32 : 22
}

/** engine captions.paginate */
/** `hookMs`: where the opening hook ends; its sentence and the clip never share a page. */
export function paginate(words: Word[], limit: number, hookMs = 0): Page[] {
  const pages: Page[] = []
  let lines: number[][] = []
  const flush = () => {
    if (!lines.length) return
    const idx = lines.flat()
    pages.push({
      lines,
      t0: words[idx[0]].t0_ms,
      t1: words[idx[idx.length - 1]].t1_ms,
    })
    lines = []
  }
  words.forEach((w, i) => {
    if (!w.text.trim()) return
    if (lines.length) {
      const last = lines[lines.length - 1]
      const prev = words[last[last.length - 1]]
      if (
        w.t0_ms - prev.t1_ms > PAUSE_MS ||
        BREAK_AFTER.test(prev.text) ||
        (prev.t0_ms < hookMs && hookMs <= w.t0_ms)
      )
        flush()
    }
    if (lines.length) {
      const last = lines[lines.length - 1]
      if ([...last, i].map((j) => words[j].text).join(" ").length <= limit) {
        last.push(i)
        return
      }
    }
    if (lines.length === MAX_LINES) flush()
    lines.push([i])
  })
  flush()
  return pages
}

/** engine render.crop_rect: top-left x, y and width of the crop in source pixels. */
export function cropRect(
  sw: number,
  sh: number,
  ow: number,
  oh: number,
  cx: number,
  cy: number,
  zoom: number
) {
  const aspect = ow / oh
  const w = (sw / sh > aspect ? sh * aspect : sw) / Math.max(zoom, 1)
  const h = w / aspect
  return {
    x: Math.min(Math.max(cx * sw - w / 2, 0), sw - w),
    y: Math.min(Math.max(cy * sh - h / 2, 0), sh - h),
    w,
    h,
  }
}

type Src = HTMLVideoElement

/** Region `r` (0..1 of the source) cropped to cover the box dx,dy,dw,dh. */
function cover(
  ctx: CanvasRenderingContext2D,
  v: Src,
  r: Rect | undefined,
  dx: number,
  dy: number,
  dw: number,
  dh: number
) {
  const sw = v.videoWidth
  const sh = v.videoHeight
  const reg = r
    ? { x: r.x * sw, y: r.y * sh, w: r.w * sw, h: r.h * sh }
    : { x: 0, y: 0, w: sw, h: sh }
  const c = cropRect(reg.w, reg.h, dw, dh, 0.5, 0.5, 1)
  ctx.drawImage(v, reg.x + c.x, reg.y + c.y, c.w, c.h, dx, dy, dw, dh)
}

function compose(
  ctx: CanvasRenderingContext2D,
  v: Src,
  span: LayoutSpan | undefined,
  cam: [number, number, number],
  ow: number,
  oh: number
) {
  const sw = v.videoWidth
  const sh = v.videoHeight
  switch (span?.type) {
    case "full_blur": {
      ctx.filter = `blur(${Math.round(ow / 40)}px)`
      cover(ctx, v, undefined, -20, -20, ow + 40, oh + 40)
      ctx.filter = "none"
      const wide = sw / sh > ow / oh
      const fw = wide ? ow : Math.min(ow, (oh * sw) / sh)
      const fh = wide ? Math.min(oh, (ow * sh) / sw) : oh
      ctx.drawImage(v, (ow - fw) / 2, (oh - fh) / 2, fw, fh)
      return
    }
    case "screen_facecam": {
      const s = span.screen ?? { x: 0, y: 0, w: 1, h: 1 }
      const top = Math.min(
        Math.round(oh * 0.6),
        Math.round((ow * s.h * sh) / (s.w * sw))
      )
      cover(ctx, v, s, 0, 0, ow, top)
      cover(ctx, v, span.facecam, 0, top, ow, oh - top)
      return
    }
    case "stack": {
      const half = Math.floor(oh / 2)
      cover(ctx, v, span.top, 0, 0, ow, half)
      cover(ctx, v, span.bottom, 0, half, ow, oh - half)
      return
    }
  }
  const c = cropRect(sw, sh, ow, oh, ...cam)
  ctx.drawImage(v, c.x, c.y, c.w, c.h, 0, 0, ow, oh)
}

function roundRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
  fill: string
) {
  ctx.fillStyle = fill
  ctx.beginPath()
  ctx.roundRect(x, y, w, h, r)
  ctx.fill()
}

function drawPage(
  ctx: CanvasRenderingContext2D,
  words: Word[],
  page: Page,
  t: number,
  st: Style,
  ow: number,
  y: number,
  bandH: number,
  inner: number,
  base: number
) {
  const texts = page.lines.map((ln) => ln.map((i) => cased(st, words[i].text)))
  let size = base
  const width = (ln: string[]) => {
    ctx.font = font(st, size)
    return ctx.measureText(ln.join(" ")).width
  }
  while (size > 12 && Math.max(...texts.map(width)) > inner) size -= 2
  ctx.font = font(st, size)
  const lineH = Math.round(size * 1.3)
  const pad = Math.floor(size / 4)
  const top = y + (bandH - lineH * texts.length) / 2
  const active = page.lines
    .flat()
    .filter((i) => words[i].t0_ms <= t)
    .pop()
  ctx.textBaseline = "alphabetic"
  ctx.lineJoin = "round"
  texts.forEach((ln, row) => {
    const space = ctx.measureText(" ").width
    const ws = ln.map((s) => ctx.measureText(s).width)
    const total = ws.reduce((a, b) => a + b, 0) + space * (ws.length - 1)
    let x = (ow - total) / 2
    const ly = top + row * lineH
    if (st.box)
      roundRect(
        ctx,
        x - pad,
        ly - pad / 2,
        total + 2 * pad,
        lineH + pad,
        pad,
        st.box
      )
    ln.forEach((s, k) => {
      const i = page.lines[row][k]
      const hot = st.active && (i === active || words[i].emphasis)
      const by = ly + lineH - size * 0.25
      if (st.stroke) {
        ctx.lineWidth = 2 * Math.max(2, Math.floor(size / 12))
        ctx.strokeStyle = st.stroke
        ctx.strokeText(s, x, by)
      }
      ctx.fillStyle = hot ? st.active! : st.fill
      ctx.fillText(s, x, by)
      x += ws[k] + space
    })
  })
}

function drawTitle(
  ctx: CanvasRenderingContext2D,
  text: string,
  anchor: string | undefined,
  ow: number,
  oh: number,
  top: number,
  side: number
): Box {
  const inner = ow * (1 - 2 * side)
  let size = Math.round(ow / 14)
  let lines: string[]
  const f = (s: number) => `800 ${s}px 'NC Montserrat', Montserrat, sans-serif`
  for (;;) {
    ctx.font = f(size)
    const pad = Math.floor(size / 3)
    lines = []
    for (const w of text.split(/\s+/).filter(Boolean)) {
      const next = lines.length ? `${lines[lines.length - 1]} ${w}` : w
      if (lines.length && ctx.measureText(next).width <= inner - 2 * pad)
        lines[lines.length - 1] = next
      else lines.push(w)
    }
    const widest = Math.max(...lines.map((l) => ctx.measureText(l).width))
    if ((lines.length <= 3 && widest <= inner - 2 * pad) || size <= 24) break
    size -= 4
  }
  lines = lines.slice(0, 3)
  const pad = Math.floor(size / 3)
  const lineH = Math.round(size * 1.2)
  const h = lineH * lines.length + 2 * pad
  const boxW = Math.max(...lines.map((l) => ctx.measureText(l).width)) + 2 * pad
  const y = anchor === "center" ? (oh - h) / 2 : Math.ceil(oh * top)
  roundRect(ctx, (ow - boxW) / 2, y, boxW, h, pad, "#F4F4F2")
  ctx.fillStyle = "#0B0B0C"
  ctx.textAlign = "center"
  lines.forEach((l, row) =>
    ctx.fillText(l, ow / 2, y + pad + row * lineH + lineH - size * 0.25)
  )
  ctx.textAlign = "left"
  return { x: (ow - boxW) / 2, y, w: boxW, h }
}

/** Where a watermark goes; the same numbers as engine core/watermark.py box(). */
export function watermarkBox(
  iw: number,
  ih: number,
  anchor: string,
  width: number,
  ow: number,
  oh: number,
  safeTop: number,
  safeBottom: number
): Box {
  let w = width * ow
  let h = (w * ih) / iw
  if (h > 0.4 * oh) [w, h] = [(w * 0.4 * oh) / h, 0.4 * oh]
  const side = 0.04 * ow
  return {
    x: anchor.endsWith("left")
      ? side
      : anchor.endsWith("right")
        ? ow - side - w
        : (ow - w) / 2,
    y: anchor.startsWith("top")
      ? (oh * safeTop) / 2
      : anchor.startsWith("bottom")
        ? oh - (oh * safeBottom) / 2 - h
        : (oh - h) / 2,
    w,
    h,
  }
}

export interface Box {
  x: number
  y: number
  w: number
  h: number
}
/** What a frame shows on top of the video, in output pixels: what the editor can select. */
export type Boxes = Partial<Record<"title" | "caption" | "watermark", Box>>

/** Caption pages of a recipe, computed once per edit. */
export function pagesOf(r: ClipRecipe) {
  const o = r.outputs[0]
  // Only a hook makes the source time step back (model.withHook).
  const segs = r.segments
  const i = segs.findIndex((s, i) => i > 0 && s.start_ms < segs[i - 1].end_ms)
  return paginate(
    r.captions.words,
    maxChars(o.width, o.height),
    i > 0 ? duration(segs.slice(0, i)) : 0
  )
}

/**
 * Draws clip time `t` of the recipe into a canvas sized to the output aspect.
 * `fresh` marks clip time that waits for recipe.refit: centre crop, no captions.
 */
export function drawFrame(
  ctx: CanvasRenderingContext2D,
  v: Src,
  r: ClipRecipe,
  pages: Page[],
  t: number,
  fresh: boolean,
  images: Record<string, HTMLImageElement> = {}
): Boxes {
  const boxes: Boxes = {}
  const o = r.outputs[0]
  const ow = o.width
  const oh = o.height
  const k = ctx.canvas.width / ow
  ctx.setTransform(k, 0, 0, k, 0, 0)
  ctx.imageSmoothingQuality = "high"
  ctx.fillStyle = "#0B0B0C"
  ctx.fillRect(0, 0, ow, oh)
  if (v.videoWidth) {
    const span = fresh
      ? undefined
      : r.layout?.find((s) => s.from_ms <= t && t < s.to_ms)
    const keys = r.camera?.[o.aspect]?.keyframes ?? []
    compose(ctx, v, span, fresh ? [0.5, 0.5, 1] : cameraAt(keys, t), ow, oh)
  }
  const [top, bottom, side] = safe(o.preset)
  const st = STYLES[r.captions.style] ?? STYLES["karaoke-tebal"]
  const inner = Math.round(ow * (1 - 2 * side))
  const size = Math.round(inner / (maxChars(ow, oh) * 0.62))
  const bandH = Math.round(size * 1.3 * MAX_LINES + size * 0.6)
  const span = r.layout?.find((s) => s.from_ms <= t && t < s.to_ms)
  const y =
    span?.type === "stack"
      ? Math.floor((oh - bandH) / 2)
      : {
          lower_safe: oh - Math.ceil(oh * bottom) - bandH,
          upper_safe: Math.ceil(oh * top),
          middle: Math.floor((oh - bandH) / 2),
        }[r.captions.position]
  const page = fresh ? undefined : pages.find((p) => p.t0 <= t && t < p.t1)
  if (page) {
    drawPage(ctx, r.captions.words, page, t, st, ow, y, bandH, inner, size)
    boxes.caption = { x: (ow - inner) / 2, y, w: inner, h: bandH }
  }
  const shown = (r.overlays ?? []).filter(
    (ov) => ov.from_ms <= t && t < (ov.to_ms ?? Infinity)
  )
  for (const ov of shown)
    if (ov.type === "title" && ov.text?.trim())
      boxes.title = drawTitle(ctx, ov.text.trim(), ov.anchor, ow, oh, top, side)
  for (const ov of shown) {
    const im = images[ov.asset ?? ""]
    if (ov.type !== "watermark" || !im?.naturalWidth) continue
    const b = watermarkBox(
      im.naturalWidth,
      im.naturalHeight,
      ov.anchor ?? WATERMARK_DEFAULTS.anchor,
      ov.width ?? WATERMARK_DEFAULTS.width,
      ow,
      oh,
      top,
      bottom
    )
    ctx.globalAlpha = ov.opacity ?? WATERMARK_DEFAULTS.opacity
    ctx.drawImage(im, b.x, b.y, b.w, b.h)
    ctx.globalAlpha = 1
    boxes.watermark = b
  }
  return boxes
}
