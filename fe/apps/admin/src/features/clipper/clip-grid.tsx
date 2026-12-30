// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// The clips of a run (plan M13): cards that play on hover, a viewer, and
// actions on several clips at once.

import { useRef, useState, type Ref } from "react"
import { Link } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { CheckIcon, DownloadIcon, PencilIcon, XIcon } from "lucide-react"
import type { ClipView, ClipWatermark, RunView } from "@app/contracts"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@app/ui/components/dialog"
import { ConfirmAction } from "@/components/confirm-action"
import { editorApi } from "@/features/editor/api"
import { useAuth } from "@/lib/auth-context"
import { saveUrl } from "@/lib/download"
import { errorText, fmtBytes, fmtDuration, useLocale, useT } from "@/i18n"
import { runsApi } from "./api"
import { ClipTextPanel } from "./clip-text"
import { errorCode, renderText, steadyUrl } from "./status"
import { WatermarkFields } from "./watermark-fields"

// Run states the server accepts edits in (jobs/application editable).
const EDITABLE = new Set(["RENDERING", "DONE", "DONE_WITH_WARNINGS", "FAILED"])

const mint =
  "inline-flex h-10 items-center justify-center rounded-full bg-mint px-4 text-sm font-semibold text-on-mint disabled:opacity-60"
const icon =
  "inline-flex size-9 flex-none items-center justify-center rounded-full text-text-muted hover:bg-surface-2 hover:text-text"

const downloadable = (c: ClipView) =>
  c.status === "READY" && !c.hasDraft && !!c.videoUrl

/** Runs one request per clip; every one is tried, the first failure is told. */
function useClipAction(runId: string, fn: (c: ClipView) => Promise<unknown>) {
  const qc = useQueryClient()
  const locale = useLocale()
  return useMutation({
    mutationFn: async (clips: ClipView[]) => {
      const out = await Promise.allSettled(clips.map(fn))
      const bad = out.find((r) => r.status === "rejected")
      if (bad) throw bad.reason
    },
    onError: (err) => toast.error(errorText(err, locale)),
    onSettled: () => qc.invalidateQueries({ queryKey: ["run", runId] }),
  })
}

export const useRenderClips = (runId: string) =>
  useClipAction(runId, (c) =>
    c.hasDraft
      ? editorApi.render(runId, c.id, c.version)
      : runsApi.retryClip(c.id)
  )

export function ClipGrid({ run }: { run: RunView }) {
  const t = useT()
  const { can } = useAuth()
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [open, setOpen] = useState<string | null>(null)
  const editable = EDITABLE.has(run.status) && can("recipes", "edit")
  const clips = [...run.clips].sort((a, b) => b.score - a.score)
  const selected = clips.filter((c) => picked.has(c.id))
  const shown = clips.find((c) => c.id === open)
  return (
    <>
      <div className="grid [grid-template-columns:repeat(auto-fill,minmax(200px,1fr))] gap-4">
        {clips.map((c) => (
          <ClipCard
            key={c.id}
            clip={c}
            runId={run.id}
            editable={editable}
            picking={selected.length > 0}
            picked={picked.has(c.id)}
            onPick={() =>
              setPicked((s) => {
                const next = new Set(s)
                if (!next.delete(c.id)) next.add(c.id)
                return next
              })
            }
            onOpen={() => setOpen(c.id)}
          />
        ))}
      </div>
      {selected.length > 0 && (
        <Dock
          runId={run.id}
          clips={selected}
          editable={editable}
          onClear={() => setPicked(new Set())}
        />
      )}
      <Dialog open={!!shown} onOpenChange={(v) => !v && setOpen(null)}>
        {shown && (
          <DialogContent
            className="max-h-[94vh] overflow-y-auto sm:max-w-3xl"
            aria-describedby={undefined}
          >
            <Viewer
              clip={shown}
              runId={run.id}
              editable={editable}
              aiReady={run.aiReady}
            />
          </DialogContent>
        )}
      </Dialog>
      <span className="sr-only" aria-live="polite">
        {selected.length > 0 && t("clips.selected", { n: selected.length })}
      </span>
    </>
  )
}

function ClipVideo({
  url,
  ref,
  ...props
}: { url: string; ref?: Ref<HTMLVideoElement> } & Omit<
  React.ComponentProps<"video">,
  "src" | "ref"
>) {
  const [shown, setShown] = useState(url)
  const src = steadyUrl(shown, url)
  if (src !== shown) setShown(src)
  return (
    <video
      ref={ref}
      // WebKit (the Mac app window, Safari) paints no first frame without a start time.
      src={`${src}#t=0.001`}
      preload="metadata"
      playsInline
      onError={() => setShown(url)} // the kept link ran out (1 h): take the latest
      {...props}
    />
  )
}

const useName = () => {
  const t = useT()
  return (c: ClipView) => c.title || t("clip.untitled", { n: c.rank })
}

