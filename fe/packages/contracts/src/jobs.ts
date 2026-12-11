// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { z } from "zod"

export const CreateWorkerSchema = z.object({
  name: z.string().trim().min(1).max(80),
  /** Shared workers serve every workspace; super admin only. */
  shared: z.boolean().default(false),
})
export type CreateWorkerRequest = z.input<typeof CreateWorkerSchema>

export interface WorkerResponse {
  id: string
  shared: boolean
  name: string
  capabilities: Record<string, unknown> | null
  engineVersion: string | null
  status: "NEW" | "ONLINE" | "OFFLINE"
  lastSeenAt: string | null
  jobId: string | null
  createdAt: string
}

export interface CreatedWorkerResponse {
  worker: WorkerResponse
  /** Shown once; only its hash is stored. */
  token: string
}

export const JOB_STATUSES = [
  "QUEUED",
  "CLAIMED",
  "RUNNING",
  "SUCCEEDED",
  "FAILED",
  "CANCELED",
] as const
export type JobStatus = (typeof JOB_STATUSES)[number]

export interface JobQuery {
  page: number
  limit: number
  status?: JobStatus
  kind?: string
  runId?: string
}

export interface JobResponse {
  id: string
  kind: string
  priority: number
  status: JobStatus
  workerId: string | null
  leaseUntil: string | null
  runAfter: string
  attempts: number
  maxAttempts: number
  cancelRequested: boolean
  runId: string | null
  analysisId: string | null
  sourceId: string | null
  clipId: string | null
  chunkIndex: number | null
  progress: number
  errorCode: string | null
  error: string | null
  createdAt: string
  startedAt: string | null
  finishedAt: string | null
}
