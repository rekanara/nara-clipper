// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useRef, useState } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import type { ClipView, RunSettings, RunView } from "@app/contracts"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@app/ui/components/dialog"
import { ConfirmAction } from "@/components/confirm-action"
import { useAuth } from "@/lib/auth-context"
import { saveUrl } from "@/lib/download"
import {
  errorText,
  fmtBytes,
  fmtDuration,
  hasKey,
  useLocale,
  useT,
} from "@/i18n"
import { runsApi } from "./api"
import { useRunStream } from "./run-stream"
import { RunTag } from "./run-tag"
import { SettingsControls, toRequest } from "./settings-controls"
import { errorCode, isActive, pickedBy, stageMeta } from "./status"

export function RunPage({ id }: { id: string }) {
  const t = useT()
  const run = useRunStream(id)
  if (run.isLoading)
    return <p className="text-text-muted">{t("common.loading")}</p>
  if (!run.data) return <p className="text-text-muted">{t("run.notFound")}</p>
  const r = run.data
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <Header run={r} />
      {isActive(r.status) ? <Progress run={r} /> : <Results run={r} />}
    </div>
  )
}

function Header({ run }: { run: RunView }) {
  const t = useT()
  return (
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div className="min-w-0">
        <Link to="/app/runs" className="text-sm text-text-muted">
          ← {t("nav.history")}
        </Link>
        <h1 className="truncate font-heading text-3xl font-bold tracking-tight">
          {run.sourceName ?? t("run.untitled")}
        </h1>
        <div className="mt-1 flex flex-wrap items-center gap-2 text-sm text-text-muted">
          <RunTag status={run.status} />
          {run.sourceDurationMs != null && (
            <span>{fmtDuration(run.sourceDurationMs)}</span>
          )}
          {run.parentRunId && (
            <Link
              to="/app/runs/$id"
              params={{ id: run.parentRunId }}
              className="text-mint-text"
            >
              {t("run.parent")}
            </Link>
          )}
        </div>
      </div>
    </div>
  )
}

