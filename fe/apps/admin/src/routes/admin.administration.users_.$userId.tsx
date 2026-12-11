// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute } from "@tanstack/react-router"
import { UserDetailPage } from "@/features/users/user-detail-page"

export const Route = createFileRoute("/admin/administration/users_/$userId")({
  component: UserDetailPage,
})
