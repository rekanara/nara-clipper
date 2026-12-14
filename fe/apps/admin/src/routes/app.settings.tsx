// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { ClipperSettingsPage } from "@/features/clipper/settings-page"

export const Route = createFileRoute("/app/settings")({
  component: ClipperSettingsPage,
})
