// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useState } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { EllipsisIcon } from "lucide-react"
import type { RunSettings, RunView } from "@app/contracts"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@app/ui/components/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@app/ui/components/dropdown-menu"
import { ConfirmAction } from "@/components/confirm-action"
import { saveUrl } from "@/lib/download"
import { errorText, fmtDuration, hasKey, useLocale, useT } from "@/i18n"
import { runsApi } from "./api"
import { useRunStream } from "./run-stream"
import { RunTag } from "./run-tag"
import { SettingsControls, toRequest } from "./settings-controls"
import { isActive, pickedBy, stageMeta } from "./status"
import { ClipGrid, useRenderClips } from "./clip-grid"

export function RunPage({ id }: { id: string }) {
  const t = useT()
  const run = useRunStream(id)
  if (run.isLoading)
    return <p className="text-text-muted">{t("common.loading")}</p>
  if (!run.data) return <p className="text-text-muted">{t("run.notFound")}</p>
  const r = run.data
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      {isActive(r.status) && !again(r) ? (
        <>
          <Header run={r} />
          <Progress run={r} />
        </>
      ) : (
        <Results run={r} />
      )}
    </div>
  )
}

/** Only edited clips are rendering: the results stay on screen. */
const again = (r: RunView) =>
  r.status === "RENDERING" && r.clips.some((c) => c.version > 1)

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
  const [rerun, setRerun] = useState(false)
  const [asking, setAsking] = useState(false)
  const remove = useMutation({
    mutationFn: () => runsApi.remove(run.id),
    onSuccess: () => navigate({ to: "/app/runs" }),
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const ended = run.status === "FAILED" || run.status === "CANCELED"
  return (
    <div className="grid grid-cols-1 gap-5">
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-0 flex-[1_1_320px]">
          <p className="truncate text-sm text-text-muted">
            <Link to="/app/runs" className="hover:text-text">
              {t("nav.history")}
            </Link>
            {" / "}
            {run.sourceName ?? t("run.untitled")}
            {run.sourceDurationMs != null &&
              `, ${fmtDuration(run.sourceDurationMs)}`}
            {run.sourceWidth > 0 && `, ${run.sourceWidth}×${run.sourceHeight}`}
          </p>
          <h1 className="font-heading text-3xl font-bold tracking-tight">
            {run.clips.length === 1
              ? t("clips.countOne")
              : t("clips.count", { n: run.clips.length })}
          </h1>
          <PickedBy run={run} />
          {run.sourceWidth > 0 &&
            Math.min(run.sourceWidth, run.sourceHeight) < 1080 && (
              <p className="text-sm text-text-muted">
                {t("run.lowRes", {
                  p: Math.min(run.sourceWidth, run.sourceHeight),
                })}
              </p>
            )}
        </div>
        <button
          type="button"
          className="nc-pill"
          onClick={() => setRerun(true)}
        >
          {t("run.again")}
        </button>
        {run.clips.some((c) => c.videoUrl) && <BundleButton run={run} />}
        {!isActive(run.status) && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                className="grid size-10 place-items-center rounded-full bg-surface-2"
                aria-label={t("run.more")}
              >
                <EllipsisIcon className="size-[18px]" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-auto">
              {run.parentRunId && (
                <DropdownMenuItem asChild>
                  <Link to="/app/runs/$id" params={{ id: run.parentRunId }}>
                    {t("run.parent")}
                  </Link>
                </DropdownMenuItem>
              )}
              <DropdownMenuItem
                variant="destructive"
                onSelect={() => setAsking(true)}
              >
                {t("run.delete.title").replace("?", "")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        <ConfirmAction
          open={asking}
          onOpenChange={setAsking}
          title={t("run.delete.title")}
          description={t("run.delete.desc")}
          confirmLabel={t("run.delete")}
          onConfirm={() => remove.mutate()}
        />
        <RerunDialog run={run} open={rerun} onOpenChange={setRerun} />
      </div>
      {ended && (
        <div className="rounded-panel bg-coral-tint p-5 text-coral-text">
          <div className="font-semibold">
            {t(run.status === "FAILED" ? "run.failed" : "run.canceled")}
          </div>
          {run.error && <p className="mt-1 text-sm">{run.error}</p>}
        </div>
      )}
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

function BundleButton({ run }: { run: RunView }) {
  const t = useT()
  const locale = useLocale()
  const [asking, setAsking] = useState(false)
  const render = useRenderClips(run.id)
  const drafts = run.clips.filter((c) => c.hasDraft)
  const busy = run.clips.some(
    (c) => c.status === "PENDING" || c.status === "RENDERING"
  )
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
    <>
      <button
        type="button"
        className="inline-flex h-10 items-center rounded-full bg-mint px-4 text-sm font-semibold text-on-mint disabled:opacity-60"
        disabled={waiting || busy}
        onClick={() => (drafts.length ? setAsking(true) : setWaiting(true))}
      >
        {waiting ? t("bundle.preparing") : t("bundle.download")}
      </button>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t("clips.drafts.title", { n: drafts.length })}
            </DialogTitle>
          </DialogHeader>
          <p className="text-sm text-text-muted">{t("clips.drafts.desc")}</p>
          <DialogFooter>
            <button
              type="button"
              className="nc-pill"
              onClick={() => {
                setAsking(false)
                setWaiting(true)
              }}
            >
              {t("clips.drafts.asIs")}
            </button>
            <button
              type="button"
              className="inline-flex h-10 items-center justify-center rounded-full bg-mint px-4 text-sm font-semibold text-on-mint"
              onClick={() => {
                setAsking(false)
                render.mutate(drafts)
              }}
            >
              {t("clips.drafts.render")}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function RerunDialog({
  run,
  open,
  onOpenChange,
}: {
  run: RunView
  open: boolean
  onOpenChange: (v: boolean) => void
}) {
  const t = useT()
  const locale = useLocale()
  const navigate = useNavigate()
  const [value, setValue] = useState(run.settings)
  // One key per opening, so a resend of the same click makes one run.
  const [key, setKey] = useState("")
  const [was, setWas] = useState(open)
  if (was !== open) {
    setWas(open)
    if (open) {
      setKey(crypto.randomUUID())
      setValue(run.settings)
    }
  }
  const rerun = useMutation({
    mutationFn: () => runsApi.rerun(run.id, toRequest(value), key),
    onSuccess: (r) => {
      onOpenChange(false)
      void navigate({ to: "/app/runs/$id", params: { id: r.id } })
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("run.again")}</DialogTitle>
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
