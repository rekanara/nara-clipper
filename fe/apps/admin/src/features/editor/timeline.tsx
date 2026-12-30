// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useRef, useState } from "react"
import type { ClipRecipe, Segment } from "@app/contracts"
import { fmtDuration, useT } from "@/i18n"
import { titleOf, watermarkOf } from "./edits"
import {
  duration,
  moveSegEdge,
  nearestClip,
  subtract,
  toClip,
  toSource,
} from "./model"
import type { Selected } from "./preview"

const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600].map((s) => s * 1000)
const PAD = 10_000

/**
 * The clip on the source video's time, with ten seconds around it to pull in.
 * Drag anywhere to scrub, the edges of a part to trim it, a bar to select it.
 */
export function Timeline({
  recipe,
  base,
  splits,
  now,
  proxyUrl,
  selected,
  onSelect,
  onSeek,
  onSegs,
}: {
  recipe: ClipRecipe
  base: ClipRecipe
  /** Split points in source time. */
  splits: number[]
  now: number
  proxyUrl: string
  selected: Selected
  onSelect: (s: Selected) => void
  onSeek: (clipMs: number) => void
  onSegs: (s: Segment[], tag?: string) => void
}) {
  const t = useT()
  const segs = recipe.segments
  const loaded = base.segments
  const lanes = useRef<HTMLDivElement>(null)
  const drag = useRef<
    { i: number; edge: "start" | "end"; from: Segment[] } | "seek" | null
  >(null)
  const natural: [number, number] = [
    Math.max(0, Math.min(segs[0].start_ms, loaded[0].start_ms) - PAD),
    Math.min(
      recipe.source.duration_ms,
      Math.max(segs[segs.length - 1].end_ms, loaded[loaded.length - 1].end_ms) +
        PAD
    ),
  ]
  // The scale stands still while an edge is dragged.
  const [held, setHeld] = useState<[number, number] | null>(null)
  const [lo, hi] = held ?? natural
  const pct = (s: number) => `${((s - lo) / (hi - lo)) * 100}%`
  const place = (a: number, b: number) => ({
    left: pct(a),
    width: `${((b - a) / (hi - lo)) * 100}%`,
  })
  const at = (x: number) => {
    const r = lanes.current!.getBoundingClientRect()
    return Math.min(hi, Math.max(lo, lo + ((x - r.left) / r.width) * (hi - lo)))
  }
  /** A clip-time range on the source's time; one bar over any cuts inside it. */
  const span = (from: number, to: number) =>
    place(toSource(segs, from), toSource(segs, to - 1) + 1)
  const seek = (x: number) => onSeek(nearestClip(segs, at(x)))

  const dur = duration(segs)
  const step = STEPS.find((s) => dur / s <= 8) ?? STEPS[STEPS.length - 1]
  const ticks = Array.from(
    { length: Math.ceil(dur / step) },
    (_, i) => i * step
  )
  // Parts the opened version did not cover.
  const fresh = segs.flatMap((s) =>
    loaded.reduce<Segment[]>(
      (rest, o) => subtract(rest, o.start_ms, o.end_ms),
      [s]
    )
  )
  const gaps = subtract(
    [{ start_ms: lo, end_ms: hi }],
    segs[0].start_ms,
    segs[0].end_ms
  )
  const outside = segs
    .slice(1)
    .reduce((g, s) => subtract(g, s.start_ms, s.end_ms), gaps)
  const label: Record<string, string> = {
    crop_follow: t("layout.speaker"),
    stack: t("layout.stack"),
    full_blur: t("layout.full"),
    screen_facecam: t("editor.layout.screen"),
  }
  const title = titleOf(recipe)
  const mark = watermarkOf(recipe)
  const bar =
    "absolute inset-y-0 truncate rounded-[8px] bg-surface-3 px-2.5 text-left text-xs font-medium aria-pressed:bg-mint-tint aria-pressed:text-mint-text"
  const empty =
    "absolute inset-y-0 rounded-[8px] px-2.5 text-xs whitespace-nowrap text-text-muted hover:bg-surface-2"
  return (
    <div
      className="rounded-card bg-surface px-3.5 pt-2 pb-3 select-none"
      role="group"
      aria-label={t("editor.timeline")}
    >
      <div
        ref={lanes}
        className="relative grid cursor-pointer touch-none gap-1.5 pt-5"
        onPointerDown={(e) => {
          if (drag.current || e.button) return
          drag.current = "seek"
          e.currentTarget.setPointerCapture(e.pointerId)
          const obj = (e.target as HTMLElement).closest<HTMLElement>(
            "[data-obj]"
          )
          if (obj) onSelect(obj.dataset.obj as Selected)
          seek(e.clientX)
        }}
        onPointerMove={(e) => {
          const d = drag.current
          if (d === "seek") seek(e.clientX)
          else if (d)
            onSegs(moveSegEdge(d.from, d.i, d.edge, at(e.clientX)), "trim")
        }}
        onPointerUp={() => {
          drag.current = null
          setHeld(null)
        }}
        onPointerCancel={() => {
          drag.current = null
          setHeld(null)
        }}
      >
        {ticks.map((c) => (
          <span
            key={c}
            aria-hidden
            className="pointer-events-none absolute top-0 font-heading text-[11px] font-medium text-text-faint tabular-nums"
            style={{ left: pct(toSource(segs, c)) }}
          >
            {fmtDuration(c)}
          </span>
        ))}
        <div className="relative h-12">
          <div className="absolute inset-0 overflow-hidden rounded-[10px] bg-surface-2">
            <Filmstrip url={proxyUrl} lo={lo} hi={hi} hold={!!held} />
            {outside.map((g) => (
              <div
                key={g.start_ms}
                className="absolute inset-y-0 bg-surface/80"
                style={place(g.start_ms, g.end_ms)}
              />
            ))}
            {fresh.map((g) => (
              <div
                key={g.start_ms}
                className="absolute inset-y-0 bg-[image:var(--nc-hatch)] opacity-60"
                style={place(g.start_ms, g.end_ms)}
              />
            ))}
          </div>
          {segs.map((s, i) => (
            <div
              key={i}
              className="pointer-events-none absolute inset-y-0 rounded-[10px] shadow-[inset_0_0_0_2px_var(--nc-mint-graphic)]"
              style={place(s.start_ms, s.end_ms)}
            >
              {(["start", "end"] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  role="slider"
                  aria-label={t(
                    k === "start" ? "editor.partStart" : "editor.partEnd",
                    { n: i + 1 }
                  )}
                  aria-valuenow={Math.round(
                    (k === "start" ? s.start_ms : s.end_ms) / 1000
                  )}
                  aria-valuetext={fmtDuration(
                    k === "start" ? s.start_ms : s.end_ms
                  )}
                  className={`pointer-events-auto absolute inset-y-0 w-2.5 cursor-ew-resize touch-none bg-mint-graphic ${k === "start" ? "left-0 rounded-l-[10px]" : "right-0 rounded-r-[10px]"}`}
                  onPointerDown={(e) => {
                    e.stopPropagation()
                    drag.current = { i, edge: k, from: segs }
                    setHeld([lo, hi])
                    lanes.current?.setPointerCapture(e.pointerId)
                  }}
                  onKeyDown={(e) => {
                    const d = { ArrowLeft: -100, ArrowRight: 100 }[e.key]
                    if (!d) return
                    e.preventDefault()
                    const from = k === "start" ? s.start_ms : s.end_ms
                    const to = Math.min(from + d, recipe.source.duration_ms)
                    onSegs(moveSegEdge(segs, i, k, to), "trim")
                  }}
                />
              ))}
            </div>
          ))}
        </div>
        <div className="relative h-6">
          {(recipe.layout ?? []).map((l) => (
            <button
              key={l.from_ms}
              type="button"
              data-obj="camera"
              title={label[l.type]}
              aria-pressed={
                selected === "camera" && l.from_ms <= now && now < l.to_ms
              }
              className={bar}
              style={span(l.from_ms, l.to_ms)}
              onKeyDown={(e) => {
                if (e.key !== "Enter") return
                onSelect("camera")
                onSeek(l.from_ms)
              }}
            >
              {label[l.type]}
            </button>
          ))}
          {splits
            .filter((x) => toClip(segs, x) != null)
            .map((x) => (
              <div
                key={x}
                title={t("editor.pos.split")}
                className="pointer-events-none absolute inset-y-0 w-0.5 bg-text"
                style={{ left: pct(x) }}
              />
            ))}
        </div>
        <div className="relative h-6">
          <button
            type="button"
            data-obj="hook"
            title={t("editor.obj.hook")}
            aria-pressed={selected === "hook"}
            className={recipe.hook ? bar : empty}
            style={
              recipe.hook
                ? {
                    ...place(recipe.hook.start_ms, recipe.hook.end_ms),
                    paddingInline: 5,
                  }
                : { left: pct(segs[0].start_ms) }
            }
            onKeyDown={(e) => e.key === "Enter" && onSelect("hook")}
          >
            {recipe.hook ? "" : "+ "}
            {t("editor.obj.hook")}
          </button>
        </div>
        {(["title", "watermark"] as const).map((k) => {
          const end =
            k === "title" ? title && (title.to_ms ?? dur) : mark && dur
          return (
            <div key={k} className="relative h-6">
              <button
                type="button"
                data-obj={k}
                aria-pressed={selected === k}
                className={end ? bar : empty}
                style={
                  end
                    ? span(0, Math.min(end, dur))
                    : { left: pct(segs[0].start_ms) }
                }
                onKeyDown={(e) => e.key === "Enter" && onSelect(k)}
              >
                {end ? "" : "+ "}
                {t(`editor.obj.${k}`)}
              </button>
            </div>
          )
        })}
        <div
          className="pointer-events-none absolute top-4 bottom-0 w-0.5 -translate-x-1/2 bg-text before:absolute before:top-0 before:-left-[5px] before:size-3 before:rounded-full before:bg-text"
          style={{ left: pct(toSource(segs, now)) }}
        />
      </div>
    </div>
  )
}

