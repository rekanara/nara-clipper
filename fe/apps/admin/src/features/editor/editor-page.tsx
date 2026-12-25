// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useMemo, useRef, useState } from "react"
import { Link, useBlocker, useNavigate } from "@tanstack/react-router"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { Redo2Icon, Undo2Icon } from "lucide-react"
import type {
  ClipRecipe,
  ClipVersion,
  EditorView,
  Segment,
} from "@app/contracts"
import { ApiError } from "@/lib/api-client"
import { errorText, fmtDuration, useLocale, useT } from "@/i18n"
import { editorApi, fetchTranscript, type SourceWord } from "./api"
import {
  add,
  duration,
  newParts,
  remap,
  setEdge,
  subtract,
  toClip,
  toSource,
} from "./model"
import { push, redo, start, undo, type Draft } from "./history"
import { CaptionPanel, HistoryPanel, PositionPanel, TitlePanel } from "./panels"
import { Preview, type PreviewHandle } from "./preview"

/** A caption word of the draft by source time: its index, its text when changed in the editor. */
interface Fix {
  i: number
  text: string | null
  emphasis: boolean
}

const TABS = ["cut", "position", "caption", "title", "history"] as const
type Tab = (typeof TABS)[number]

// Longest clip each preset allows (engine presets.py, server recipedomain.PresetMaxMs).
const MIN = 60_000
const PRESET_MAX: Record<string, number> = {
  tiktok: 10 * MIN,
  square: 10 * MIN,
  portrait: 10 * MIN,
  shorts: 3 * MIN,
  reels: 3 * MIN,
  landscape: 60 * MIN,
}
const MIN_CLIP = 1000
const NONE: [number, number][] = []

const same = (a: Segment[], b: Segment[]) =>
  a.length === b.length &&
  a.every((s, i) => s.start_ms === b[i].start_ms && s.end_ms === b[i].end_ms)

export function EditorPage({
  runId,
  clipId,
}: {
  runId: string
  clipId: string
}) {
  const t = useT()
  const view = useQuery({
    queryKey: ["editor", clipId],
    queryFn: () => editorApi.get(runId, clipId),
    refetchOnWindowFocus: false,
  })
  if (view.isLoading)
    return <p className="text-text-muted">{t("common.loading")}</p>
  if (!view.data)
    return (
      <p className="text-text-muted">
        {view.error ? errorText(view.error) : t("run.notFound")}
      </p>
    )
  return (
    <Editor
      key={view.data.clip.version}
      view={view.data}
      reload={() => void view.refetch()}
    />
  )
}

