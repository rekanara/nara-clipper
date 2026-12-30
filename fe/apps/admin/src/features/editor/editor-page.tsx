// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// The clip editor (plan M13): words on the left, the video in the middle, what
// is picked on the right, time at the bottom. Edits save themselves as a draft;
// Render turns the draft into the clip's next version.

import { useEffect, useMemo, useRef, useState } from "react"
import { Link, useBlocker } from "@tanstack/react-router"
import { useMutation, useQuery } from "@tanstack/react-query"
import { toast } from "sonner"
import {
  CheckIcon,
  ChevronLeftIcon,
  CropIcon,
  HistoryIcon,
  ImageIcon,
  QuoteIcon,
  Redo2Icon,
  ScissorsIcon,
  SubtitlesIcon,
  TypeIcon,
  Undo2Icon,
} from "lucide-react"
import type { ClipVersion, EditorView, Segment } from "@app/contracts"
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from "@app/ui/components/sheet"
import { ThemeToggle } from "@/components/theme-toggle"
import { runsApi } from "@/features/clipper/api"
import { renderText } from "@/features/clipper/status"
import { useRunStream } from "@/features/clipper/run-stream"
import {
  useWatermarks,
  WatermarkFields,
} from "@/features/clipper/watermark-fields"
import { saveUrl } from "@/lib/download"
import { errorText, fmtDuration, useLocale, useT } from "@/i18n"
import { editorApi, fetchSignals, fetchTranscript } from "./api"
import { partAt, setFocus, setWatermark, titleOf, watermarkOf } from "./edits"
import {
  duration,
  HOOK_MIN,
  hookParts,
  newParts,
  nearestClip,
  remap,
  sameSegs,
  toClip,
  toSource,
  withHook,
} from "./model"
import { push, redo, start, undo, type Draft } from "./history"
import {
  CaptionPanel,
  HistoryPanel,
  HookPanel,
  PositionPanel,
  TightenPanel,
  TitlePanel,
} from "./panels"
import { Preview, type PreviewHandle, type Selected } from "./preview"
import { Timeline } from "./timeline"
import { bridge, find, isCut } from "./tighten"
import { Transcript } from "./transcript"
import { useDraft } from "./use-draft"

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
const HOOK_MAX = 10_000
const NONE: [number, number][] = []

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
    // The editor owns its state from here on; it is loaded again only when asked.
    gcTime: 0,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  if (!view.data)
    return (
      <div className="grid min-h-dvh place-content-center justify-items-center gap-4 bg-canvas p-6 text-text-muted">
        <p>
          {view.isLoading
            ? t("common.loading")
            : view.error
              ? errorText(view.error)
              : t("run.notFound")}
        </p>
        {!view.isLoading && (
          <Link
            to="/app/runs/$id"
            params={{ id: runId }}
            className="nc-pill inline-flex items-center"
          >
            {t("editor.backToClips")}
          </Link>
        )}
      </div>
    )
  return (
    <Editor
      key={view.dataUpdatedAt}
      view={view.data}
      reload={() => void view.refetch()}
    />
  )
}

/** The editor's first state: the draft when there is one, else the active version. */
function opened({ draft, recipe }: EditorView): Draft {
  if (!draft)
    return { base: recipe, segs: recipe.segments, splits: [], orig: recipe }
  return {
    // The draft's base is stored without the hook, which may lie in a part only the draft has.
    base: { ...draft.base, hook: draft.recipe.hook },
    segs: draft.recipe.segments,
    splits: [],
    orig: sameSegs(draft.base.segments, recipe.segments) ? recipe : draft.base,
  }
}

function useImages() {
  const list = useWatermarks().data
  const [images, setImages] = useState<Record<string, HTMLImageElement>>({})
  useEffect(() => {
    for (const w of list ?? []) {
      const im = new Image()
      im.onload = () => setImages((all) => ({ ...all, [w.id]: im }))
      im.src = w.url
    }
  }, [list])
  return images
}

