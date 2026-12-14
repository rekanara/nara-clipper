// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { HistoryPage } from "@/features/clipper/history-page"

export const Route = createFileRoute("/app/runs/")({
  validateSearch: (s): { view?: "active" | "done" } =>
    s.view === "active" || s.view === "done" ? { view: s.view } : {},
  component: function Runs() {
    const { view } = Route.useSearch()
    // Remount on Proses/Hasil so the filter follows the sidebar.
    return <HistoryPage key={view ?? "all"} view={view} />
  },
})
