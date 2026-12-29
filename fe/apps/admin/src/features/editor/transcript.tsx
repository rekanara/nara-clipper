// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useMemo, useRef, useState } from "react"
import type { ClipRecipe, Segment } from "@app/contracts"
import { fmtDuration, fmtNumber, useLocale, useT } from "@/i18n"
import type { SourceWord } from "./api"
import { setWord } from "./edits"
import { add, setEdge, subtract, toClip, toSource } from "./model"
import { isCut, putBack, type Cut } from "./tighten"

type WordState = "in" | "new" | "cut" | "out"

/** A caption word by source time: its index in the base and what it says. */
interface Fix {
  i: number
  text: string
  emphasis: boolean
}

/**
 * The run's transcript around the clip. Words in the clip read normally, cut
 * words are struck through, words outside are faint. [ and ] move the clip's
 * start and end; clicking or dragging over words opens what can be done with them.
 */
export function Transcript({
  paragraphs,
  base,
  segs,
  now,
  minClip,
  cuts,
  onHook,
  onSeek,
  onSegs,
  onBase,
}: {
  paragraphs: SourceWord[][]
  base: ClipRecipe
  segs: Segment[]
  /** Source time playing. */
  now: number
  minClip: number
  /** Pauses found in the clip; the ones taken out are shown where they were. */
  cuts: Cut[]
  onHook: (h: Segment) => void
  onSeek: (sourceMs: number) => void
  onSegs: (s: Segment[], tag?: string) => void
  onBase: (r: ClipRecipe) => void
}) {
  const t = useT()
  const locale = useLocale()
  const secs = (n: number) => fmtNumber(locale, n, 1)
  const loaded = base.segments
  const [sel, setSel] = useState<[number, number] | null>(null)
  /** The pop-up waits until the drag ends. */
  const [open, setOpen] = useState(false)
  const [typing, setTyping] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const pop = useRef<HTMLDivElement>(null)
  const drag = useRef<{
    kind: "sel" | "start" | "end"
    from: number
    moved: boolean
  } | null>(null)
  // Open at the clip, not at the context before it.
  useEffect(() => {
    const el = box.current?.querySelector<HTMLElement>("[role=slider]")
    if (box.current && el) box.current.scrollTop = el.offsetTop - 60
  }, [])

  const fixes = useMemo(() => {
    const m = new Map<number, Fix>()
    base.captions.words.forEach((w, i) =>
      m.set(toSource(base.segments, w.t0_ms), {
        i,
        text: w.text,
        emphasis: !!w.emphasis,
      })
    )
    return m
  }, [base])

  const first = segs[0].start_ms
  const last = segs[segs.length - 1].end_ms
  // About half a minute of context on each side of the opened clip.
  const lo = loaded[0].start_ms - 30_000
  const hi = loaded[loaded.length - 1].end_ms + 30_000
  const from = Math.min(lo, first - 30_000)
  const to = Math.max(hi, last + 30_000)
  const words = useMemo(
    () =>
      paragraphs.flatMap((p, pi) =>
        p
          .filter((w) => w.t1_ms > from && w.t0_ms < to)
          .map((w) => ({ ...w, p: pi }))
      ),
    [paragraphs, from, to]
  )
  const states = words.map((w): WordState => {
    const mid = (w.t0_ms + w.t1_ms) / 2
    if (toClip(segs, mid) != null)
      return toClip(loaded, mid) == null ? "new" : "in"
    return mid > first && mid < last ? "cut" : "out"
  })
  const kept = (s: WordState) => s === "in" || s === "new"
  const firstIn = states.findIndex(kept)
  const lastIn = states.findLastIndex(kept)

  const close = () => {
    setSel(null)
    setOpen(false)
    setTyping(false)
  }
  const [a, b] = sel ? [Math.min(...sel), Math.max(...sel)] : [-1, -2]
  // A cut runs to the next word, so the pause after the last word goes too.
  const range = (): [number, number] => [
    words[a].t0_ms,
    words[b + 1]?.t0_ms ?? words[b].t1_ms,
  ]
  const picked = sel ? states.slice(a, b + 1) : []
  const canCut = picked.some(kept)
  const cut = () => {
    if (sel && canCut) onSegs(subtract(segs, ...range()))
    close()
  }
  const restore = () => {
    if (sel) onSegs(add(segs, ...range()))
    close()
  }
  const pauses = new Map<number, Cut[]>()
  for (const c of cuts)
    if (c.kind !== "filler" && isCut(segs, c)) {
      const i = words.findLastIndex((w) => w.t0_ms <= c.start_ms)
      pauses.set(i, [...(pauses.get(i) ?? []), c])
    }
  /** The picked words with a little air, never into the words around them. */
  const hook = () => {
    onHook({
      start_ms: Math.max(words[a].t0_ms - 100, words[a - 1]?.t1_ms ?? 0),
      end_ms: Math.min(words[b].t1_ms + 100, words[b + 1]?.t0_ms ?? Infinity),
    })
    close()
  }
  const captions = sel
    ? words
        .slice(a, b + 1)
        .flatMap((w, k) =>
          picked[k] === "in" ? (fixes.get(w.t0_ms) ?? []) : []
        )
    : []
  const allBold = captions.length > 0 && captions.every((f) => f.emphasis)

  const indexAt = (x: number, y: number) => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-i]")
    return el ? Number(el.dataset.i) : null
  }
  const moveEdge = (kind: "start" | "end", i: number) =>
    onSegs(
      setEdge(
        segs,
        kind,
        kind === "start" ? words[i].t0_ms : words[i].t1_ms,
        minClip
      ),
      "trim"
    )

  // Under the last picked word, kept inside the pane.
  useEffect(() => {
    const p = pop.current
    const w = box.current?.querySelector<HTMLElement>(`[data-i="${b}"]`)
    if (!p || !w || !box.current) return
    p.style.top = `${w.offsetTop + w.offsetHeight + 4}px`
    p.style.left = `${Math.max(0, Math.min(w.offsetLeft - 20, box.current.clientWidth - p.offsetWidth - 4))}px`
  })

  const edge = (kind: "start" | "end") => (
    <button
      type="button"
      key={kind}
      role="slider"
      aria-label={t(kind === "start" ? "editor.start" : "editor.end")}
      aria-valuenow={Math.round((kind === "start" ? first : last) / 1000)}
      aria-valuetext={fmtDuration(kind === "start" ? first : last)}
      className="mx-1 inline-flex h-6 w-3.5 cursor-ew-resize touch-none items-center justify-center rounded-[5px] bg-mint align-middle font-heading text-xs font-bold text-on-mint"
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { kind, from: -1, moved: false }
        close()
      }}
      onKeyDown={(e) => {
        const i = kind === "start" ? firstIn : lastIn
        const step = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0
        if (step && words[i + step]) {
          e.preventDefault()
          moveEdge(kind, i + step)
        }
      }}
    >
      {kind === "start" ? "[" : "]"}
    </button>
  )
  const cls: Record<WordState, string> = {
    in: "",
    new: "bg-[image:var(--nc-hatch)]",
    cut: "text-coral-text line-through decoration-2",
    out: "text-text-faint",
  }
  const item =
    "h-8 rounded-full px-3 text-[13px] font-medium whitespace-nowrap hover:bg-surface-2"
  return (
    <div
      ref={box}
      className="relative min-h-0 flex-1 overflow-auto pr-1 pb-14 text-base leading-[2] select-none"
      tabIndex={0}
      aria-label={t("editor.transcript")}
      onKeyDown={(e) => {
        if ((e.target as HTMLElement).tagName === "INPUT") return
        if (e.key === "Delete" || e.key === "Backspace") cut()
        if (e.key === "Escape") close()
      }}
      onPointerDown={(e) => {
        if (!(e.target as HTMLElement).closest("[data-i], [data-pop]")) close()
      }}
      onPointerMove={(e) => {
        const d = drag.current
        if (!d) return
        const i = indexAt(e.clientX, e.clientY)
        if (i == null || i === d.from) return
        d.moved = true
        if (d.kind === "sel") setSel([d.from, i])
        else moveEdge(d.kind, i)
      }}
      onPointerUp={() => {
        const d = drag.current
        drag.current = null
        if (d?.kind !== "sel") return
        setOpen(true)
        if (!d.moved) onSeek(words[d.from].t0_ms + 1)
      }}
      onPointerCancel={() => (drag.current = null)}
    >
      {words.map((w, i) => {
        const s = states[i]
        const fix = s === "in" ? fixes.get(w.t0_ms) : undefined
        const fixed = !!fix && fix.text !== w.text
        const playing = kept(s) && now >= w.t0_ms && now < w.t1_ms
        return (
          <span key={i}>
            {i > 0 && w.p !== words[i - 1].p && <br />}
            {i === firstIn && edge("start")}
            <span
              data-i={i}
              title={fixed ? w.text : undefined}
              className={`cursor-pointer rounded-[6px] px-px py-0.5 ${cls[s]} ${fixed ? "underline decoration-mint-graphic decoration-dotted decoration-2 underline-offset-4" : ""} ${fix?.emphasis ? "font-bold" : ""} ${i >= a && i <= b ? "bg-lilac-tint text-lilac-text" : playing ? "bg-mint-tint text-mint-text" : "hover:bg-surface-2"}`}
              onPointerDown={(e) => {
                const start = e.shiftKey && sel ? sel[0] : i
                drag.current = { kind: "sel", from: start, moved: start !== i }
                setSel([start, i])
                setOpen(false)
                setTyping(false)
              }}
            >
              {fix?.text ?? w.text}
            </span>{" "}
            {pauses.get(i)?.map((c) => {
              const s = secs((c.end_ms - c.start_ms) / 1000)
              return (
                <button
                  key={c.start_ms}
                  type="button"
                  className="mr-1 rounded-[6px] bg-coral-tint px-1.5 py-0.5 text-xs font-medium text-coral-text tabular-nums"
                  aria-label={t("editor.tighten.chip", { s })}
                  title={t("editor.tighten.chip", { s })}
                  onClick={() => onSegs(putBack(segs, [c]))}
                >
                  {t("editor.tighten.sec", { s })}
                </button>
              )
            })}
            {i === lastIn && edge("end")}
          </span>
        )
      })}
      {open && sel && (
        <div
          ref={pop}
          data-pop
          className="absolute z-10 flex gap-0.5 rounded-full bg-surface-3 p-1 leading-normal shadow-[0_0_0_1px_var(--nc-line)]"
        >
          {typing && captions[0] ? (
            <input
              autoFocus
              aria-label={t("editor.word.edit")}
              className="h-9 w-44 rounded-full bg-surface px-3.5 text-sm select-text"
              defaultValue={base.captions.words[captions[0].i].text}
              onKeyDown={(e) => {
                if (e.key === "Enter") e.currentTarget.blur()
                if (e.key === "Escape") {
                  e.currentTarget.value = ""
                  e.currentTarget.blur()
                }
              }}
              onBlur={(e) => {
                const text = e.target.value.trim()
                const { i } = captions[0]
                if (text && text !== base.captions.words[i].text)
                  onBase(setWord(base, i, { text }))
                close()
              }}
            />
          ) : (
            <>
              <button
                type="button"
                className={item}
                onClick={canCut ? cut : restore}
              >
                {t(canCut ? "editor.word.cut" : "editor.word.restore")}
              </button>
              {a === b && captions.length === 1 && (
                <button
                  type="button"
                  className={item}
                  onClick={() => setTyping(true)}
                >
                  {t("editor.word.edit")}
                </button>
              )}
              {canCut && (
                <button type="button" className={item} onClick={hook}>
                  {t("editor.word.hook")}
                </button>
              )}
              {captions.length > 0 && (
                <button
                  type="button"
                  className={item}
                  onClick={() => {
                    onBase(
                      captions.reduce(
                        (r, f) => setWord(r, f.i, { emphasis: !allBold }),
                        base
                      )
                    )
                    close()
                  }}
                >
                  {t(allBold ? "editor.word.plain" : "editor.word.emphasis")}
                </button>
              )}
            </>
          )}
        </div>
      )}
    </div>
  )
}