function Editor({ view, reload }: { view: EditorView; reload: () => void }) {
  const t = useT()
  const locale = useLocale()
  const [hist, setHist] = useState(() => start(opened(view)))
  const { base, segs, splits, orig } = hist.now
  const edit = (patch: Partial<Draft>, tag?: string) =>
    setHist((h) => push(h, { ...h.now, ...patch }, tag))
  const [at, setAt] = useState(0) // time in the video, the hook included
  const [selected, setSelected] = useState<Selected>(null)
  const [viewing, setViewing] = useState<ClipVersion | null>(null)
  const [versions, setVersions] = useState(false)
  const preview = useRef<PreviewHandle>(null)
  const images = useImages()
  const recipe = useMemo(() => remap(base, segs), [base, segs])
  const played = useMemo(() => withHook(recipe), [recipe])
  const fresh = useMemo(
    () => newParts(base.segments, played.segments),
    [base, played]
  )
  const dur = duration(played.segments)
  const lead = dur - duration(segs)
  /** Clip time of a moment in the video; in the hook, that of the sentence it plays. */
  const clipTime = (v: number) =>
    v < lead ? (toClip(segs, toSource(played.segments, v)) ?? 0) : v - lead
  const now = clipTime(at)
  const seek = (clipMs: number) => preview.current?.seek(lead + clipMs)
  const { preset } = base.outputs[0]
  const limit = PRESET_MAX[preset] ?? Infinity
  const transcript = useQuery({
    queryKey: ["transcript", view.transcriptUrl.split("?")[0]],
    queryFn: () => fetchTranscript(view.transcriptUrl),
    staleTime: Infinity,
  })
  const signals = useQuery({
    queryKey: ["signals", view.signalsUrl.split("?")[0]],
    queryFn: () => fetchSignals(view.signalsUrl),
    staleTime: Infinity,
  })
  const words = useMemo(() => transcript.data?.flat() ?? [], [transcript.data])
  const cuts = useMemo(
    () => (signals.data ? find(words, signals.data, bridge(segs, words)) : []),
    [words, signals.data, segs]
  )
  const loose = cuts.filter((c) => c.kind !== "sound" && !isCut(segs, c)).length

  const draft = useDraft(view, (err) =>
    toast.error(errorText(err, locale), {
      duration: Infinity,
      action: { label: t("editor.reload"), onClick: reload },
    })
  )
  const kept = useRef(hist.now)
  useEffect(() => {
    if (kept.current === hist.now) return
    kept.current = hist.now
    draft.save({ recipe, base: { ...base, hook: null } })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hist.now])
  useBlocker({
    shouldBlockFn: async () =>
      !(await draft.flush()) && !window.confirm(t("editor.leave")),
    enableBeforeUnload: draft.pending,
  })

  // The clip as the server has it: the live one, unless it is older than our render.
  const run = useRunStream(view.runId).data
  const [last, setLast] = useState(view.clip)
  const live = run?.clips.find((c) => c.id === last.id)
  const clip = live && live.version >= draft.version ? live : last
  const rendering = clip.status === "PENDING" || clip.status === "RENDERING"
  // New parts have no camera or captions until a worker has filled them in.
  const [filling, setFilling] = useState(view.refit)
  const locked = filling && rendering
  const filled = useRef(false)
  useEffect(() => {
    if (!filling || rendering || filled.current) return
    if (view.refit && view.clip.status === "FAILED" && clip === view.clip)
      return
    filled.current = true
    if (clip.status === "READY" || !view.refit) reload()
  }, [filling, rendering, clip, view, reload])

  const render = useMutation({
    mutationFn: async () => {
      if (!draft.hasDraft)
        return { clip: await runsApi.retryClip(clip.id), drafted: false }
      if (!(await draft.flush())) throw new Error(t("editor.save.error"))
      return {
        clip: await editorApi.render(view.runId, clip.id, draft.version),
        drafted: true,
      }
    },
    onSuccess: ({ clip: c, drafted }) => {
      filled.current = false
      if (drafted && fresh.length) setFilling(true)
      setLast(c)
      if (drafted) draft.rendered(c.version)
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })

  const changeSegs = (next: Segment[], tag?: string) => {
    if (next.length && duration(next) >= MIN_CLIP) {
      if (lead && !hookParts(base.hook, next).length)
        toast.info(t("editor.hook.dropped"))
      edit({ segs: next }, tag ?? "cut")
    }
    // A drag just stops there; a click needs an answer.
    else if (!tag) toast.error(t("editor.tooShort"))
  }
  const setHook = (h: { start_ms: number; end_ms: number } | null) => {
    const len = h ? duration(hookParts(h, segs)) : HOOK_MIN
    if (len < HOOK_MIN || len > HOOK_MAX)
      return void toast.error(t("editor.hook.length"))
    edit({
      base: { ...base, hook: h && { start_ms: h.start_ms, end_ms: h.end_ms } },
    })
    if (h) select("hook")
    preview.current?.seek(0)
  }
  const select = (s: Selected) => {
    setSelected(s)
    const end = titleOf(recipe)?.to_ms
    if (s === "title" && end != null && at >= end) preview.current?.seek(0)
  }
  const restore = (v: ClipVersion) => {
    if (!v.recipe) return
    edit({
      base: v.recipe,
      segs: v.recipe.segments,
      splits: [],
      orig: v.recipe,
    })
    setViewing(null)
    setVersions(false)
    toast.success(t("editor.hist.restored", { v: v.version }))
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
        if (!locked) setHist(k === "y" || e.shiftKey ? redo : undo)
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
  }, [locked])

  const icon =
    "inline-flex size-10 flex-none items-center justify-center rounded-full hover:bg-surface-2 disabled:opacity-35"
  const go =
    "inline-flex h-10 flex-none items-center rounded-full bg-mint px-5 text-sm font-semibold text-on-mint tabular-nums disabled:opacity-60"
  const viewed = useMemo(
    () => viewing?.recipe && withHook(viewing.recipe),
    [viewing]
  )
  const readOnly = !!viewing || locked || render.isPending
  const mark = watermarkOf(base)
  const pane = "min-h-0 overflow-auto rounded-card bg-surface p-4"
  return (
    <div className="grid h-dvh min-h-[640px] grid-rows-[auto_minmax(0,1fr)_auto] bg-canvas text-text max-[1000px]:h-auto max-[1000px]:grid-rows-none">
      <header className="flex flex-wrap items-center gap-2 px-4 py-2.5">
        <Link
          to="/app/runs/$id"
          params={{ id: view.runId }}
          className={icon}
          aria-label={t("editor.backToClips")}
          title={t("editor.backToClips")}
        >
          <ChevronLeftIcon className="size-5" />
        </Link>
        <h1 className="min-w-28 flex-[0_1_360px]">
          <input
            className="h-9 w-full truncate rounded-[10px] bg-transparent px-2.5 font-semibold hover:bg-surface-2"
            aria-label={t("editor.name")}
            maxLength={120}
            disabled={readOnly}
            placeholder={t("clip.untitled", { n: clip.rank })}
            value={base.meta.title}
            onChange={(e) =>
              edit(
                {
                  base: {
                    ...base,
                    meta: { ...base.meta, title: e.target.value },
                  },
                },
                "name"
              )
            }
          />
        </h1>
        <span
          className="flex items-center gap-1.5 text-[13px] text-text-muted"
          aria-live="polite"
        >
          {draft.state === "error" ? (
            <button
              type="button"
              className="font-medium text-coral-text underline underline-offset-4"
              onClick={() => void draft.flush()}
            >
              {t("editor.save.error")}
            </button>
          ) : draft.state === "saving" ? (
            t("editor.save.saving")
          ) : (
            <>
              <CheckIcon className="size-[15px]" />
              {t(
                draft.hasDraft
                  ? "editor.save.draft"
                  : clip.status === "READY"
                    ? "editor.save.rendered"
                    : "editor.save.saved"
              )}
            </>
          )}
        </span>
        <span className="flex-1" />
        {dur > limit && (
          <span className="text-[13px] font-medium text-coral-text">
            {t("editor.tooLong", { preset, max: fmtDuration(limit) })}
          </span>
        )}
        <button
          type="button"
          className={icon}
          aria-label={t("editor.undo")}
          title={t("editor.undo")}
          disabled={!hist.past.length || readOnly}
          onClick={() => setHist(undo)}
        >
          <Undo2Icon className="size-[18px]" />
        </button>
        <button
          type="button"
          className={icon}
          aria-label={t("editor.redo")}
          title={t("editor.redo")}
          disabled={!hist.future.length || readOnly}
          onClick={() => setHist(redo)}
        >
          <Redo2Icon className="size-[18px]" />
        </button>
        <Sheet open={versions} onOpenChange={setVersions}>
          <SheetTrigger asChild>
            <button
              type="button"
              className={icon}
              aria-label={t("editor.hist.title")}
              title={t("editor.hist.title")}
              disabled={locked}
            >
              <HistoryIcon className="size-[18px]" />
            </button>
          </SheetTrigger>
          <SheetContent
            className="gap-0 overflow-auto p-5 text-sm"
            aria-describedby={undefined}
          >
            <SheetTitle className="sr-only">
              {t("editor.hist.title")}
            </SheetTitle>
            <HistoryPanel
              runId={view.runId}
              clipId={clip.id}
              active={draft.version}
              onView={(v) => {
                setViewing(v)
                setVersions(false)
              }}
              onRestore={restore}
            />
          </SheetContent>
        </Sheet>
        <ThemeToggle />
        {!draft.hasDraft && clip.status === "READY" && clip.videoUrl ? (
          <button
            type="button"
            className={go}
            onClick={() => saveUrl(clip.videoUrl!)}
          >
            {t("clip.download")}
          </button>
        ) : !draft.hasDraft && rendering ? (
          <button type="button" className={go} disabled>
            {renderText(t, clip)}
          </button>
        ) : (
          <button
            type="button"
            className={go}
            disabled={readOnly || render.isPending || dur > limit}
            onClick={() => render.mutate()}
          >
            {t("clip.render")}
          </button>
        )}
      </header>

      <main className="grid min-h-0 grid-cols-[minmax(250px,340px)_minmax(260px,1fr)_minmax(260px,310px)] gap-3 px-4 max-[1000px]:grid-cols-1">
        <section
          className={`${pane} flex flex-col max-[1000px]:max-h-[50vh]`}
          aria-label={t("editor.transcript")}
          inert={readOnly}
        >
          <div className="flex items-center justify-between gap-2">
            <h2 className="font-semibold">{t("editor.transcript")}</h2>
            <button
              type="button"
              className="nc-pill flex h-9 items-center gap-2 text-[13px]"
              aria-pressed={selected === "tighten"}
              onClick={() => select("tighten")}
            >
              <ScissorsIcon className="size-[15px]" />
              {t("editor.tighten.title")}
              {loose > 0 && ` (${loose})`}
            </button>
          </div>
          <p className="mt-1 mb-2 text-[13px] text-text-muted">
            {t("editor.transcriptHelp")}
          </p>
          {transcript.data ? (
            <Transcript
              paragraphs={transcript.data}
              base={base}
              segs={segs}
              now={toSource(segs, now)}
              minClip={MIN_CLIP}
              cuts={cuts}
              onHook={setHook}
              onSeek={(s) => seek(nearestClip(segs, s))}
              onSegs={changeSegs}
              onBase={(b) => edit({ base: b })}
            />
          ) : (
            <p className="text-sm text-text-muted">
              {transcript.error
                ? t("editor.noTranscript")
                : t("common.loading")}
            </p>
          )}
        </section>

        <section
          className="flex min-h-0 flex-col gap-2.5 max-[1000px]:order-first max-[1000px]:h-[72vh]"
          aria-label={t("editor.preview")}
        >
          {locked && (
            <p className="rounded-[14px] bg-lilac-tint px-4 py-2.5 text-[13px] text-lilac-text">
              {t("editor.refitPending")}
            </p>
          )}
          {viewing && (
            <div className="flex flex-wrap items-center gap-2 rounded-[14px] bg-lilac-tint px-4 py-2.5 text-[13px] text-lilac-text">
              <span className="flex-1">
                {t("editor.hist.viewing", { v: viewing.version })}
              </span>
              <button
                type="button"
                className="nc-pill h-9 text-[13px]"
                disabled={viewing.refit}
                onClick={() => restore(viewing)}
              >
                {t("editor.hist.restore")}
              </button>
              <button
                type="button"
                className="nc-pill h-9 text-[13px]"
                onClick={() => setViewing(null)}
              >
                {t("editor.hist.back")}
              </button>
            </div>
          )}
          <div className="min-h-0 flex-1">
            <Preview
              ref={preview}
              recipe={viewed ?? played}
              proxyUrl={view.proxyUrl}
              fresh={viewing ? NONE : fresh}
              onTime={setAt}
              images={images}
              selected={readOnly ? null : selected}
              onSelect={select}
              onAnchor={
                readOnly || !mark
                  ? undefined
                  : (anchor) =>
                      edit(
                        { base: setWatermark(base, { ...mark, anchor }) },
                        "watermark"
                      )
              }
              onFocus={
                readOnly
                  ? undefined
                  : (v, cx, cy) => {
                      const part = partAt(base, segs, clipTime(v), splits)
                      if (part)
                        edit({ base: setFocus(base, part, cx, cy) }, "position")
                    }
              }
            />
          </div>
        </section>

        <aside
          className={`${pane} flex flex-col gap-4`}
          aria-label={t("editor.inspector")}
          inert={readOnly}
        >
          {selected === "watermark" && (
            <div className="grid gap-3">
              <h2 className="font-semibold">{t("editor.obj.watermark")}</h2>
              {!view.watermarkWorkers && (
                <p className="rounded-[14px] bg-coral-tint px-3 py-2.5 text-[13px] text-coral-text">
                  {t("wm.noWorker")}
                </p>
              )}
              <WatermarkFields
                value={mark}
                removeLabel={t("wm.removeClip")}
                onChange={(w) =>
                  edit({ base: setWatermark(base, w) }, "watermark")
                }
              />
            </div>
          )}
          {selected === "tighten" && (
            <TightenPanel
              cuts={cuts}
              segs={segs}
              state={
                transcript.error || signals.error
                  ? "error"
                  : signals.data && transcript.data
                    ? "ready"
                    : "loading"
              }
              onSegs={(s) => changeSegs(s)}
              onListen={(s) =>
                preview.current?.play(lead + nearestClip(segs, s))
              }
            />
          )}
          {selected === "hook" && (
            <HookPanel
              hook={lead ? recipe.hook : null}
              suggested={
                clip.hook && hookParts(clip.hook, segs).length
                  ? clip.hook
                  : null
              }
              words={words}
              segs={segs}
              noWorker={!view.hookWorkers}
              onChange={setHook}
              onListen={(s) =>
                preview.current?.play(lead + nearestClip(segs, s))
              }
              onPlay={() => preview.current?.play(0)}
            />
          )}
          {selected === "title" && (
            <TitlePanel
              base={base}
              choices={[
                ...new Set([orig.meta.title, ...(clip.text?.titles ?? [])]),
              ].filter(Boolean)}
              onChange={(b) => edit({ base: b }, "title")}
            />
          )}
          {selected === "caption" && (
            <CaptionPanel
              base={base}
              onChange={(b) => edit({ base: b }, "caption")}
            />
          )}
          {selected === "camera" && (
            <PositionPanel
              base={base}
              loaded={orig}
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
          {selected ? (
            <button
              type="button"
              className="nc-pill flex-none self-start"
              onClick={() => setSelected(null)}
            >
              {t("editor.done")}
            </button>
          ) : (
            <div className="grid gap-2">
              <h2 className="mb-1 font-semibold">{t("editor.add")}</h2>
              {(
                [
                  ["title", TypeIcon],
                  ["hook", QuoteIcon],
                  ["watermark", ImageIcon],
                  ["caption", SubtitlesIcon],
                  ["camera", CropIcon],
                ] as const
              ).map(([k, Icon]) => (
                <button
                  key={k}
                  type="button"
                  className="nc-pill flex h-11 items-center gap-3 text-left"
                  onClick={() => select(k)}
                >
                  <Icon className="size-[18px] text-text-muted" />
                  {t(`editor.obj.${k}`)}
                </button>
              ))}
              <p className="mt-2 text-[13px] text-text-muted">
                {t("editor.addHelp")}
              </p>
            </div>
          )}
          {fresh.length > 0 && (
            <p className="rounded-[14px] bg-lilac-tint px-3 py-2.5 text-[13px] text-lilac-text">
              {t("editor.refitNote")}
            </p>
          )}
          {(fresh.length > 0 || view.refit) && !view.refitWorkers && (
            <p className="rounded-[14px] bg-coral-tint px-3 py-2.5 text-[13px] text-coral-text">
              {t("editor.noRefitWorker")}
            </p>
          )}
        </aside>
      </main>

      <footer className="px-4 pt-3 pb-4" inert={readOnly}>
        <Timeline
          recipe={recipe}
          base={base}
          splits={splits.map((x) => toSource(base.segments, x))}
          now={now}
          proxyUrl={view.proxyUrl}
          selected={selected}
          onSelect={select}
          onSeek={seek}
          onSegs={changeSegs}
        />
      </footer>
    </div>
  )
}