function Editor({ view, reload }: { view: EditorView; reload: () => void }) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const loaded = view.recipe
  // The draft (history.ts): the opened version with every edit but the cuts
  // (`base`, in its own clip time), the segments, and the split points.
  const opened = useMemo<Draft>(
    () => ({ base: loaded, segs: loaded.segments, splits: [] }),
    [loaded]
  )
  const [hist, setHist] = useState(() => start(opened))
  const { base, segs, splits } = hist.now
  const edit = (patch: Partial<Draft>, tag?: string) =>
    setHist((h) => push(h, { ...h.now, ...patch }, tag))
  const [word, setWord] = useState<number | null>(null)
  const [now, setNow] = useState(0)
  const [tab, setTab] = useState<Tab>("cut")
  const [viewing, setViewing] = useState<ClipVersion | null>(null)
  const preview = useRef<PreviewHandle>(null)
  const recipe = useMemo(() => remap(base, segs), [base, segs])
  const fresh = useMemo(() => newParts(loaded.segments, segs), [loaded, segs])
  const dirty = base !== loaded || !same(segs, loaded.segments)
  const dur = duration(segs)
  const limit = PRESET_MAX[loaded.outputs[0].preset] ?? Infinity
  const transcript = useQuery({
    queryKey: ["transcript", view.transcriptUrl.split("?")[0]],
    queryFn: () => fetchTranscript(view.transcriptUrl),
    staleTime: Infinity,
  })

  const done = (msg: string) => {
    saved.current = true
    toast.success(msg)
    void qc.invalidateQueries({ queryKey: ["run", view.runId] })
    void navigate({ to: "/app/runs/$id", params: { id: view.runId } })
  }
  const save = useMutation({
    mutationFn: (r: ClipRecipe) =>
      editorApi.save(view.runId, view.clip.id, view.clip.version, r),
    onSuccess: () => done(t("editor.saved")),
    onError: (err) => {
      if (err instanceof ApiError && err.code === "CLIP_VERSION_CONFLICT")
        toast.error(errorText(err, locale), {
          action: { label: t("editor.reload"), onClick: reload },
        })
      else toast.error(errorText(err, locale))
    },
  })
  const saved = useRef(false)
  useBlocker({
    shouldBlockFn: () =>
      dirty && !saved.current && !window.confirm(t("editor.leave")),
    enableBeforeUnload: () => dirty && !saved.current,
  })

  const change = (next: Segment[]) => {
    if (next.length && duration(next) >= MIN_CLIP) edit({ segs: next }, "cut")
    else toast.error(t("editor.tooShort"))
  }

  // Shortcuts: Space / K play, J / L back / forward 5 s, Ctrl+Z / Ctrl+Shift+Z (Ctrl+Y) undo / redo.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (el.closest("input, textarea, select, [contenteditable=true]")) return
      const p = preview.current
      const mod = e.metaKey || e.ctrlKey
      const k = e.key.toLowerCase()
      if (mod && (k === "z" || k === "y")) {
        e.preventDefault()
        setHist(k === "y" || e.shiftKey ? redo : undo)
      } else if (mod || e.altKey) return
      else if (
        k === "k" ||
        (k === " " && !el.closest("button, [role=slider]"))
      ) {
        e.preventDefault()
        p?.toggle()
      } else if (k === "j") p?.seek(p.time() - 5000)
      else if (k === "l") p?.seek(p.time() + 5000)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  // Caption text the user changed, by source time, to show in the transcript.
  const fixes = useMemo(() => {
    const m = new Map<number, Fix>()
    base.captions.words.forEach((w, i) =>
      m.set(toSource(base.segments, w.t0_ms), {
        i,
        text: w.text !== loaded.captions.words[i]?.text ? w.text : null,
        emphasis: !!w.emphasis,
      })
    )
    return m
  }, [base, loaded])

  return (
    <div className="grid gap-5">
      <header className="flex flex-wrap items-end gap-3">
        <div className="min-w-0 flex-[1_1_320px]">
          <Link
            to="/app/runs/$id"
            params={{ id: view.runId }}
            className="text-sm text-text-muted"
          >
            ← {t("editor.backToClips")}
          </Link>
          <h1 className="truncate font-heading text-3xl font-bold tracking-tight">
            {loaded.meta.title || t("clip.untitled", { n: view.clip.rank })}
          </h1>
          <p className="mt-1 text-sm text-text-muted">
            {t("editor.subtitle", { n: view.clip.rank, v: view.clip.version })}
          </p>
        </div>
        {dirty && (
          <span className="nc-tag nc-tag--run">{t("editor.unsaved")}</span>
        )}
        <div className="flex gap-1">
          <button
            type="button"
            className="nc-pill size-11 p-0"
            aria-label={t("editor.undo")}
            title={t("editor.undo")}
            disabled={!hist.past.length}
            onClick={() => setHist(undo)}
          >
            <Undo2Icon className="mx-auto size-[18px]" />
          </button>
          <button
            type="button"
            className="nc-pill size-11 p-0"
            aria-label={t("editor.redo")}
            title={t("editor.redo")}
            disabled={!hist.future.length}
            onClick={() => setHist(redo)}
          >
            <Redo2Icon className="mx-auto size-[18px]" />
          </button>
        </div>
        <button
          type="button"
          className="nc-pill"
          disabled={!dirty || save.isPending}
          onClick={() => edit(opened)}
        >
          {t("editor.discard")}
        </button>
        <button
          type="button"
          className="inline-flex h-11 items-center rounded-full bg-mint px-5 text-sm font-semibold text-on-mint disabled:opacity-50"
          disabled={!dirty || save.isPending || dur > limit}
          onClick={() => save.mutate(recipe)}
        >
          {t("editor.save")}
        </button>
      </header>

      <div className="flex flex-wrap gap-5">
        <section
          className="grid min-w-[280px] flex-[0_1_380px] content-start gap-4"
          aria-label={t("editor.preview")}
        >
          {viewing && (
            <div className="flex flex-wrap items-center gap-3 rounded-thumb bg-lilac-tint px-4 py-3 text-sm text-lilac-text">
              <span className="flex-1">
                {t("editor.hist.viewing", { v: viewing.version })}
              </span>
              <button
                type="button"
                className="nc-pill h-9 text-[13px]"
                onClick={() => setViewing(null)}
              >
                {t("editor.hist.back")}
              </button>
            </div>
          )}
          <Preview
            ref={preview}
            recipe={viewing?.recipe ?? recipe}
            proxyUrl={view.proxyUrl}
            fresh={viewing ? NONE : fresh}
            onTime={setNow}
          />
          <p className="text-xs text-text-muted">{t("editor.shortcuts")}</p>
          <div className="flex flex-wrap gap-6 rounded-panel bg-surface px-5 py-4">
            <Stat
              label={t("editor.duration")}
              value={fmtDuration(dur)}
              bad={dur > limit}
            />
            <Stat label={t("editor.parts")} value={String(segs.length)} />
            {limit < Infinity && (
              <Stat
                label={t("editor.limit", { preset: loaded.outputs[0].preset })}
                value={fmtDuration(limit)}
              />
            )}
          </div>
        </section>

        <section className="grid min-w-0 flex-[1_1_520px] content-start gap-4">
          <div role="tablist" className="flex flex-wrap gap-2">
            {TABS.map((k) => (
              <button
                key={k}
                type="button"
                role="tab"
                aria-selected={tab === k}
                aria-pressed={tab === k}
                className="nc-pill"
                onClick={() => setTab(k)}
              >
                {t(`editor.tab.${k}`)}
              </button>
            ))}
          </div>
          {tab === "position" && (
            <PositionPanel
              base={base}
              loaded={loaded}
              recipe={recipe}
              segs={segs}
              now={now}
              facesUrl={view.facesUrl}
              video={() => preview.current?.video() ?? null}
              splits={splits}
              onSplit={(at) =>
                edit({ splits: [...splits, at].sort((a, b) => a - b) })
              }
              onChange={(b) => edit({ base: b }, "position")}
            />
          )}
          {tab === "caption" && (
            <CaptionPanel
              base={base}
              segs={segs}
              now={now}
              sel={word}
              onSelect={setWord}
              onSeek={(c) => preview.current?.seek(c)}
              onChange={(b) => edit({ base: b }, "caption")}
            />
          )}
          {tab === "title" && (
            <TitlePanel
              base={base}
              aiTitle={loaded.meta.title}
              onChange={(b) => edit({ base: b }, "title")}
            />
          )}
          {tab === "history" && (
            <HistoryPanel
              runId={view.runId}
              clipId={view.clip.id}
              active={view.clip.version}
              dirty={dirty}
              viewing={viewing?.version ?? null}
              onView={setViewing}
              onRestored={(v) => done(t("editor.hist.restored", { v }))}
            />
          )}
          <div hidden={tab !== "cut"} className="rounded-card bg-surface p-5">
            <div className="mb-2 flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 className="font-semibold">{t("editor.transcript")}</h2>
              <p className="text-sm text-text-muted">
                {t("editor.transcriptHelp")}
              </p>
            </div>
            {transcript.data ? (
              <Transcript
                paragraphs={transcript.data}
                segs={segs}
                loaded={loaded.segments}
                now={toSource(segs, now)}
                fixes={fixes}
                onPick={(i) => {
                  setWord(i)
                  setTab("caption")
                }}
                onSeek={(s) => {
                  const c = toClip(segs, s)
                  if (c != null) preview.current?.seek(c)
                }}
                onChange={change}
              />
            ) : (
              <p className="text-sm text-text-muted">
                {transcript.error
                  ? t("editor.noTranscript")
                  : t("common.loading")}
              </p>
            )}
            {(fresh.length > 0 || view.refit) && !view.refitWorkers && (
              <p className="mt-4 rounded-thumb bg-coral-tint px-4 py-3 text-sm text-coral-text">
                {t("editor.noRefitWorker")}
              </p>
            )}
            {fresh.length > 0 && (
              <p className="mt-4 rounded-thumb bg-lilac-tint px-4 py-3 text-sm text-lilac-text">
                {t("editor.refitNote")}
              </p>
            )}
            {view.refit && !dirty && (
              <p className="mt-4 rounded-thumb bg-lilac-tint px-4 py-3 text-sm text-lilac-text">
                {t("editor.refitPending")}
              </p>
            )}
          </div>
        </section>

        <section
          className="min-w-0 flex-[1_1_100%] rounded-card bg-surface p-5"
          aria-label={t("editor.timeline")}
        >
          <Timeline
            recipe={recipe}
            loaded={loaded.segments}
            splits={splits.map((x) => toSource(loaded.segments, x))}
            now={now}
            onSeek={(c) => preview.current?.seek(c)}
            onChange={change}
          />
        </section>
      </div>
    </div>
  )
}

