// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute } from "@tanstack/react-router"
import { ApiKeysPage } from "@/features/integrations/api-keys-page"

export const Route = createFileRoute("/admin/administration/api-keys")({
  component: ApiKeysPage,
})
