// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedRequest } from "@/lib/authed-request"
import type {
  AiConnectionRequest,
  AiConnectionResponse,
  AiModelRequest,
  AiModelResponse,
} from "@app/contracts"

export const aiApi = {
  connections: () => authedRequest<AiConnectionResponse[]>("/ai-connections"),
  createConnection: (body: AiConnectionRequest) =>
    authedRequest<AiConnectionResponse, AiConnectionRequest>(
      "/ai-connections",
      {
        method: "POST",
        body,
      }
    ),
  updateConnection: (id: string, body: AiConnectionRequest) =>
    authedRequest<AiConnectionResponse, AiConnectionRequest>(
      `/ai-connections/${id}`,
      { method: "PUT", body }
    ),
  removeConnection: (id: string) =>
    authedRequest<void>(`/ai-connections/${id}`, { method: "DELETE" }),
  testConnection: (id: string) =>
    authedRequest<AiConnectionResponse>(`/ai-connections/${id}/test`, {
      method: "POST",
    }),
  models: () => authedRequest<AiModelResponse[]>("/ai-models"),
  createModel: (body: AiModelRequest) =>
    authedRequest<AiModelResponse, AiModelRequest>("/ai-models", {
      method: "POST",
      body,
    }),
  updateModel: (id: string, body: AiModelRequest) =>
    authedRequest<AiModelResponse, AiModelRequest>(`/ai-models/${id}`, {
      method: "PUT",
      body,
    }),
  removeModel: (id: string) =>
    authedRequest<void>(`/ai-models/${id}`, { method: "DELETE" }),
}