function ClipCard({
  clip,
  runId,
  editable,
  picking,
  picked,
  onPick,
  onOpen,
}: {
  clip: ClipView
  runId: string
  editable: boolean
  picking: boolean
  picked: boolean
  onPick: () => void
  onOpen: () => void
}) {
  const t = useT()
  const title = useName()(clip)
  const video = useRef<HTMLVideoElement>(null)
  const render = useRenderClips(runId)
  const failed = clip.status === "FAILED"
  const busy = clip.status === "PENDING" || clip.status === "RENDERING"
  const dur = clip.durationMs ?? clip.endMs - clip.startMs
  return (
    <article className="group grid content-start gap-2.5">
      <div
        className={`relative aspect-[9/16] overflow-hidden rounded-thumb bg-video-frame ${picked ? "ring-[3px] ring-mint-graphic" : ""}`}
        onPointerEnter={(e) => {
          // Muted, so the browser allows it without a click.
          if (e.pointerType === "mouse")
            void video.current?.play().catch(() => {})
        }}
        onPointerLeave={() => {
          const v = video.current
          if (!v) return
          v.pause()
          v.currentTime = 0
        }}
      >
        {clip.videoUrl && !busy ? (
          <button
            type="button"
            className="block size-full"
            aria-label={t("clip.open", { title })}
            onClick={picking ? onPick : onOpen}
          >
            <ClipVideo
              ref={video}
              url={clip.videoUrl}
              muted
              loop
              className="size-full object-contain"
            />
          </button>
        ) : (
          <div
            className={`grid size-full place-content-center justify-items-center gap-3 px-4 text-center text-sm font-medium ${failed ? "bg-coral-tint text-coral-text" : "bg-[image:var(--nc-hatch)]"}`}
          >
            <span className="rounded-full bg-surface px-3 py-1.5 text-text">
              {failed
                ? errorCode(clip.error) || t("clip.status.FAILED")
                : renderText(t, clip)}
            </span>
          </div>
        )}
        <button
          type="button"
          role="checkbox"
          aria-checked={picked}
          aria-label={t("clip.select", { title })}
          className={`absolute top-2 left-2 grid size-8 place-items-center rounded-full border-2 transition-opacity focus-visible:opacity-100 ${picked ? "border-mint bg-mint text-on-mint" : "border-white bg-video-frame/60 text-transparent"} ${picking || picked ? "" : "opacity-0 group-hover:opacity-100 [@media(hover:none)]:opacity-100"}`}
          onClick={onPick}
        >
          <CheckIcon className="size-4" strokeWidth={3} />
        </button>
      </div>
      <div className="flex items-start gap-1 px-0.5">
        <h3 className="line-clamp-2 min-w-0 flex-1 text-[15px] leading-snug font-semibold">
          {title}
        </h3>
        {editable && (
          <Link
            to="/app/runs/$id/clips/$clipId/edit"
            params={{ id: runId, clipId: clip.id }}
            className={icon}
            aria-label={`${t("clip.edit")}: ${title}`}
            title={t("clip.edit")}
          >
            <PencilIcon className="size-[17px]" />
          </Link>
        )}
        {downloadable(clip) && (
          <button
            type="button"
            className={icon}
            aria-label={`${t("clip.download")}: ${title}`}
            title={t("clip.download")}
            onClick={() => saveUrl(clip.videoUrl!)}
          >
            <DownloadIcon className="size-[17px]" />
          </button>
        )}
      </div>
      <div className="-mt-1 flex flex-wrap items-center gap-2 px-0.5 text-[13px] text-text-muted">
        <span className="tabular-nums">{fmtDuration(dur)}</span>
        <span>{t("clip.score", { n: Math.round(clip.score) })}</span>
        {clip.hasDraft && (
          <span className="nc-tag nc-tag--run">{t("clip.draft")}</span>
        )}
      </div>
      {failed && (
        <div className="grid justify-items-start gap-2 px-0.5">
          {clip.error && (
            <p className="line-clamp-3 text-xs text-coral-text">{clip.error}</p>
          )}
          <button
            type="button"
            className="nc-pill h-9 text-[13px]"
            disabled={render.isPending}
            onClick={() => render.mutate([clip])}
          >
            {t("clip.retry")}
          </button>
        </div>
      )}
    </article>
  )
}

