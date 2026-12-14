// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute } from "@tanstack/react-router"
import { PermissionsPage } from "@/features/roles/permissions-page"

export const Route = createFileRoute("/admin/administration/permissions")({
  component: PermissionsPage,
})
