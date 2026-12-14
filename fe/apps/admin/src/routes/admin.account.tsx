// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { AccountPage } from "@/features/account/account-page"

export const Route = createFileRoute("/admin/account")({
  component: AccountPage,
})
