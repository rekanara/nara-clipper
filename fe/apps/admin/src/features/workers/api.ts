// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedPage, authedRequest, qs } from "@/lib/authed-request"
import type {
  CreateWorkerRequest,
  CreatedWorkerResponse,
  JobQuery,
  JobResponse,
  WorkerResponse,
} from "@app/contracts"

export const workersApi = {
  list: () => authedRequest<WorkerResponse[]>("/workers"),
  create: (body: CreateWorkerRequest) =>
    authedRequest<CreatedWorkerResponse, CreateWorkerRequest>("/workers", {
      method: "POST",
      body,
    }),
  remove: (id: string) =>
    authedRequest<void>(`/workers/${id}`, { method: "DELETE" }),
}

export const jobsApi = {
  list: (p: JobQuery) => authedPage<JobResponse>(`/jobs?${qs({ ...p })}`),
  retry: (id: string) =>
    authedRequest<void>(`/jobs/${id}/retry`, { method: "POST" }),
  cancel: (id: string) =>
    authedRequest<void>(`/jobs/${id}/cancel`, { method: "POST" }),
}
