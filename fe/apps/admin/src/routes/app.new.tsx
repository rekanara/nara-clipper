// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { NewClipPage } from "@/features/clipper/new-page"

export const Route = createFileRoute("/app/new")({
  component: NewClipPage,
})
