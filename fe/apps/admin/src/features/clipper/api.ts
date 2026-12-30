// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedPage, authedRequest, fileForm, qs } from "@/lib/authed-request"
import type {
  BundleView,
  ClipView,
  ClipWatermark,
  RunCreateRequest,
  RunGroup,
  RunResponse,
  RunSettingsRequest,
  RunSummary,
  RunView,
  WatermarkImage,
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
      quiet: true,
      body,
      headers: idem(key),
    }),
  rerun: (id: string, body: RunSettingsRequest, key: string) =>
    authedRequest<RunResponse, RunSettingsRequest>(`/runs/${id}/rerun`, {
      method: "POST",
      quiet: true,
      body,
      headers: idem(key),
    }),
  cancel: (id: string) =>
    authedRequest<RunResponse>(`/runs/${id}/cancel`, {
      method: "POST",
      quiet: true,
    }),
  remove: (id: string) =>
    authedRequest<void>(`/runs/${id}`, { method: "DELETE", quiet: true }),
  bundle: (id: string) =>
    authedRequest<BundleView>(`/runs/${id}/bundle`, {
      method: "POST",
      quiet: true,
    }),
  clips: (id: string) => authedRequest<ClipView[]>(`/runs/${id}/clips`),
  retryClip: (clipId: string) =>
    authedRequest<ClipView>(`/run-clips/${clipId}/retry`, {
      method: "POST",
      quiet: true,
    }),
  removeClip: (id: string, clipId: string) =>
    authedRequest<void>(`/runs/${id}/clips/${clipId}`, {
      method: "DELETE",
      quiet: true,
    }),
  /** New titles, caption and hashtags; they arrive on the clip later. */
  writeText: (id: string, clipId: string) =>
    authedRequest<ClipView>(`/runs/${id}/clips/${clipId}/text`, {
      method: "POST",
      quiet: true,
    }),
  /** One watermark on several clips, as drafts; null takes it off. */
  watermark: (id: string, clipIds: string[], watermark: ClipWatermark | null) =>
    authedRequest<void, { clipIds: string[]; watermark: ClipWatermark | null }>(
      `/runs/${id}/watermark`,
      {
        method: "POST",
        quiet: true,
        body: { clipIds, watermark },
      }
    ),
}

export const watermarksApi = {
  list: () => authedRequest<WatermarkImage[]>("/watermarks"),
  upload: (file: File) =>
    authedRequest<WatermarkImage, FormData>("/watermarks", {
      method: "POST",
      quiet: true,
      body: fileForm(file),
    }),
}