function Viewer({
  clip,
  runId,
  editable,
  aiReady,
}: {
  clip: ClipView
  runId: string
  editable: boolean
  aiReady: boolean
}) {
  const t = useT()
  const locale = useLocale()
  const render = useRenderClips(runId)
  const title = useName()(clip)
  return (
    <div className="grid gap-5 sm:grid-cols-[minmax(0,320px)_1fr]">
      {clip.videoUrl && (
        <ClipVideo
          url={clip.videoUrl}
          controls
          autoPlay
          className="mx-auto max-h-[70vh] w-full rounded-thumb bg-video-frame object-contain"
        />
      )}
      <div className="grid content-start gap-3 pr-6">
        <DialogTitle className="font-heading text-xl font-bold">
          {title}
        </DialogTitle>
        <p className="text-sm text-text-muted">
          {t("clip.score", { n: Math.round(clip.score) })}. {clip.reason}
        </p>
        <div className="my-2 flex flex-wrap items-center gap-2">
          {downloadable(clip) && (
            <button
              type="button"
              className={mint}
              onClick={() => saveUrl(clip.videoUrl!)}
            >
              {t("clip.download")}
              {clip.sizeBytes ? ` (${fmtBytes(locale, clip.sizeBytes)})` : ""}
            </button>
          )}
          {clip.hasDraft && editable && (
            <button
              type="button"
              className={mint}
              disabled={render.isPending}
              onClick={() => render.mutate([clip])}
            >
              {t("clip.render")}
            </button>
          )}
          {editable && (
            <Link
              to="/app/runs/$id/clips/$clipId/edit"
              params={{ id: runId, clipId: clip.id }}
              className="nc-pill inline-flex items-center"
            >
              {t("clip.edit")}
            </Link>
          )}
          {clip.hasDraft && (
            <span className="nc-tag nc-tag--run">{t("clip.draft")}</span>
          )}
        </div>
        <ClipTextPanel clip={clip} runId={runId} aiReady={aiReady} />
      </div>
    </div>
  )
}

/** Actions on the picked clips, at the bottom of the window. */
function Dock({
  runId,
  clips,
  editable,
  onClear,
}: {
  runId: string
  clips: ClipView[]
  editable: boolean
  onClear: () => void
}) {
  const t = useT()
  const { can } = useAuth()
  const [marking, setMarking] = useState(false)
  const render = useRenderClips(runId)
  const remove = useClipAction(runId, (c) => runsApi.removeClip(runId, c.id))
  const files = clips.filter((c) => c.status === "READY" && c.videoUrl)
  const drafts = clips.filter((c) => c.hasDraft)
  return (
    <div className="sticky bottom-4 z-20 mx-auto flex max-w-full flex-wrap items-center justify-center gap-2 rounded-[26px] bg-surface-3 p-2.5 shadow-[0_0_0_1px_var(--nc-line)]">
      <b className="px-2 text-sm">{t("clips.selected", { n: clips.length })}</b>
      {editable && (
        <>
          <button
            type="button"
            className="nc-pill"
            onClick={() => setMarking(true)}
          >
            {t("clips.watermark")}
          </button>
          <button
            type="button"
            className="nc-pill disabled:opacity-50"
            disabled={!drafts.length || render.isPending}
            onClick={() => render.mutate(drafts, { onSuccess: onClear })}
          >
            {t("clips.render")}
          </button>
        </>
      )}
      {can("runs", "create") && (
        <ConfirmAction
          trigger={
            <button
              type="button"
              className="nc-pill text-coral-text"
              disabled={remove.isPending}
            >
              {t("run.delete")}
            </button>
          }
          title={t("clips.delete.title", { n: clips.length })}
          description={t("clips.delete.desc")}
          confirmLabel={t("run.delete")}
          onConfirm={() => remove.mutate(clips, { onSuccess: onClear })}
        />
      )}
      <button
        type="button"
        className={mint}
        disabled={!files.length}
        onClick={() =>
          // Spread out: browsers drop downloads that start together.
          files.forEach((c, i) =>
            setTimeout(() => saveUrl(c.videoUrl!), i * 600)
          )
        }
      >
        {t("clips.download")}
      </button>
      <button
        type="button"
        className={icon}
        aria-label={t("clips.clear")}
        title={t("clips.clear")}
        onClick={onClear}
      >
        <XIcon className="size-[18px]" />
      </button>
      <MarkDialog
        key={String(marking)}
        runId={runId}
        clips={clips}
        open={marking}
        onOpenChange={setMarking}
      />
    </div>
  )
}

function MarkDialog({
  runId,
  clips,
  open,
  onOpenChange,
}: {
  runId: string
  clips: ClipView[]
  open: boolean
  onOpenChange: (v: boolean) => void
}) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const [value, setValue] = useState<ClipWatermark | null>(null)
  const apply = useMutation({
    mutationFn: (w: ClipWatermark | null) =>
      runsApi.watermark(
        runId,
        clips.map((c) => c.id),
        w
      ),
    onSuccess: (_, w) => {
      toast.success(t(w ? "clips.watermark.done" : "clips.watermark.removed"))
      onOpenChange(false)
      void qc.invalidateQueries({ queryKey: ["run", runId] })
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-md"
        aria-describedby={undefined}
      >
        <DialogHeader>
          <DialogTitle>{t("clips.watermark")}</DialogTitle>
        </DialogHeader>
        <p className="text-sm text-text-muted">
          {t("clips.watermark.desc", { n: clips.length })}
        </p>
        <WatermarkFields
          value={value}
          onChange={setValue}
          removeLabel={t("wm.remove")}
        />
        <DialogFooter>
          <button
            type="button"
            className="nc-pill"
            disabled={apply.isPending}
            onClick={() => apply.mutate(null)}
          >
            {t("clips.watermark.remove")}
          </button>
          <button
            type="button"
            className={mint}
            disabled={!value || apply.isPending}
            onClick={() => apply.mutate(value)}
          >
            {t("clips.watermark.apply")}
          </button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
