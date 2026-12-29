// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Connecting an AI model from Settings (plan M14 A3): pick a service, paste a
// key. The Admin page keeps the model chain and everything else.

import { useState, type FormEvent } from "react"
import { Link } from "@tanstack/react-router"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import type { AiConnectionRequest, AiConnectionResponse } from "@app/contracts"
import { ConfirmAction } from "@/components/confirm-action"
import { aiProblem } from "@/features/clipper/status"
import { errorText, useLocale, useT } from "@/i18n"
import { aiApi } from "./api"

const SERVICES = {
  Claude: { protocol: "claude", url: null },
  OpenAI: { protocol: "openai", url: "https://api.openai.com/v1" },
  OpenRouter: { protocol: "openai", url: "https://openrouter.ai/api/v1" },
  other: { protocol: "openai", url: null },
} as const
type Service = keyof typeof SERVICES

const field =
  "h-11 w-full rounded-thumb border border-surface-3 bg-surface px-3"

/** A name no connection has yet: names are unique, whatever their case. */
export function freeName(name: string, taken: string[]) {
  const used = new Set(taken.map((x) => x.toLowerCase()))
  let out = name
  for (let n = 2; used.has(out.toLowerCase()); n++) out = `${name} ${n}`
  return out
}

export function AiCard({
  auto,
  onAuto,
}: {
  auto: boolean
  onAuto: (on: boolean) => void
}) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const connections = useQuery({
    queryKey: ["ai-connections"],
    queryFn: aiApi.connections,
    // The test runs on a worker: poll while one is pending.
    refetchInterval: (q) =>
      q.state.data?.some((c) => c.test?.status === "PENDING") ? 2000 : false,
  })
  const models = useQuery({ queryKey: ["ai-models"], queryFn: aiApi.models })
  const refresh = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["ai-connections"] }),
      qc.invalidateQueries({ queryKey: ["ai-models"] }),
    ])
  const add = useMutation({
    mutationFn: async (v: { body: AiConnectionRequest; model: string }) => {
      const c = await aiApi.createConnection(v.body)
      try {
        const last = Math.max(0, ...(models.data ?? []).map((m) => m.priority))
        await aiApi.createModel({
          connectionId: c.id,
          model: v.model || null,
          priority: Math.min(99, last + 1),
        })
      } catch (err) {
        await aiApi.removeConnection(c.id) // a key without a model does nothing
        throw err
      }
      await aiApi.testConnection(c.id)
    },
    onSuccess: () => setAdding(false),
    onError: (err) => toast.error(errorText(err, locale)),
    onSettled: refresh,
  })
  if (!connections.data || !models.data) return null
  const list = connections.data
  const first = Math.min(
    ...models.data.filter((m) => m.enabled).map((m) => m.priority)
  )
  return (
    <section className="nc-card grid gap-4">
      <div>
        <h2 className="font-semibold">{t("settings.ai")}</h2>
        <p className="text-sm text-text-muted">{t("settings.aiHint")}</p>
      </div>
      {list.length > 0 && (
        <ul className="grid gap-3">
          {list.map((c) => (
            <Connection
              key={c.id}
              c={c}
              backup={
                !models.data.some(
                  (m) =>
                    m.connectionId === c.id && m.enabled && m.priority === first
                )
              }
              onChanged={refresh}
            />
          ))}
        </ul>
      )}
      {list.length === 0 || adding ? (
        <AddForm
          taken={list.map((c) => c.name)}
          busy={add.isPending}
          onSubmit={(body, model) => add.mutate({ body, model })}
          onCancel={list.length > 0 ? () => setAdding(false) : undefined}
        />
      ) : (
        <button
          type="button"
          className="nc-pill justify-self-start"
          onClick={() => setAdding(true)}
        >
          {t("ai.addBackup")}
        </button>
      )}
      {list.length > 0 && (
        <label className="flex items-center gap-3 text-sm">
          <input
            type="checkbox"
            checked={auto}
            onChange={(e) => onAuto(e.target.checked)}
          />
          {t("settings.llmMoments")}
        </label>
      )}
      <Link
        to="/admin/administration/ai-provider"
        className="justify-self-start text-sm text-mint-text"
      >
        {t("settings.aiOpen")}
      </Link>
    </section>
  )
}