const TH = 96 // canvas pixels, twice the lane's height

/** Frames of the proxy along [lo, hi), drawn one after another by a hidden player. */
function Filmstrip({
  url,
  lo,
  hi,
  hold,
}: {
  url: string
  lo: number
  hi: number
  /** While an edge is dragged nothing is drawn. */
  hold: boolean
}) {
  const canvas = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const c = canvas.current
    const ctx = c?.getContext("2d")
    if (!c || !ctx || hold) return
    const v = document.createElement("video")
    v.muted = true
    v.playsInline = true
    v.preload = "auto"
    v.src = url
    let i = 0
    let n = 0
    const next = () => {
      if (i < n) v.currentTime = (lo + ((i + 0.5) * (hi - lo)) / n) / 1000
    }
    v.onloadeddata = () => {
      const w = c.clientWidth * 2
      n = Math.max(1, Math.round(w / ((TH * v.videoWidth) / v.videoHeight)))
      c.width = w
      c.height = TH
      next()
    }
    v.onseeked = () => {
      const w = c.width / n
      ctx.drawImage(v, i * w, 0, w, TH)
      i++
      next()
    }
    return () => {
      v.onloadeddata = v.onseeked = null
      v.removeAttribute("src")
      v.load()
    }
  }, [url, lo, hi, hold])
  return <canvas ref={canvas} className="absolute inset-0 size-full" />
}
