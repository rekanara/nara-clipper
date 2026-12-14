// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { SetupPage } from "@/features/setup/setup-page"

export const Route = createFileRoute("/setup")({
  component: SetupPage,
})
