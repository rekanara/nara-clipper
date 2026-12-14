// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute } from "@tanstack/react-router"
import { NotificationsPage } from "@/features/notifications/notifications-page"

export const Route = createFileRoute("/admin/notifications")({
  component: NotificationsPage,
})
