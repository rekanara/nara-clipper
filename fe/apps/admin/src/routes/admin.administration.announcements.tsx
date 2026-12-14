// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { AnnouncementsPage } from "@/features/announcements/announcements-page"

export const Route = createFileRoute("/admin/administration/announcements")({
  component: AnnouncementsPage,
})
