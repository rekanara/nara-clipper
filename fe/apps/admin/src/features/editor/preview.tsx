// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react"
import {
  ChevronsLeftIcon,
  ChevronsRightIcon,
  PauseIcon,
  PlayIcon,
} from "lucide-react"
import {
  WATERMARK_ANCHORS,
  type ClipRecipe,
  type ClipWatermark,
} from "@app/contracts"
import { fmtDuration, useT } from "@/i18n"
import { watermarkOf } from "./edits"
import { cropRect, drawFrame, loadFonts, pagesOf, type Boxes } from "./frame"
import { cameraAt, duration, toSource, type Span } from "./model"

/** What the inspector shows; null: nothing picked. */
export type Selected =
  "title" | "caption" | "watermark" | "camera" | "hook" | "tighten" | null

export interface PreviewHandle {
  seek: (clipMs: number) => void
  /** The proxy video, for drawing the whole source frame elsewhere. */
  video: () => HTMLVideoElement | null
  /** Play or pause. */
  toggle: () => void
  /** Play from here. */
  play: (clipMs: number) => void
  /** Clip ms shown now. */
  time: () => number
}

interface Props {
  recipe: ClipRecipe
  proxyUrl: string
  /** Clip time waiting for recipe.refit. */
  fresh: Span[]
  onTime: (clipMs: number) => void
  /** Uploaded pictures by id, loaded. */
  images: Record<string, HTMLImageElement>
  selected: Selected
  onSelect: (s: Selected) => void
  /** Not set: looking only (an old version, or a render in the way). */
  onAnchor?: (a: ClipWatermark["anchor"]) => void
  /** The picture was dragged: the new centre of the crop at `clipMs`. */
  onFocus?: (clipMs: number, cx: number, cy: number) => void
}

const W = 540
// Where the nine places are shown while a watermark is dragged, in %.
const DOTS_X = [17, 50, 83]
const DOTS_Y = [8, 50, 90]

/** Index of the segment playing at clip time t. */
function segmentAt(segs: ClipRecipe["segments"], t: number) {
  const i = segs.findIndex((_, i) => t < duration(segs.slice(0, i + 1)))
  return i < 0 ? segs.length - 1 : i
}

/**
 * Plays the 720p proxy through the recipe: clip time is mapped to source time,
 * the player jumps over cuts, and each frame is composed on a canvas.
 */
