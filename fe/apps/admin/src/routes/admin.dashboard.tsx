// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { DashboardPage } from "@/features/dashboard/dashboard-page"

export const Route = createFileRoute("/admin/dashboard")({
  component: DashboardPage,
})
