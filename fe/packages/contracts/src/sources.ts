// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { z } from "zod"
import { PasswordSchema } from "./security"

/** Parts are fixed at 16 MiB so a file's composite checksum is deterministic. */
export const UPLOAD_PART_SIZE = 16 * 2 ** 20

const sha256 = z.string().regex(/^[a-f0-9]{64}$/)

export const StartUploadSchema = z.object({
  filename: z.string().trim().min(1).max(255),
  sizeBytes: z.number().int().min(1),
  /** sha256 over the concatenated raw sha256 of each 16 MiB part. */
  sha256,
})
export type StartUploadRequest = z.infer<typeof StartUploadSchema>

export const SourceFromUrlSchema = z.object({
  url: z.url().max(2048),
  rightsConfirmed: z.literal(true, {
    error: "Confirm you have the right to use this video",
  }),
})
export type SourceFromUrlRequest = z.infer<typeof SourceFromUrlSchema>

export type SourceStatus =
  | "UPLOADING"
  | "DOWNLOADING"
  | "READY"
  | "ANALYZING"
  | "ANALYZED"
  | "FAILED"
  | "ARCHIVED"

export interface SourceResponse {
  id: string
  ownerId: string
  kind: "UPLOAD" | "URL"
  status: SourceStatus
  filename: string | null
  url: string | null
  videoId: string | null
  sha256: string | null
  sizeBytes: number | null
  durationMs: number | null
  rightsConfirmedAt: string | null
  errorCode: string | null
  expiresAt: string | null
  createdAt: string
  updatedAt: string
}

export interface UploadResponse {
  id: string
  filename: string
  sizeBytes: number
  partSize: number
  partCount: number
  sha256: string
  status: "OPEN" | "COMPLETED" | "ABORTED"
  expiresAt: string
}

export interface UploadProgressResponse extends UploadResponse {
  uploadedParts: number[]
}

/** POST /uploads: a session, or the existing source with this checksum. */
export interface StartUploadResponse {
  upload: UploadResponse | null
  source: SourceResponse | null
}

export interface PartUrlResponse {
  url: string
  headers: Record<string, string>
  expiresAt: string
}

export interface CreatedSourceResponse {
  source: SourceResponse
  duplicate: boolean
}

export const AI_TASKS = ["moments"] as const
export const AI_PROTOCOLS = ["claude", "openai"] as const

/** An AI connection (decision D50). The key is never returned, only its hint. */
export const AiConnectionSchema = z.object({
  name: z.string().trim().min(1).max(80),
  protocol: z.enum(AI_PROTOCOLS),
  baseUrl: z.string().trim().max(500).nullable(),
  /** Omit to keep the stored key, "" to clear it. */
  apiKey: z.string().max(500).optional(),
})
export type AiConnectionRequest = z.infer<typeof AiConnectionSchema>

export interface AiConnectionTest {
  status: "PENDING" | "OK" | "FAILED"
  at: string | null
  ms: number | null
  model: string | null
  error: string | null
}

export interface AiConnectionResponse {
  id: string
  name: string
  protocol: (typeof AI_PROTOCOLS)[number]
  baseUrl: string | null
  hasKey: boolean
  keyHint: string | null
  test: AiConnectionTest | null
  createdAt: string
  updatedAt: string
}

/** A model chain entry: lower priority runs first, equal priorities take turns. */
export const AiModelSchema = z.object({
  connectionId: z.string().uuid(),
  task: z.enum(AI_TASKS).optional(),
  /** null: the engine default (Claude only). */
  model: z.string().trim().max(200).nullable(),
  priority: z.number().int().min(1).max(99),
  enabled: z.boolean().optional(),
})
export type AiModelRequest = z.infer<typeof AiModelSchema>

export interface AiModelResponse {
  id: string
  connectionId: string
  task: (typeof AI_TASKS)[number]
  model: string | null
  priority: number
  enabled: boolean
  lastUsedAt: string | null
  createdAt: string
}

export interface SetupCheck {
  ok: boolean
  detail?: string
}

export interface SetupStatusResponse {
  needsAdmin: boolean
  google: boolean
  checks?: Record<string, SetupCheck>
}

export const SetupSchema = z.object({
  token: z.string().trim().min(1).max(200),
  email: z.email(),
  fullName: z.string().trim().min(1).max(100),
  password: PasswordSchema,
})
export type SetupRequest = z.infer<typeof SetupSchema>