function Stat({
  label,
  value,
  bad,
}: {
  label: string
  value: string
  bad?: boolean
}) {
  return (
    <div>
      <div className="nc-label">{label}</div>
      <div
        className={`font-heading text-2xl font-bold ${bad ? "text-coral-text" : ""}`}
      >
        {value}
      </div>
    </div>
  )
}

type WordState = "in" | "new" | "cut" | "out"

/**
 * The run's transcript around the clip. Words in the clip read normally, cut
 * words are struck through, words outside are faint. [ and ] move the clip's
 * start and end; dragging over words selects them for Delete / Restore.
 */
function Transcript({
  paragraphs,
  segs,
  loaded,
  now,
  fixes,
  onPick,
  onSeek,
  onChange,
}: {
  paragraphs: SourceWord[][]
  segs: Segment[]
  loaded: Segment[]
  now: number
  /** Caption words of the opened version by source start: their (maybe fixed) text. */
  fixes: Map<number, Fix>
  /** Double click on a word: edit its caption. */
  onPick: (captionIndex: number) => void
  onSeek: (sourceMs: number) => void
  onChange: (s: Segment[]) => void
}) {
  const t = useT()
  const [sel, setSel] = useState<[number, number] | null>(null)
  const box = useRef<HTMLDivElement>(null)
  // Open at the clip, not at the context before it.
  useEffect(() => {
    const el = box.current?.querySelector<HTMLElement>("[role=slider]")
    if (box.current && el) box.current.scrollTop = el.offsetTop - 60
  }, [])
  const drag = useRef<{
    kind: "sel" | "start" | "end"
    from: number
    moved: boolean
  } | null>(null)
  const first = segs[0].start_ms
  const last = segs[segs.length - 1].end_ms
  // About half a minute of context on each side.
  const words = useMemo(() => {
    const lo = Math.min(first, loaded[0].start_ms) - 30_000
    const hi = Math.max(last, loaded[loaded.length - 1].end_ms) + 30_000
    return paragraphs.flatMap((p, pi) =>
      p
        .filter((w) => w.t1_ms > lo && w.t0_ms < hi)
        .map((w) => ({ ...w, p: pi }))
    )
  }, [paragraphs, first, last, loaded])
  const state = (w: SourceWord): WordState => {
    const mid = (w.t0_ms + w.t1_ms) / 2
    if (toClip(segs, mid) != null)
      return toClip(loaded, mid) == null ? "new" : "in"
    return mid > first && mid < last ? "cut" : "out"
  }
  const states = words.map(state)
  const firstIn = states.findIndex((s) => s === "in" || s === "new")
  const lastIn =
    states.length -
    1 -
    [...states].reverse().findIndex((s) => s === "in" || s === "new")
  const range = (a: number, b: number): [number, number] => {
    const [i, j] = a <= b ? [a, b] : [b, a]
    // A cut runs to the next word, so the pause after the last word goes too.
    return [words[i].t0_ms, words[j + 1]?.t0_ms ?? words[j].t1_ms]
  }
  const indexAt = (x: number, y: number) => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-i]")
    return el ? Number(el.dataset.i) : null
  }
  const moveEdge = (kind: "start" | "end", i: number) =>
    onChange(
      setEdge(
        segs,
        kind,
        kind === "start" ? words[i].t0_ms : words[i].t1_ms,
        MIN_CLIP
      )
    )
  const cut = () => {
    if (!sel) return
    onChange(subtract(segs, ...range(...sel)))
    setSel(null)
  }
  const restore = () => {
    if (!sel) return
    onChange(add(segs, ...range(...sel)))
    setSel(null)
  }
  const edge = (kind: "start" | "end") => (
    <button
      type="button"
      key={kind}
      role="slider"
      aria-label={t(kind === "start" ? "editor.start" : "editor.end")}
      aria-valuetext={fmtDuration(kind === "start" ? first : last)}
      className="mx-1 inline-flex h-6 w-3.5 cursor-ew-resize touch-none items-center justify-center rounded-[5px] bg-mint align-[-5px] font-heading text-xs font-bold text-on-mint"
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { kind, from: -1, moved: false }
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
  return (
    <div
      ref={box}
      className="relative max-h-[420px] overflow-auto pr-1 text-base leading-[2.05] select-none"
      tabIndex={0}
      aria-label={t("editor.transcript")}
      onKeyDown={(e) => {
        if (e.key === "Delete" || e.key === "Backspace") cut()
        if (e.key === "Escape") setSel(null)
      }}
      onPointerMove={(e) => {
        const d = drag.current
        if (!d) return
        const i = indexAt(e.clientX, e.clientY)
        if (i == null) return
        d.moved = true
        if (d.kind === "sel") setSel([d.from, i])
        else moveEdge(d.kind, i)
      }}
      onPointerUp={(e) => {
        const d = drag.current
        drag.current = null
        if (d?.kind === "sel" && !d.moved) {
          const w = words[d.from]
          if (!e.shiftKey) onSeek(w.t0_ms + 1)
        }
      }}
    >
      {words.map((w, i) => {
        const s = states[i]
        const picked = sel && i >= Math.min(...sel) && i <= Math.max(...sel)
        const fix = s === "in" ? fixes.get(w.t0_ms) : undefined
        const playing =
          now >= w.t0_ms && now < w.t1_ms && (s === "in" || s === "new")
        return (
          <span key={i}>
            {i > 0 && w.p !== words[i - 1].p && <br />}
            {i === firstIn && edge("start")}
            <span
              data-i={i}
              title={fix?.text ? w.text : undefined}
              onDoubleClick={() => fix && onPick(fix.i)}
              className={`cursor-pointer rounded-[5px] px-px ${cls[s]} ${fix?.text ? "underline decoration-mint-graphic decoration-dotted decoration-2 underline-offset-4" : ""} ${fix?.emphasis ? "font-bold" : ""} ${picked ? "bg-ink text-on-ink" : playing ? "bg-mint-tint text-mint-text" : "hover:bg-surface-2"}`}
              onPointerDown={(e) => {
                drag.current = {
                  kind: "sel",
                  from: e.shiftKey && sel ? sel[0] : i,
                  moved: false,
                }
                setSel([e.shiftKey && sel ? sel[0] : i, i])
              }}
            >
              {fix?.text ?? w.text}
            </span>{" "}
            {i === lastIn && edge("end")}
          </span>
        )
      })}
      <div className="sticky bottom-0 mt-3 flex flex-wrap gap-2 bg-surface pt-2">
        <button
          type="button"
          className="nc-pill h-9 text-[13px]"
          disabled={!sel}
          onClick={cut}
        >
          {t("editor.cut")}
        </button>
        <button
          type="button"
          className="nc-pill h-9 text-[13px]"
          disabled={!sel}
          onClick={restore}
        >
          {t("editor.restore")}
        </button>
      </div>
    </div>
  )
}