function Summary({ s }: { s: RunSettings }) {
  const t = useT()
  const rows: [string, string][] = [
    [t("settings.aspect"), s.aspect],
    [t("settings.layout"), t(`layout.${s.layout || "auto"}` as "layout.auto")],
    [
      t("settings.duration"),
      t("settings.seconds", { min: s.minMs / 1000, max: s.maxMs / 1000 }),
    ],
    [t("settings.count"), String(s.clips)],
    [t("settings.style"), t(`style.${s.style}` as "style.bersih")],
    [t("settings.language"), s.language ?? t("settings.language.auto")],
  ]
  return (
    <dl className="grid gap-2 text-sm">
      {rows.map(([k, v]) => (
        <div key={k} className="flex justify-between gap-3">
          <dt className="text-text-muted">{k}</dt>
          <dd className="font-medium">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

function Progress({ run }: { run: RunView }) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const current = run.stages.find(
    (s) => s.status === "running" || s.status === "queued"
  )
  const cancel = useMutation({
    mutationFn: () => runsApi.cancel(run.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["run", run.id] }),
    onError: (err) => toast.error(errorText(err, locale)),
  })
  return (
    <div className="grid gap-5 min-[900px]:grid-cols-[1fr_320px]">
      <div className="grid content-start gap-5">
        <div className="rounded-card bg-surface p-6">
          <div className="font-display text-7xl font-bold" aria-hidden>
            {Math.round(run.progress * 100)}%
          </div>
          <div className="mt-4 h-2 overflow-hidden rounded-full bg-surface-3">
            <div
              className="h-full bg-mint-graphic"
              style={{ width: `${run.progress * 100}%` }}
            />
          </div>
          <p className="sr-only" aria-live="polite">
            {current ? t(`stage.${current.key}`) : t(`run.status.queued`)}
          </p>
          <ol className="mt-6 grid gap-3">
            {run.stages.map((s) => {
              const meta = stageMeta(s)
              return (
                <li key={s.key} className="flex items-center gap-3">
                  <span
                    className={`size-3 rounded-full ${
                      s.status === "done"
                        ? "bg-mint-graphic"
                        : s.status === "running"
                          ? "animate-pulse bg-lilac-graphic"
                          : "bg-toggle-off"
                    }`}
                  />
                  <span
                    className={
                      s.status === "waiting" ? "text-text-faint" : "font-medium"
                    }
                  >
                    {t(`stage.${s.key}`)}
                  </span>
                  {meta && (
                    <span className="ml-auto text-xs text-text-muted">
                      {t(meta.key, meta.vars)}
                    </span>
                  )}
                </li>
              )
            })}
          </ol>
        </div>
        {run.clips.length > 0 && (
          <div className="grid gap-3">
            <h2 className="font-semibold">{t("run.candidates")}</h2>
            <ClipGrid run={run} />
          </div>
        )}
      </div>
      <aside className="grid content-start gap-4">
        <div className="rounded-panel bg-surface p-5">
          <div className="nc-label mb-3">{t("run.settings")}</div>
          <Summary s={run.settings} />
        </div>
        {run.status !== "CANCELING" && (
          <ConfirmAction
            trigger={
              <button type="button" className="nc-pill">
                {t("run.cancel")}
              </button>
            }
            title={t("run.cancel.title")}
            description={t("run.cancel.desc")}
            confirmLabel={t("run.cancel")}
            onConfirm={() => cancel.mutate()}
          />
        )}
      </aside>
    </div>
  )
}

function PickedBy({ run }: { run: RunView }) {
  const t = useT()
  const p = pickedBy(run)
  if (run.clips.length === 0) return null
  const model = p.models.join(", ")
  const text = !model
    ? t("run.pickedByHeuristics")
    : p.heuristic
      ? t("run.pickedByMixed", { model })
      : t(p.fallback ? "run.pickedByFallback" : "run.pickedBy", { model })
  return <p className="mt-1 text-sm text-text-muted">{text}</p>
}

function Results({ run }: { run: RunView }) {
  const t = useT()
  const locale = useLocale()
  const navigate = useNavigate()
  const ready = run.clips.filter((c) => c.status === "READY").length
  const remove = useMutation({
    mutationFn: () => runsApi.remove(run.id),
    onSuccess: () => navigate({ to: "/app/runs" }),
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const ended = run.status === "FAILED" || run.status === "CANCELED"
  return (
    <div className="grid gap-5">
      {ended && (
        <div className="rounded-panel bg-coral-tint p-5 text-coral-text">
          <div className="font-semibold">
            {t(run.status === "FAILED" ? "run.failed" : "run.canceled")}
          </div>
          {run.error && <p className="mt-1 text-sm">{run.error}</p>}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        {!ended && (
          <div>
            <h2 className="font-heading text-2xl font-bold">
              {t("run.ready", { n: ready })}
            </h2>
            <PickedBy run={run} />
          </div>
        )}
        <div className="ml-auto flex flex-wrap gap-2">
          {ready > 0 && <BundleButton run={run} />}
          <RerunDialog run={run} />
          <ConfirmAction
            trigger={
              <button type="button" className="nc-pill text-coral-text">
                {t("run.delete")}
              </button>
            }
            title={t("run.delete.title")}
            description={t("run.delete.desc")}
            confirmLabel={t("run.delete")}
            onConfirm={() => remove.mutate()}
          />
        </div>
      </div>
      {run.warnings.length > 0 && (
        <ul className="grid gap-1 rounded-panel bg-lilac-tint p-4 text-sm text-lilac-text">
          {run.warnings.map((w, i) => {
            const key = `warn.${w.code}`
            // Known engine codes read in the UI language; the raw engine text
            // stays in the tooltip for support.
            return (
              <li key={i} title={`${w.code}: ${w.message}`}>
                {hasKey(key) ? t(key) : w.message}
              </li>
            )
          })}
        </ul>
      )}
      <ClipGrid run={run} />
    </div>
  )
}

// Run states the server accepts editor saves in (jobs/application editable).
const EDITABLE = new Set(["RENDERING", "DONE", "DONE_WITH_WARNINGS", "FAILED"])

function ClipGrid({ run }: { run: RunView }) {
  const { can } = useAuth()
  const editable = EDITABLE.has(run.status) && can("recipes", "edit")
  const clips = [...run.clips].sort((a, b) => b.score - a.score)
  return (
    <div className="grid [grid-template-columns:repeat(auto-fill,minmax(240px,1fr))] gap-4">
      {clips.map((c) => (
        <ClipCard key={c.id} clip={c} runId={run.id} editable={editable} />
      ))}
    </div>
  )
}

function ClipCard({
  clip,
  runId,
  editable,
}: {
  clip: ClipView
  runId: string
  editable: boolean
}) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const video = useRef<HTMLVideoElement>(null)
  const retry = useMutation({
    mutationFn: () => runsApi.retryClip(clip.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["run", runId] }),
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const failed = clip.status === "FAILED"
  const dur = clip.durationMs ?? clip.endMs - clip.startMs
  return (
    <article
      className={`grid gap-3 rounded-clip p-3 ${failed ? "bg-coral-tint" : "bg-surface"}`}
    >
      <div className="relative aspect-[9/16] overflow-hidden rounded-thumb bg-video-placeholder">
        {clip.videoUrl ? (
          <video
            ref={video}
            src={clip.videoUrl}
            preload="metadata"
            controls
            playsInline
            className="size-full bg-video-frame object-contain"
          />
        ) : (
          <div className="grid size-full place-items-center text-sm text-text-muted">
            {failed ? errorCode(clip.error) : t(`clip.status.${clip.status}`)}
          </div>
        )}
        <span className="nc-tag nc-tag--ok absolute top-2 left-2">
          {Math.round(clip.score)}
        </span>
        <span className="absolute top-2 right-2 rounded-full bg-video-frame/80 px-2 py-0.5 text-xs text-white">
          {fmtDuration(dur)}
        </span>
      </div>
      <div className="grid gap-1 px-1">
        <h3 className="font-semibold">
          {clip.title || t("clip.untitled", { n: clip.rank })}
        </h3>
        {clip.reason && (
          <p className="line-clamp-2 text-sm text-text-muted">{clip.reason}</p>
        )}
        {failed && clip.error && (
          <p className="text-xs text-coral-text">{clip.error}</p>
        )}
      </div>
      <div className="flex flex-wrap gap-2 px-1 pb-1">
        {clip.status === "READY" && clip.videoUrl && (
          <>
            <a
              href={clip.videoUrl}
              download
              onClick={(e) => {
                e.preventDefault()
                if (clip.videoUrl) saveUrl(clip.videoUrl)
              }}
              className="inline-flex h-10 items-center rounded-full bg-mint px-4 text-sm font-semibold text-on-mint"
            >
              {t("clip.download")}
              {clip.sizeBytes ? ` · ${fmtBytes(locale, clip.sizeBytes)}` : ""}
            </a>
            <button
              type="button"
              className="nc-pill"
              onClick={() => void video.current?.play()}
            >
              {t("clip.play")}
            </button>
          </>
        )}
        {failed && (
          <button
            type="button"
            className="nc-pill"
            disabled={retry.isPending}
            onClick={() => retry.mutate()}
          >
            {t("clip.retry")}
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
      </div>
    </article>
  )
}

function BundleButton({ run }: { run: RunView }) {
  const t = useT()
  const locale = useLocale()
  const [waiting, setWaiting] = useState(false)
  // 202 PENDING → ask again until the worker has zipped it (PRD 6.4).
  useEffect(() => {
    if (!waiting) return
    let stop = false
    const tick = async () => {
      try {
        const b = await runsApi.bundle(run.id)
        if (stop) return
        if (b.status === "READY" && b.url) {
          setWaiting(false)
          saveUrl(b.url)
        } else if (b.status === "FAILED") {
          setWaiting(false)
          toast.error(t("bundle.failed"))
        } else setTimeout(tick, 3000)
      } catch (err) {
        setWaiting(false)
        toast.error(errorText(err, locale))
      }
    }
    void tick()
    return () => {
      stop = true
    }
  }, [waiting, run.id, t, locale])
  return (
    <button
      type="button"
      className="nc-pill"
      disabled={waiting}
      onClick={() => setWaiting(true)}
    >
      {waiting ? t("bundle.preparing") : t("bundle.download")}
    </button>
  )
}

function RerunDialog({ run }: { run: RunView }) {
  const t = useT()
  const locale = useLocale()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [value, setValue] = useState(run.settings)
  const key = useRef("")
  const rerun = useMutation({
    mutationFn: () => runsApi.rerun(run.id, toRequest(value), key.current),
    onSuccess: (r) => {
      setOpen(false)
      void navigate({ to: "/app/runs/$id", params: { id: r.id } })
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })
  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        setOpen(v)
        if (v) {
          key.current = crypto.randomUUID()
          setValue(run.settings)
        }
      }}
    >
      <DialogTrigger asChild>
        <button
          type="button"
          className="inline-flex h-10 items-center rounded-full bg-mint px-4 text-sm font-semibold text-on-mint"
        >
          {t("run.rerun")}
        </button>
      </DialogTrigger>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("run.rerun")}</DialogTitle>
        </DialogHeader>
        <p className="text-sm text-text-muted">{t("run.rerun.desc")}</p>
        <SettingsControls value={value} onChange={setValue} />
        <DialogFooter>
          <button
            type="button"
            className="nc-btn-primary"
            disabled={rerun.isPending}
            onClick={() => rerun.mutate()}
          >
            {t("run.rerun.submit")}
          </button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
