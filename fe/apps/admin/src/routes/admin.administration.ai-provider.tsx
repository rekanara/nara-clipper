// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { AiProviderPage } from "@/features/ai/ai-provider-page"

export const Route = createFileRoute("/admin/administration/ai-provider")({
  component: AiProviderPage,
})