function Connection({
  c,
  backup,
  onChanged,
}: {
  c: AiConnectionResponse
  backup: boolean
  onChanged: () => Promise<unknown>
}) {
  const t = useT()
  const locale = useLocale()
  const [editing, setEditing] = useState(false)
  const act = useMutation({
    mutationFn: (fn: () => Promise<unknown>) => fn(),
    onError: (err) => toast.error(errorText(err, locale)),
    onSettled: onChanged,
  })
  const problem = aiProblem(c.test?.error ?? null)
  const status = c.test?.status
  return (
    <li className="grid gap-3 rounded-thumb border border-surface-3 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{c.name}</span>
        {c.keyHint && (
          <span className="font-mono text-xs text-text-muted">{c.keyHint}</span>
        )}
        {backup && (
          <span className="text-xs text-text-muted">{t("ai.backup")}</span>
        )}
        <span aria-live="polite" className="ml-auto">
          {status && (
            <span
              className={`nc-tag ${status === "OK" ? "nc-tag--ok" : status === "FAILED" ? "nc-tag--bad" : "nc-tag--run"}`}
            >
              {t(`ai.test.${status}`)}
            </span>
          )}
        </span>
      </div>
      {status === "FAILED" && (
        <p
          className="text-sm break-words text-coral-text"
          title={c.test?.error ?? undefined}
        >
          {problem ? t(problem) : c.test?.error}
        </p>
      )}
      {editing ? (
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            const apiKey = String(
              new FormData(e.currentTarget).get("apiKey")
            ).trim()
            act.mutate(
              async () => {
                await aiApi.updateConnection(c.id, {
                  name: c.name,
                  protocol: c.protocol,
                  baseUrl: c.baseUrl,
                  apiKey,
                })
                await aiApi.testConnection(c.id)
              },
              { onSuccess: () => setEditing(false) }
            )
          }}
        >
          <input
            name="apiKey"
            type="password"
            required
            autoFocus
            autoComplete="off"
            maxLength={500}
            aria-label={t("ai.key")}
            placeholder={t("ai.keyNew")}
            className={`${field} min-w-48 flex-1`}
          />
          <button
            type="submit"
            className="nc-btn-primary"
            disabled={act.isPending}
          >
            {t("ai.save")}
          </button>
          <button
            type="button"
            className="nc-pill"
            onClick={() => setEditing(false)}
          >
            {t("common.cancel")}
          </button>
        </form>
      ) : (
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className="nc-pill h-9 text-[13px] disabled:opacity-50"
            disabled={act.isPending || status === "PENDING"}
            onClick={() => act.mutate(() => aiApi.testConnection(c.id))}
          >
            {t("ai.testAgain")}
          </button>
          <button
            type="button"
            className="nc-pill h-9 text-[13px]"
            onClick={() => setEditing(true)}
          >
            {t("ai.changeKey")}
          </button>
          <ConfirmAction
            trigger={
              <button
                type="button"
                className="nc-pill h-9 text-[13px] text-coral-text"
              >
                {t("run.delete")}
              </button>
            }
            title={t("ai.delete.title", { name: c.name })}
            description={t("ai.delete.desc")}
            confirmLabel={t("run.delete")}
            onConfirm={() => act.mutate(() => aiApi.removeConnection(c.id))}
          />
        </div>
      )}
    </li>
  )
}

function AddForm({
  taken,
  busy,
  onSubmit,
  onCancel,
}: {
  taken: string[]
  busy: boolean
  onSubmit: (body: AiConnectionRequest, model: string) => void
  onCancel?: () => void
}) {
  const t = useT()
  const [service, setService] = useState<Service>("Claude")
  const preset = SERVICES[service]
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const get = (k: string) => String(form.get(k) ?? "").trim()
    const apiKey = get("apiKey")
    onSubmit(
      {
        name: freeName(
          service === "other" ? t("ai.service.otherName") : service,
          taken
        ),
        protocol: preset.protocol,
        baseUrl: preset.url ?? (get("baseUrl") || null),
        ...(apiKey && { apiKey }),
      },
      get("model")
    )
  }
  return (
    <form onSubmit={submit} className="grid gap-4 sm:grid-cols-2">
      <label className="grid gap-2 text-sm">
        {t("ai.service")}
        <select
          value={service}
          onChange={(e) => setService(e.target.value as Service)}
          className={field}
        >
          {(Object.keys(SERVICES) as Service[]).map((s) => (
            <option key={s} value={s}>
              {s === "other" ? t("ai.service.other") : s}
            </option>
          ))}
        </select>
      </label>
      <label className="grid gap-2 text-sm">
        {t(service === "other" ? "ai.keyOptional" : "ai.key")}
        <input
          name="apiKey"
          type="password"
          required={service !== "other"}
          autoComplete="off"
          maxLength={500}
          className={field}
        />
      </label>
      {service === "other" && (
        <label className="grid gap-2 text-sm">
          {t("ai.url")}
          <input
            name="baseUrl"
            type="url"
            required
            maxLength={500}
            placeholder="http://localhost:11434/v1"
            className={field}
          />
        </label>
      )}
      {preset.protocol === "openai" && (
        <label className="grid gap-2 text-sm">
          {t("ai.model")}
          <input name="model" required maxLength={200} className={field} />
        </label>
      )}
      <p className="text-sm text-text-muted sm:col-span-2">{t("ai.privacy")}</p>
      <div className="flex flex-wrap gap-2 sm:col-span-2">
        <button type="submit" className="nc-btn-primary" disabled={busy}>
          {t("ai.save")}
        </button>
        {onCancel && (
          <button type="button" className="nc-pill" onClick={onCancel}>
            {t("common.cancel")}
          </button>
        )}
      </div>
    </form>
  )
}
