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
import type { ClipRecipe } from "@app/contracts"
import { fmtDuration, useT } from "@/i18n"
import { drawFrame, loadFonts, pagesOf } from "./frame"
import { duration, toSource, type Span } from "./model"

export interface PreviewHandle {
  seek: (clipMs: number) => void
  /** The proxy video, for drawing the whole source frame elsewhere. */
  video: () => HTMLVideoElement | null
  /** Play or pause. */
  toggle: () => void
  /** Clip ms shown now. */
  time: () => number
}

interface Props {
  recipe: ClipRecipe
  proxyUrl: string
  /** Clip time waiting for recipe.refit. */
  fresh: Span[]
  onTime: (clipMs: number) => void
}

const W = 360

/**
 * Plays the 540p proxy through the recipe: clip time is mapped to source time,
 * the player jumps over cuts, and each frame is composed on a canvas.
 */
export const Preview = forwardRef<PreviewHandle, Props>(function Preview(
  { recipe, proxyUrl, fresh, onTime },
  ref
) {
  const t = useT()
  const video = useRef<HTMLVideoElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const clip = useRef(0) // clip ms shown
  const [now, setNow] = useState(0)
  const [playing, setPlaying] = useState(false)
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
    drawFrame(
      ctx,
      v,
      recipe,
      pages,
      tc,
      fresh.some(([a, b]) => a <= tc && tc < b)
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
    v.currentTime = toSource(segs, clip.current) / 1000
  }
  useImperativeHandle(ref, () => ({
    seek,
    video: () => video.current,
    toggle,
    time: () => clip.current,
  }))

  // The engine's caption fonts arrive after the first frame; draw again then.
  useEffect(() => {
    void loadFonts().then(draw)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Redraw on any change of the recipe while paused; keep the time inside the clip.
  useEffect(() => {
    if (clip.current >= dur) seek(0)
    else draw()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [recipe, fresh])

  // Playback: follow the video in source time, jump over cuts, stop at the end.
  useEffect(() => {
    const v = video.current
    if (!v || !playing) return
    let raf = 0
    const tick = () => {
      const s = v.currentTime * 1000
      let off = 0
      let i = segs.findIndex((g) => {
        if (s >= g.start_ms - 40 && s < g.end_ms) return true
        off += g.end_ms - g.start_ms
        return false
      })
      if (i < 0) {
        // Past a segment: on to the next one, or the end of the clip.
        off = 0
        i = segs.findIndex((g) => {
          if (g.start_ms > s) return true
          off += g.end_ms - g.start_ms
          return false
        })
        if (i < 0) {
          v.pause()
          setPlaying(false)
          report(0)
          v.currentTime = segs[0].start_ms / 1000
          return
        }
        v.currentTime = segs[i].start_ms / 1000
      }
      clip.current = Math.min(dur - 1, off + Math.max(0, s - segs[i].start_ms))
      if (Math.abs(clip.current - now) > 100) report(clip.current)
      draw()
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [playing, recipe])

  const toggle = () => {
    const v = video.current
    if (!v) return
    if (playing) {
      v.pause()
      setPlaying(false)
      return
    }
    v.currentTime = toSource(segs, clip.current) / 1000
    void v.play().then(() => setPlaying(true))
  }

  return (
    <div className="grid gap-3">
      <div className="flex justify-center rounded-thumb bg-video-frame p-3">
        <div className="relative">
          <canvas
            ref={canvas}
            width={W}
            height={H}
            className="block max-h-[70vh] w-auto max-w-full rounded-[12px]"
            style={{ aspectRatio: `${o.width}/${o.height}` }}
          />
          <span className="absolute top-2 right-2 rounded-full bg-video-frame/75 px-2 py-0.5 text-xs text-white">
            {fmtDuration(now)} / {fmtDuration(dur)}
          </span>
          <span className="absolute bottom-2 left-2 rounded-full bg-video-frame/75 px-2 py-0.5 text-xs text-white">
            {t("editor.preview")}
          </span>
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
      <div className="flex items-center gap-2">
        <button
          type="button"
          className="nc-pill size-10 p-0"
          aria-label={t("editor.back5")}
          onClick={() => seek(clip.current - 5000)}
        >
          <ChevronsLeftIcon className="mx-auto size-[18px]" />
        </button>
        <button
          type="button"
          className="inline-flex size-10 items-center justify-center rounded-full bg-ink text-on-ink"
          aria-label={t(playing ? "editor.pause" : "editor.play")}
          onClick={toggle}
        >
          {playing ? (
            <PauseIcon className="size-[18px]" />
          ) : (
            <PlayIcon className="size-[18px]" />
          )}
        </button>
        <button
          type="button"
          className="nc-pill size-10 p-0"
          aria-label={t("editor.fwd5")}
          onClick={() => seek(clip.current + 5000)}
        >
          <ChevronsRightIcon className="mx-auto size-[18px]" />
        </button>
        <input
          type="range"
          min={0}
          max={Math.max(dur - 1, 0)}
          value={now}
          aria-label={t("editor.position")}
          className="flex-1 accent-mint-graphic"
          onChange={(e) => seek(Number(e.target.value))}
        />
        <span className="font-heading text-sm font-semibold tabular-nums">
          {fmtDuration(now)}
        </span>
      </div>
      <p className="text-xs text-text-muted">{t("editor.previewNote")}</p>
    </div>
  )
})
