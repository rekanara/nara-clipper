// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { useAuth } from "./auth-context"

export function usePermission(resource: string, action: string): boolean {
  return useAuth().can(resource, action)
}
