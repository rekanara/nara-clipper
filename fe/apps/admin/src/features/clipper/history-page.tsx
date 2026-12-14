// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useState } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import type { RunGroup } from "@app/contracts"
import { fmtDateTime, fmtDuration, useLocale, useT } from "@/i18n"
import { runsApi } from "./api"
import { RunTag } from "./run-tag"

const FILTERS = ["all", "active", "done", "failed", "canceled"] as const
type Filter = (typeof FILTERS)[number]
const LIMIT = 20

export function HistoryPage({ view }: { view?: "active" | "done" }) {
  const t = useT()
  const locale = useLocale()
  const navigate = useNavigate()
  const [filter, setFilter] = useState<Filter>(view ?? "all")
  const [page, setPage] = useState(1)
  const status: RunGroup | undefined = filter === "all" ? undefined : filter

  // Proses / Hasil in the sidebar open the latest run of that group.
  const latest = useQuery({
    queryKey: ["runs", view, 1],
    queryFn: () => runsApi.list({ status: view, limit: 1 }),
    enabled: view !== undefined,
  })
  const target = latest.data?.data[0]?.id
  useEffect(() => {
    if (target)
      void navigate({
        to: "/app/runs/$id",
        params: { id: target },
        replace: true,
      })
  }, [target, navigate])

  const runs = useQuery({
    queryKey: ["runs", status ?? "all", page],
    queryFn: () => runsApi.list({ status, page, limit: LIMIT }),
    placeholderData: keepPreviousData,
  })
  const meta = runs.data?.meta

  if (view && (latest.isLoading || target)) return null

  return (
    <div className="grid gap-5">
      <h1 className="font-heading text-4xl font-bold tracking-tight">
        {t("nav.history")}
      </h1>
      <div
        className="flex flex-wrap gap-2"
        role="group"
        aria-label={t("history.filter")}
      >
        {FILTERS.map((f) => (
          <button
            key={f}
            type="button"
            className="nc-pill"
            aria-pressed={filter === f}
            onClick={() => {
              setFilter(f)
              setPage(1)
            }}
          >
            {t(`history.filter.${f}`)}
          </button>
        ))}
      </div>
      <div className="overflow-x-auto rounded-panel bg-surface">
        <table className="w-full text-sm">
          <thead className="text-left">
            <tr className="nc-label">
              <th className="px-5 py-3 font-normal">{t("history.source")}</th>
              <th className="px-5 py-3 font-normal">{t("history.duration")}</th>
              <th className="px-5 py-3 font-normal">{t("history.status")}</th>
              <th className="px-5 py-3 font-normal">{t("history.clipsCol")}</th>
              <th className="px-5 py-3 font-normal">{t("history.created")}</th>
            </tr>
          </thead>
          <tbody>
            {runs.data?.data.map((r) => (
              <tr
                key={r.id}
                className="border-t border-line hover:bg-surface-2"
              >
                <td className="max-w-[320px] truncate px-5 py-3">
                  <Link
                    to="/app/runs/$id"
                    params={{ id: r.id }}
                    className="font-medium"
                  >
                    {r.sourceName ?? t("run.untitled")}
                  </Link>
                </td>
                <td className="px-5 py-3 tabular-nums">
                  {r.sourceDurationMs != null
                    ? fmtDuration(r.sourceDurationMs)
                    : "—"}
                </td>
                <td className="px-5 py-3">
                  <RunTag status={r.status} />
                </td>
                <td className="px-5 py-3 tabular-nums">
                  {r.clipsReady}/{r.clipsTotal}
                </td>
                <td className="px-5 py-3 text-text-muted">
                  {fmtDateTime(locale, r.createdAt)}
                </td>
              </tr>
            ))}
            {runs.data?.data.length === 0 && (
              <tr>
                <td
                  colSpan={5}
                  className="px-5 py-8 text-center text-text-muted"
                >
                  {t("history.empty")}{" "}
                  <Link to="/app/new" className="text-mint-text">
                    {t("nav.new")}
                  </Link>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {meta && meta.totalPages > 1 && (
        <div className="flex items-center justify-end gap-2 text-sm">
          <span className="mr-auto text-text-muted">
            {t("history.page", { page: meta.page, pages: meta.totalPages })}
          </span>
          <button
            type="button"
            className="nc-pill"
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t("history.prev")}
          </button>
          <button
            type="button"
            className="nc-pill"
            disabled={page >= meta.totalPages}
            onClick={() => setPage(page + 1)}
          >
            {t("history.next")}
          </button>
        </div>
      )}
    </div>
  )
}
