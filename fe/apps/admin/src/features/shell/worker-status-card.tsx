// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { Link } from "@tanstack/react-router"
import { useQuery } from "@tanstack/react-query"
import { workersApi } from "@/features/workers/api"
import { useT } from "@/i18n"
import { useAuth } from "@/lib/auth-context"

/** Sidebar card: how many workers are online (DESIGN §4.3). */
export function WorkerStatusCard() {
  const t = useT()
  const allowed = useAuth().can("workers", "manage")
  const workers = useQuery({
    queryKey: ["workers"],
    queryFn: workersApi.list,
    enabled: allowed,
    refetchInterval: 30_000,
  })
  if (!allowed) return null
  const online = workers.data?.filter((w) => w.status === "ONLINE").length ?? 0
  return (
    <Link
      to="/app/workers"
      className="block rounded-panel bg-surface p-4 transition-colors hover:bg-surface-2"
    >
      <div className="nc-label">{t("worker.card.title")}</div>
      <div className="mt-2 flex items-center gap-2 text-sm font-semibold">
        <span
          aria-hidden
          className={
            online > 0
              ? "size-2 rounded-full bg-mint-graphic"
              : "size-2 rounded-full bg-toggle-off"
          }
        />
        {online > 0
          ? t("worker.card.online", { count: online })
          : t("worker.card.none")}
      </div>
      <div className="mt-1 text-xs text-text-muted">
        {t("worker.card.manage")}
      </div>
    </Link>
  )
}
