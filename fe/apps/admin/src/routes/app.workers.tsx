// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { ClipperWorkersPage } from "@/features/clipper/workers-page"

export const Route = createFileRoute("/app/workers")({
  component: ClipperWorkersPage,
})
