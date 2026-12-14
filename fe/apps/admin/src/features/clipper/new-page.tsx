// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useRef, useState, type DragEvent, type FormEvent } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQuery } from "@tanstack/react-query"
import { UploadIcon } from "lucide-react"
import { toast } from "sonner"
import type { RunGroup, RunSettings } from "@app/contracts"
import { sourcesApi } from "@/features/sources/api"
import { uploadFile, type UploadPhase } from "@/features/sources/upload"
import { errorText, fmtBytes, useLocale, useT } from "@/i18n"
import { runsApi } from "./api"
import {
  SettingsControls,
  toRequest,
  useClipDefaults,
} from "./settings-controls"
import { usePublicSettings } from "@/lib/public-settings"
import { RunTag } from "./run-tag"

export function NewClipPage() {
  const t = useT()
  const locale = useLocale()
  const navigate = useNavigate()
  const defaults = useClipDefaults()
  const urlDownload = usePublicSettings().data?.urlDownload ?? true
  const [picked, setPicked] = useState<RunSettings | null>(null)
  const settings = picked ?? defaults
  const [file, setFile] = useState<File | null>(null)
  const [url, setUrl] = useState("")
  const [rights, setRights] = useState(false)
  const [drag, setDrag] = useState(false)
  const [progress, setProgress] = useState<{
    phase: UploadPhase
    pct: number
  } | null>(null)
  const input = useRef<HTMLInputElement>(null)
  // One click = one run: a resend after a network error reuses the key and
  // the source already made (PRD 6.5).
  const key = useRef(crypto.randomUUID())
  const made = useRef<{ from: File | string; id: string } | null>(null)

  const linkMode = !file && url.trim() !== ""
  const ready = file !== null || (linkMode && rights)

  const submit = useMutation({
    mutationFn: async () => {
      const from = file ?? url.trim()
      let sourceId = made.current?.from === from ? made.current.id : null
      if (!sourceId) {
        const created = file
          ? await uploadFile(file, {
              onProgress: (phase, done, total) =>
                setProgress({
                  phase,
                  pct: total ? Math.round((done / total) * 100) : 0,
                }),
            })
          : await sourcesApi.fromUrl({ url: url.trim(), rightsConfirmed: true })
        sourceId = created.source.id
        made.current = { from, id: sourceId }
      }
      return runsApi.create({ sourceId, ...toRequest(settings) }, key.current)
    },
    onSuccess: (run) =>
      navigate({ to: "/app/runs/$id", params: { id: run.id } }),
    onError: (err) => toast.error(errorText(err, locale)),
    onSettled: () => setProgress(null),
  })

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDrag(false)
    const f = e.dataTransfer.files[0]
    if (f) setFile(f)
  }
  function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (ready && !submit.isPending) submit.mutate()
  }

  return (
    <form onSubmit={onSubmit} className="flex flex-wrap gap-5">
      <div className="grid min-w-0 flex-[1_1_560px] content-start gap-5">
        <div>
          <p className="text-sm text-text-muted">{t("new.subtitle")}</p>
          <h1 className="font-heading text-4xl font-bold tracking-tight">
            {t("nav.new")}
          </h1>
        </div>
        <div
          role="button"
          tabIndex={0}
          onClick={() => input.current?.click()}
          onKeyDown={(e) =>
            (e.key === "Enter" || e.key === " ") && input.current?.click()
          }
          onDragOver={(e) => {
            e.preventDefault()
            setDrag(true)
          }}
          onDragLeave={() => setDrag(false)}
          onDrop={onDrop}
          className={`nc-hatch grid min-h-[220px] cursor-pointer place-items-center rounded-card p-6 text-center ${drag ? "ring-2 ring-mint-graphic" : ""}`}
        >
          <div className="grid justify-items-center gap-3">
            <span className="grid size-16 place-items-center rounded-full bg-mint text-on-mint">
              <UploadIcon className="size-7" />
            </span>
            {file ? (
              <>
                <span className="text-xl font-semibold">{file.name}</span>
                <span className="text-sm text-text-muted">
                  {fmtBytes(locale, file.size)}
                </span>
              </>
            ) : (
              <>
                <span className="text-xl font-semibold">{t("new.drop")}</span>
                <span className="text-sm text-text-muted">
                  {t("new.formats")}
                </span>
              </>
            )}
            {progress && (
              <span className="text-sm text-lilac-text" aria-live="polite">
                {t(`new.upload.${progress.phase}`, { pct: progress.pct })}
              </span>
            )}
          </div>
          <input
            ref={input}
            type="file"
            accept="video/*,.mkv"
            className="hidden"
            aria-label={t("new.drop")}
            onChange={(e) => setFile(e.target.files?.[0] ?? null)}
          />
        </div>
        {file && (
          <button
            type="button"
            className="justify-self-start text-sm text-mint-text"
            onClick={() => setFile(null)}
          >
            {t("new.clearFile")}
          </button>
        )}
        {urlDownload && (
          <div className="nc-card grid gap-3">
            <label htmlFor="link" className="text-sm font-semibold">
              {t("new.link")}
            </label>
            <input
              id="link"
              type="url"
              inputMode="url"
              disabled={file !== null}
              placeholder="https://youtube.com/watch?v=…"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              className="h-12 rounded-thumb border border-surface-3 bg-surface px-4 text-sm text-text disabled:opacity-50"
            />
            <label className="flex items-start gap-3 text-sm text-text-muted">
              <input
                type="checkbox"
                className="mt-0.5 size-4 accent-[var(--nc-mint-graphic)]"
                checked={rights}
                disabled={file !== null}
                onChange={(e) => setRights(e.target.checked)}
              />
              {t("new.rights")}
            </label>
          </div>
        )}
        <div className="nc-card grid gap-4">
          <div>
            <h2 className="text-base font-semibold">{t("new.settings")}</h2>
            <p className="text-sm text-text-muted">{t("new.settingsHint")}</p>
          </div>
          <SettingsControls value={settings} onChange={setPicked} />
        </div>
        <button
          type="submit"
          className="nc-btn-primary disabled:opacity-50"
          disabled={!ready || submit.isPending}
        >
          {submit.isPending ? t("new.submitting") : t("nav.new")}
        </button>
      </div>
      <aside className="grid flex-[1_1_300px] content-start gap-4 lg:max-w-[300px]">
        <LastRun group="active" title={t("new.lastActive")} />
        <LastRun group="done" title={t("new.lastDone")} />
      </aside>
    </form>
  )
}

function LastRun({ group, title }: { group: RunGroup; title: string }) {
  const t = useT()
  const q = useQuery({
    queryKey: ["runs", group, 1],
    queryFn: () => runsApi.list({ status: group, limit: 1 }),
  })
  const run = q.data?.data[0]
  return (
    <div className="rounded-panel bg-surface p-5">
      <div className="nc-label">{title}</div>
      {run ? (
        <Link
          to="/app/runs/$id"
          params={{ id: run.id }}
          className="mt-2 grid gap-2"
        >
          <span className="truncate font-semibold">
            {run.sourceName ?? t("run.untitled")}
          </span>
          <span>
            <RunTag status={run.status} />
          </span>
          <span className="text-xs text-text-muted">
            {t("history.clips", {
              ready: run.clipsReady,
              total: run.clipsTotal,
            })}
          </span>
        </Link>
      ) : (
        <p className="mt-2 text-sm text-text-muted">{t("new.none")}</p>
      )}
    </div>
  )
}
