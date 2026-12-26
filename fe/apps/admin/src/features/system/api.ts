// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import {
  authedRequest,
} from "@/lib/authed-request"
import type {
  SystemStatus,
  SystemUpdate,
} from "@app/contracts"

export const systemApi = {
  status: () => authedRequest<SystemStatus>("/system/status"),
  update: () => authedRequest<SystemUpdate>("/system/update"),
}
