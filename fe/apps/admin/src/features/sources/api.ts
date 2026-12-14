// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedPage, authedRequest, qs } from "@/lib/authed-request"
import type {
  CreatedSourceResponse,
  PartUrlResponse,
  SourceFromUrlRequest,
  SourceResponse,
  StartUploadRequest,
  StartUploadResponse,
  UploadProgressResponse,
  UploadResponse,
} from "@app/contracts"

export const uploadsApi = {
  start: (body: StartUploadRequest) =>
    authedRequest<StartUploadResponse, StartUploadRequest>("/uploads", {
      method: "POST",
      body,
    }),
  status: (id: string) =>
    authedRequest<UploadProgressResponse>(`/uploads/${id}`),
  partUrl: (id: string, n: number, sha256: string) =>
    authedRequest<PartUrlResponse, { sha256: string }>(
      `/uploads/${id}/parts/${n}/url`,
      { method: "POST", body: { sha256 } }
    ),
  complete: (id: string) =>
    authedRequest<UploadResponse>(`/uploads/${id}/complete`, {
      method: "POST",
    }),
  abort: (id: string) =>
    authedRequest<void>(`/uploads/${id}`, { method: "DELETE" }),
}

export const sourcesApi = {
  list: (p: { page?: number; limit?: number } = {}) =>
    authedPage<SourceResponse>(`/sources?${qs(p)}`),
  get: (id: string) => authedRequest<SourceResponse>(`/sources/${id}`),
  fromUpload: (uploadId: string) =>
    authedRequest<CreatedSourceResponse, { uploadId: string }>("/sources", {
      method: "POST",
      body: { uploadId },
    }),
  fromUrl: (body: SourceFromUrlRequest) =>
    authedRequest<CreatedSourceResponse, SourceFromUrlRequest>(
      "/sources/from-url",
      { method: "POST", body }
    ),
}
