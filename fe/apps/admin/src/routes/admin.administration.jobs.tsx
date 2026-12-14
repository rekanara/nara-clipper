// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { JobsPage } from "@/features/workers/jobs-page"

export const Route = createFileRoute("/admin/administration/jobs")({
  component: JobsPage,
})