export const Preview = forwardRef<PreviewHandle, Props>(function Preview(
  {
    recipe,
    proxyUrl,
    fresh,
    onTime,
    images,
    selected,
    onSelect,
    onAnchor,
    onFocus,
  },
  ref
) {
  const t = useT()
  const video = useRef<HTMLVideoElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const clip = useRef(0) // clip ms shown
  const part = useRef(0) // the segment playing: a hook plays the same source time twice
  const [now, setNow] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [boxes, setBoxes] = useState<Boxes>({})
  const [moving, setMoving] = useState(false) // a watermark
  const drag = useRef<
    | { kind: "watermark" }
    | {
        kind: "camera"
        x: number
        y: number
        /** Crop centre and size at the start, shares of the source. */
        c: { x: number; y: number; w: number; h: number }
        at: number
        moved: boolean
      }
    | null
  >(null)
  const pages = useMemo(() => pagesOf(recipe), [recipe])
  const segs = recipe.segments
  const dur = duration(segs)
  const o = recipe.outputs[0]
  const H = Math.round((W * o.height) / o.width)

  const draw = () => {
    const v = video.current
    const ctx = canvas.current?.getContext("2d")
    if (!v || !ctx) return
    const tc = clip.current
    const next = drawFrame(
      ctx,
      v,
      recipe,
      pages,
      tc,
      fresh.some(([a, b]) => a <= tc && tc < b),
      images
    )
    setBoxes((old) =>
      JSON.stringify(old) === JSON.stringify(next) ? old : next
    )
  }
  const report = (ms: number) => {
    clip.current = ms
    setNow(ms)
    onTime(ms)
  }
  const seek = (ms: number) => {
    const v = video.current
    if (!v) return
    report(Math.min(Math.max(ms, 0), Math.max(dur - 1, 0)))
    part.current = segmentAt(segs, clip.current)
    v.currentTime = toSource(segs, clip.current) / 1000
  }
  useImperativeHandle(ref, () => ({
    seek,
    video: () => video.current,
    toggle,
    play: (ms) => {
      seek(ms)
      if (!playing) toggle()
    },
    time: () => clip.current,
  }))

  // The engine's caption fonts arrive after the first frame; draw again then.
  useEffect(() => {
    void loadFonts().then(draw)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Redraw on any change of the recipe while paused; keep the time inside the clip.
  useEffect(() => {
    part.current = segmentAt(segs, clip.current)
    if (clip.current >= dur) seek(0)
    else draw()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [recipe, fresh, images])

  // Playback: follow the video in source time, jump over cuts, stop at the end.
  useEffect(() => {
    const v = video.current
    if (!v || !playing) return
    let raf = 0
    const tick = () => {
      const s = v.currentTime * 1000
      const was = part.current
      let i = part.current
      if (s >= segs[i].end_ms) {
        // Past a segment: on to the next one, or the end of the clip.
        part.current = ++i
        if (i >= segs.length) {
          v.pause()
          setPlaying(false)
          seek(0)
          return
        }
        v.currentTime = segs[i].start_ms / 1000
      }
      const g = segs[i]
      const inside = Math.max(0, Math.min(s, g.end_ms - 1) - g.start_ms)
      clip.current = Math.min(
        dur - 1,
        duration(segs.slice(0, i)) + (i === was ? inside : 0)
      )
      if (Math.abs(clip.current - now) > 100) report(clip.current)
      draw()
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [playing, recipe, images])

  const toggle = () => {
    const v = video.current
    if (!v) return
    if (playing) {
      v.pause()
      setPlaying(false)
      return
    }
    seek(clip.current)
    void v.play().then(() => setPlaying(true))
  }

  const names = {
    title: t("editor.obj.title"),
    caption: t("editor.obj.caption"),
    watermark: t("editor.obj.watermark"),
  }
  const anchor = watermarkOf(recipe)?.anchor
  const down = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button) return
    const obj = (e.target as HTMLElement).closest<HTMLElement>("[data-obj]")
    const kind = (obj?.dataset.obj ?? "camera") as Exclude<Selected, null>
    onSelect(kind)
    if (kind === "watermark" && onAnchor) {
      drag.current = { kind }
      setMoving(true)
    } else if (kind === "camera" && onFocus) {
      const span = recipe.layout?.find(
        (l) => l.from_ms <= clip.current && clip.current < l.to_ms
      )
      if (span && span.type !== "crop_follow") return
      const { width: sw, height: sh } = recipe.source
      const c = cropRect(
        sw,
        sh,
        o.width,
        o.height,
        ...cameraAt(recipe.camera?.[o.aspect]?.keyframes ?? [], clip.current)
      )
      drag.current = {
        kind,
        x: e.clientX,
        y: e.clientY,
        c: {
          x: (c.x + c.w / 2) / sw,
          y: (c.y + c.h / 2) / sh,
          w: c.w / sw,
          h: c.h / sh,
        },
        at: clip.current,
        moved: false,
      }
    } else return
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const move = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    const r = e.currentTarget.getBoundingClientRect()
    if (d.kind === "watermark") {
      const cell = (v: number) => Math.min(2, Math.max(0, Math.floor(v * 3)))
      const a =
        WATERMARK_ANCHORS[
          cell((e.clientY - r.top) / r.height) * 3 +
            cell((e.clientX - r.left) / r.width)
        ]
      if (a !== anchor) onAnchor?.(a)
      return
    }
    const dx = e.clientX - d.x
    const dy = e.clientY - d.y
    if (!d.moved && Math.hypot(dx, dy) < 4) return
    d.moved = true
    // The centre can only go as far as the crop stays inside the source.
    const to = (v: number, size: number) =>
      Math.min(1 - size / 2, Math.max(size / 2, v))
    onFocus?.(
      d.at,
      to(d.c.x - (dx / r.width) * d.c.w, d.c.w),
      to(d.c.y - (dy / r.height) * d.c.h, d.c.h)
    )
  }
  const up = () => {
    drag.current = null
    setMoving(false)
  }

  const round =
    "inline-flex size-10 items-center justify-center rounded-full text-text hover:bg-surface-2"
  return (
    <div className="grid h-full min-h-0 grid-rows-[minmax(0,1fr)_auto] gap-2.5">
      <div className="@container-size grid min-h-0 place-items-center">
        <div
          className={`relative touch-none overflow-hidden rounded-[14px] bg-video-frame select-none ${selected === "camera" ? "ring-2 ring-mint-graphic" : ""}`}
          style={{
            width: `min(100cqw, ${(100 * o.width) / o.height}cqh)`,
            aspectRatio: `${o.width}/${o.height}`,
          }}
          onPointerDown={down}
          onPointerMove={move}
          onPointerUp={up}
          onPointerCancel={up}
        >
          <canvas
            ref={canvas}
            width={W}
            height={H}
            role="img"
            aria-label={t("editor.preview")}
            className="block size-full"
          />
          {(["title", "caption", "watermark"] as const).map((k) => {
            const b = boxes[k]
            return (
              b && (
                <button
                  key={k}
                  type="button"
                  data-obj={k}
                  aria-label={names[k]}
                  aria-pressed={selected === k}
                  className={`absolute rounded-[8px] hover:shadow-[0_0_0_1.5px_rgb(244_244_242/70%)] aria-pressed:shadow-[0_0_0_2px_var(--nc-mint)] ${k === "watermark" ? "cursor-grab" : "cursor-pointer"}`}
                  style={{
                    left: `${(b.x / o.width) * 100}%`,
                    top: `${(b.y / o.height) * 100}%`,
                    width: `${(b.w / o.width) * 100}%`,
                    height: `${(b.h / o.height) * 100}%`,
                  }}
                  onKeyDown={(e) => e.key === "Enter" && onSelect(k)}
                />
              )
            )
          })}
          {moving &&
            WATERMARK_ANCHORS.map((a, i) => (
              <span
                key={a}
                className={`pointer-events-none absolute -m-[5px] size-2.5 rounded-full border-[1.5px] ${a === anchor ? "border-mint bg-mint" : "border-white bg-video-frame/50"}`}
                style={{
                  left: `${DOTS_X[i % 3]}%`,
                  top: `${DOTS_Y[Math.floor(i / 3)]}%`,
                }}
              />
            ))}
        </div>
        {/* The proxy only feeds the canvas; kept rendered (not display:none) so frames decode. */}
        <video
          ref={video}
          src={proxyUrl}
          preload="auto"
          playsInline
          className="pointer-events-none absolute size-px opacity-0"
          onLoadedData={() => seek(clip.current)}
          onSeeked={draw}
          onPause={() => setPlaying(false)}
        />
      </div>
      <div className="flex items-center justify-center gap-1.5">
        <button
          type="button"
          className={round}
          aria-label={t("editor.back5")}
          onClick={() => seek(clip.current - 5000)}
        >
          <ChevronsLeftIcon className="size-[18px]" />
        </button>
        <button
          type="button"
          className="inline-flex size-11 items-center justify-center rounded-full bg-ink text-on-ink"
          aria-label={t(playing ? "editor.pause" : "editor.play")}
          title={t("editor.shortcuts")}
          onClick={toggle}
        >
          {playing ? (
            <PauseIcon className="size-[18px]" fill="currentColor" />
          ) : (
            <PlayIcon className="size-[18px]" fill="currentColor" />
          )}
        </button>
        <button
          type="button"
          className={round}
          aria-label={t("editor.fwd5")}
          onClick={() => seek(clip.current + 5000)}
        >
          <ChevronsRightIcon className="size-[18px]" />
        </button>
        <span className="min-w-24 text-center font-heading text-sm font-semibold tabular-nums">
          {fmtDuration(now)} / {fmtDuration(dur)}
        </span>
      </div>
    </div>
  )
})
