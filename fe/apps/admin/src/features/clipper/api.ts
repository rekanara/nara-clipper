// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedPage, authedRequest, qs } from "@/lib/authed-request"
import type {
  BundleView,
  ClipView,
  RunCreateRequest,
  RunGroup,
  RunResponse,
  RunSettingsRequest,
  RunSummary,
  RunView,
} from "@app/contracts"

const idem = (key: string) => ({ "Idempotency-Key": key })

export const runsApi = {
  list: (p: { page?: number; limit?: number; status?: RunGroup }) =>
    authedPage<RunSummary>(`/runs?${qs(p)}`),
  get: (id: string) => authedRequest<RunView>(`/runs/${id}`),
  /** `key` must stay the same for a resend of the same click (PRD 6.5). */
  create: (body: RunCreateRequest, key: string) =>
    authedRequest<RunResponse, RunCreateRequest>("/runs", {
      method: "POST",
      body,
      headers: idem(key),
    }),
  rerun: (id: string, body: RunSettingsRequest, key: string) =>
    authedRequest<RunResponse, RunSettingsRequest>(`/runs/${id}/rerun`, {
      method: "POST",
      body,
      headers: idem(key),
    }),
  cancel: (id: string) =>
    authedRequest<RunResponse>(`/runs/${id}/cancel`, { method: "POST" }),
  remove: (id: string) =>
    authedRequest<void>(`/runs/${id}`, { method: "DELETE" }),
  bundle: (id: string) =>
    authedRequest<BundleView>(`/runs/${id}/bundle`, { method: "POST" }),
  clips: (id: string) => authedRequest<ClipView[]>(`/runs/${id}/clips`),
  retryClip: (clipId: string) =>
    authedRequest<ClipView>(`/run-clips/${clipId}/retry`, { method: "POST" }),
}