/** Source-time strip around the clip: segments with draggable outer edges, and the layout below. */
function Timeline({
  recipe,
  loaded,
  splits,
  now,
  onSeek,
  onChange,
}: {
  recipe: ClipRecipe
  loaded: Segment[]
  /** Split points in source time. */
  splits: number[]
  now: number
  onSeek: (clipMs: number) => void
  onChange: (s: Segment[]) => void
}) {
  const t = useT()
  const segs = recipe.segments
  const lane = useRef<HTMLDivElement>(null)
  const drag = useRef<"start" | "end" | null>(null)
  const pad = 10_000
  const lo = Math.max(0, Math.min(segs[0].start_ms, loaded[0].start_ms) - pad)
  const hi = Math.min(
    recipe.source.duration_ms,
    Math.max(segs[segs.length - 1].end_ms, loaded[loaded.length - 1].end_ms) +
      pad
  )
  const pct = (s: number) => `${((s - lo) / (hi - lo)) * 100}%`
  const at = (x: number) => {
    const r = lane.current!.getBoundingClientRect()
    return Math.round(lo + ((x - r.left) / r.width) * (hi - lo))
  }
  // Parts of each segment that the loaded version did not cover.
  const fresh = segs.flatMap((s) =>
    loaded.reduce<Segment[]>(
      (rest, o) => subtract(rest, o.start_ms, o.end_ms),
      [s]
    )
  )
  const clipStart = (i: number) => duration(segs.slice(0, i))
  const ticks = Array.from({ length: 6 }, (_, i) => lo + ((hi - lo) * i) / 5)
  const label: Record<string, string> = {
    crop_follow: t("layout.speaker"),
    stack: t("layout.stack"),
    full_blur: t("layout.full"),
    screen_facecam: t("editor.layout.screen"),
  }
  return (
    <div className="grid gap-3">
      <div className="flex items-center gap-3">
        <span className="nc-label w-24 flex-none">{t("editor.cuts")}</span>
        <div className="flex-1">
          <div
            ref={lane}
            className="relative h-11 touch-none overflow-hidden rounded-[12px] bg-surface-2"
            onPointerMove={(e) => {
              if (drag.current)
                onChange(setEdge(segs, drag.current, at(e.clientX), MIN_CLIP))
            }}
            onPointerUp={() => (drag.current = null)}
            onClick={(e) => {
              const c = toClip(segs, at(e.clientX))
              if (c != null) onSeek(c)
            }}
          >
            {segs.map((s, i) => (
              <div
                key={`${s.start_ms}-${i}`}
                className="absolute inset-y-0 flex items-center justify-center rounded-[10px] border-2 border-mint-graphic bg-mint-tint text-xs font-semibold text-mint-text"
                style={{
                  left: pct(s.start_ms),
                  width: `calc(${pct(s.end_ms)} - ${pct(s.start_ms)})`,
                }}
              >
                <span className="truncate px-3">
                  {fmtDuration(clipStart(i))}–{fmtDuration(clipStart(i + 1))}
                </span>
              </div>
            ))}
            {fresh.map((s) => (
              <div
                key={`f${s.start_ms}`}
                className="pointer-events-none absolute inset-y-0 rounded-[10px] border-2 border-dashed border-mint-graphic bg-[image:var(--nc-hatch)]"
                style={{
                  left: pct(s.start_ms),
                  width: `calc(${pct(s.end_ms)} - ${pct(s.start_ms)})`,
                }}
              />
            ))}
            {(["start", "end"] as const).map((k) => (
              <span
                key={k}
                role="presentation"
                className="absolute inset-y-1.5 w-1.5 -translate-x-1/2 cursor-ew-resize rounded-[3px] bg-mint-graphic"
                style={{
                  left: pct(
                    k === "start"
                      ? segs[0].start_ms
                      : segs[segs.length - 1].end_ms
                  ),
                }}
                onPointerDown={(e) => {
                  e.stopPropagation()
                  lane.current?.setPointerCapture(e.pointerId)
                  drag.current = k
                }}
              />
            ))}
            <div
              className="pointer-events-none absolute -inset-y-1 w-0.5 bg-text"
              style={{ left: pct(toSource(segs, now)) }}
            />
          </div>
          <div className="mt-1.5 flex justify-between font-heading text-[11.5px] text-text-faint">
            {ticks.map((s) => (
              <span key={s}>{fmtDuration(s)}</span>
            ))}
          </div>
        </div>
      </div>
      <div className="flex items-center gap-3">
        <span className="nc-label w-24 flex-none">{t("editor.layout")}</span>
        <div className="relative h-9 flex-1 overflow-hidden rounded-[12px] bg-surface-2">
          {(recipe.layout ?? []).map((l, i) => {
            const a = toSource(segs, l.from_ms)
            const b = toSource(segs, l.to_ms - 1) + 1
            return (
              <div
                key={i}
                title={label[l.type]}
                className={`absolute inset-y-1.5 flex items-center overflow-hidden rounded-full px-3 text-xs font-semibold whitespace-nowrap ${l.type === "crop_follow" ? "bg-mint-tint text-mint-text" : "bg-lilac-tint text-lilac-text"}`}
                style={{ left: pct(a), width: `calc(${pct(b)} - ${pct(a)})` }}
              >
                {label[l.type]}
              </div>
            )
          })}
          {splits.map((x) => (
            <div
              key={x}
              title={t("editor.pos.split")}
              className="pointer-events-none absolute inset-y-0 w-0.5 bg-text"
              style={{ left: pct(x) }}
            />
          ))}
        </div>
      </div>
      <p className="text-xs text-text-muted">{t("editor.timelineHelp")}</p>
    </div>
  )
}
