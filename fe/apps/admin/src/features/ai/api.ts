// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { authedRequest } from "@/lib/authed-request"
import type { AiProviderRequest, AiProviderResponse } from "@app/contracts"

export const aiProviderApi = {
  get: () => authedRequest<AiProviderResponse>("/ai-providers"),
  update: (body: AiProviderRequest) =>
    authedRequest<AiProviderResponse, AiProviderRequest>("/ai-providers", {
      method: "PUT",
      body,
    }),
}
