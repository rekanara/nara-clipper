// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState, type FormEvent } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import type { AppSettings } from "@app/contracts"
import { AiCard } from "@/features/ai/ai-card"
import { settingsApi } from "@/features/settings/api"
import { errorText, useLocale, useT, type MessageKey } from "@/i18n"
import { useAuth } from "@/lib/auth-context"
import { SettingsControls } from "./settings-controls"
import { WatermarkFields } from "./watermark-fields"

const GB = 2 ** 30

type NumField =
  "sourceRetentionDays" | "resultRetentionDays" | "urlMaxDurationMin"
type GbField = "uploadMaxBytes" | "urlMaxBytes"

export function ClipperSettingsPage() {
  const t = useT()
  const locale = useLocale()
  const { can } = useAuth()
  const canManage = can("settings", "manage")
  const qc = useQueryClient()
  const q = useQuery({
    queryKey: ["settings"],
    queryFn: settingsApi.get,
    enabled: canManage,
  })
  const [edited, setForm] = useState<AppSettings | null>(null)
  const form = edited ?? q.data
  const save = useMutation({
    mutationFn: settingsApi.update,
    onSuccess: (data) => {
      qc.setQueryData(["settings"], data)
      setForm(null)
      toast.success(t("settings.saved"))
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })

  // Saved at once, apart from the form below and its unsaved edits.
  const auto = useMutation({
    mutationFn: async (llmMoments: boolean) => {
      const cur = await settingsApi.get()
      return settingsApi.update({
        ...cur,
        features: { ...cur.features, llmMoments },
      })
    },
    onSuccess: (data) => {
      qc.setQueryData(["settings"], data)
      setForm(
        (f) =>
          f && {
            ...f,
            features: { ...f.features, llmMoments: data.features.llmMoments },
          }
      )
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })

  if (!canManage)
    return (
      <div className="grid gap-3">
        <h1 className="font-heading text-4xl font-bold tracking-tight">
          {t("nav.settings")}
        </h1>
        <p className="max-w-prose text-text-muted">{t("settings.noAccess")}</p>
      </div>
    )
  if (!form) return null

  const num = (k: NumField, label: MessageKey) => (
    <label className="grid gap-2 text-sm">
      {t(label)}
      <input
        type="number"
        min={1}
        required
        value={form[k]}
        onChange={(e) => setForm({ ...form, [k]: Number(e.target.value) })}
        className="h-11 rounded-thumb border border-surface-3 bg-surface px-3"
      />
    </label>
  )
  const gb = (k: GbField, label: MessageKey) => (
    <label className="grid gap-2 text-sm">
      {t(label)}
      <input
        type="number"
        min={1}
        step="any"
        required
        value={Math.round((form[k] / GB) * 100) / 100}
        onChange={(e) =>
          setForm({ ...form, [k]: Math.round(Number(e.target.value) * GB) })
        }
        className="h-11 rounded-thumb border border-surface-3 bg-surface px-3"
      />
    </label>
  )
  function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (form) save.mutate(form)
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <h1 className="font-heading text-4xl font-bold tracking-tight">
        {t("nav.settings")}
      </h1>
      {can("aiProviders", "manage") && (
        <AiCard auto={form.features.llmMoments} onAuto={auto.mutate} />
      )}
      <form onSubmit={onSubmit} className="grid gap-5">
        <section className="nc-card grid gap-4">
          <div>
            <h2 className="font-semibold">{t("settings.defaults")}</h2>
            <p className="text-sm text-text-muted">
              {t("settings.defaultsHint")}
            </p>
          </div>
          <SettingsControls
            value={form.clipDefaults}
            onChange={(v) => setForm({ ...form, clipDefaults: v })}
          />
          {(["tighten", "hook"] as const).map((k) => (
            <label key={k} className="flex items-start gap-3 text-sm">
              <input
                type="checkbox"
                className="mt-0.5"
                checked={form.clipDefaults[k]}
                onChange={(e) =>
                  setForm({
                    ...form,
                    clipDefaults: {
                      ...form.clipDefaults,
                      [k]: e.target.checked,
                    },
                  })
                }
              />
              <span>
                {t(`settings.${k}`)}
                <span className="block text-text-muted">
                  {t(`settings.${k}Hint`)}
                </span>
              </span>
            </label>
          ))}
        </section>
        <section className="nc-card grid gap-4">
          <div>
            <h2 className="font-semibold">{t("settings.watermark")}</h2>
            <p className="text-sm text-text-muted">
              {t("settings.watermarkHint")}
            </p>
          </div>
          <WatermarkFields
            value={form.clipDefaults.watermark}
            removeLabel={t("wm.remove")}
            onChange={(watermark) =>
              setForm({
                ...form,
                clipDefaults: { ...form.clipDefaults, watermark },
              })
            }
          />
        </section>
        <section className="nc-card grid gap-4 sm:grid-cols-2">
          <h2 className="font-semibold sm:col-span-2">
            {t("settings.retention")}
          </h2>
          {num("sourceRetentionDays", "settings.sourceRetention")}
          {num("resultRetentionDays", "settings.resultRetention")}
        </section>
        <section className="nc-card grid gap-4 sm:grid-cols-2">
          <h2 className="font-semibold sm:col-span-2">
            {t("settings.limits")}
          </h2>
          {gb("uploadMaxBytes", "settings.uploadMax")}
          {gb("urlMaxBytes", "settings.urlMax")}
          {num("urlMaxDurationMin", "settings.urlMaxDuration")}
          <label className="flex items-center gap-3 self-end text-sm">
            <input
              type="checkbox"
              checked={form.features.urlDownload}
              onChange={(e) =>
                setForm({
                  ...form,
                  features: { ...form.features, urlDownload: e.target.checked },
                })
              }
            />
            {t("settings.urlDownload")}
          </label>
        </section>
        <button
          type="submit"
          className="nc-btn-primary justify-self-start"
          disabled={save.isPending}
        >
          {t("settings.save")}
        </button>
      </form>
    </div>
  )
}
