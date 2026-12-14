// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute } from "@tanstack/react-router"
import { WorkersPage } from "@/features/workers/workers-page"

export const Route = createFileRoute("/admin/administration/workers")({
  component: WorkersPage,
})
