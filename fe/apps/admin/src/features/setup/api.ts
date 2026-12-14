// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useQuery } from "@tanstack/react-query"
import type { SetupRequest, SetupStatusResponse } from "@app/contracts"
import { apiRequest } from "@/lib/api-client"

export const setupApi = {
  status: () => apiRequest<SetupStatusResponse>("/setup"),
  create: (body: SetupRequest) =>
    apiRequest<{ email: string }, SetupRequest>("/setup", {
      method: "POST",
      body,
    }),
}

/** Install status: whether an admin exists and if Google sign-in is on. */
export function useSetupStatus() {
  return useQuery({
    queryKey: ["setup"],
    queryFn: setupApi.status,
    staleTime: 60 * 1000,
  })
}
