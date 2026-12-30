// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { z } from "zod"
import type { ClipRecipe } from "./recipe.generated"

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

/** Caption presets of the engine (core/captions STYLES). */
export const CAPTION_STYLES = ["karaoke-tebal", "bersih", "kotak"] as const
export const ASPECTS = ["9:16", "1:1", "16:9", "4:5"] as const
/** How faces are framed (plan M8 A3). `stack` needs a portrait ratio; elsewhere it follows the speaker. */
export const LAYOUTS = ["auto", "speaker", "stack", "full"] as const
export type Layout = (typeof LAYOUTS)[number]

export const WATERMARK_ANCHORS = [
  "top_left",
  "top_center",
  "top_right",
  "center_left",
  "center",
  "center_right",
  "bottom_left",
  "bottom_center",
  "bottom_right",
] as const

/** An uploaded image and its place on the video (D60). */
export interface ClipWatermark {
  /** WatermarkImage id */
  asset: string
  anchor: (typeof WATERMARK_ANCHORS)[number]
  /** Share of the frame width, 0.05 to 0.6 */
  width: number
  /** 0.1 to 1 */
  opacity: number
}

/** GET, POST /watermarks */
export interface WatermarkImage {
  id: string
  name: string
  sizeBytes: number
  createdAt: string
  /** Signed */
  url: string
}
export const WATERMARK_MAX_BYTES = 5 * 2 ** 20

export interface RunSettings {
  clips: number
  minMs: number
  maxMs: number
  aspect: (typeof ASPECTS)[number]
  style: string
  /** "" on runs made before layouts existed (treated as auto) */
  layout: Layout | ""
  /** null = detect automatically */
  language: string | null
  /** The install's default when the run was made; goes on every new clip. */
  watermark: ClipWatermark | null
  /** Cut silent pauses and "um" from every new clip (D63). */
  tighten: boolean
  /** Open every new clip with the suggested sentence (D63). */
  hook: boolean
}
export type ClipDefaults = RunSettings

/** PRD 4.0 defaults, used when the install's defaults are not readable. */
export const DEFAULT_RUN_SETTINGS: RunSettings = {
  clips: 10,
  minMs: 30_000,
  maxMs: 60_000,
  aspect: "9:16",
  style: "karaoke-tebal",
  layout: "auto",
  language: null,
  watermark: null,
  tighten: false,
  hook: false,
}

/** Settings sent to POST /runs and /runs/:id/rerun; "auto" clears the language. */
export type RunSettingsRequest = Partial<
  Omit<RunSettings, "language" | "watermark" | "tighten" | "hook"> & {
    language: string
  }
>
export type RunCreateRequest = RunSettingsRequest & { sourceId: string }

export const RUN_STATUSES = [
  "QUEUED",
  "PREPARING",
  "TRANSCRIBING",
  "ANALYZING",
  "SELECTING",
  "RENDERING",
  "DONE",
  "DONE_WITH_WARNINGS",
  "FAILED",
  "CANCELING",
  "CANCELED",
] as const
export type RunStatus = (typeof RUN_STATUSES)[number]
export type RunGroup = "active" | "done" | "failed" | "canceled"

export interface RunWarning {
  code: string
  message: string
}

export interface RunResponse {
  id: string
  ownerId: string
  sourceId: string
  analysisId: string | null
  settings: RunSettings
  status: RunStatus
  warnings: RunWarning[]
  error: string | null
  createdAt: string
  startedAt: string | null
  finishedAt: string | null
  parentRunId: string | null
}

export interface RunSummary extends RunResponse {
  sourceName: string | null
  sourceKind: "UPLOAD" | "URL"
  sourceDurationMs: number | null
  clipsReady: number
  clipsTotal: number
}

export type StageKey =
  "download" | "prepare" | "transcribe" | "analyze" | "select" | "render"

export interface StageView {
  key: StageKey
  /** queued: its turn, but no worker has it yet. */
  status: "done" | "running" | "queued" | "waiting"
  progress: number
  done: number
  total: number
}

export interface ClipView {
  id: string
  rank: number
  startMs: number
  endMs: number
  score: number
  title: string
  reason: string
  hashtags: string[]
  method: string
  /** Adapter name of the LLM that picked the moment ("claude:MODEL", "openai:MODEL@URL"); null: heuristics. */
  model: string | null
  recipe: unknown
  status: "PENDING" | "RENDERING" | "READY" | "FAILED"
  durationMs: number | null
  sizeBytes: number | null
  warnings: RunWarning[]
  error: string | null
  videoUrl: string | null
  srtUrl: string | null
  /** Active recipe version (M11); every editor save adds one. */
  version: number
  /** Edited since its last render; `title` is the draft's. */
  hasDraft: boolean
  /** Of the render running now, 0..1. */
  progress: number
  /** What to post it with, by the connected AI model (M14); kept while a rewrite is pending or failed. */
  text: ClipText | null
  textStatus: "NONE" | "PENDING" | "READY" | "FAILED"
  textError: string | null
  /** The sentence suggested to open with (M15), source time; null: none fits, or an engine before 1.7. */
  hook: { start_ms: number; end_ms: number; text: string } | null
}

export interface ClipText {
  titles: string[]
  caption: string
  hashtags: string[]
  model: string
}

/** What the editor autosaves. */
export interface ClipDraft {
  recipe: ClipRecipe
  /** The recipe over the segments it was edited on: parts cut out keep their edits here. */
  base: ClipRecipe
}

/** PUT /runs/:id/clips/:clipId/draft */
export interface DraftSaved {
  rev: number
  hasDraft: boolean
}

/** GET /runs/:id/clips/:clipId/editor */
export interface EditorView {
  clip: ClipView
  runId: string
  layout: string
  /** The active version still waits for recipe.refit (new parts get camera and captions). */
  refit: boolean
  /** An online worker can run recipe.refit (engine 1.3 or newer). */
  refitWorkers: boolean
  /** Signed URLs of the run's analysis: 720p proxy, word transcript (source time), faces. */
  proxyUrl: string
  transcriptUrl: string
  facesUrl: string
  /** Sound level, to find pauses. */
  signalsUrl: string
  recipe: ClipRecipe
  draft: ClipDraft | null
  draftRev: number
  /** An online worker draws watermarks (engine 1.5 or newer). */
  watermarkWorkers: boolean
  /** An online worker plays opening hooks (engine 1.7 or newer). */
  hookWorkers: boolean
}

export interface ClipVersion {
  version: number
  refit: boolean
  createdBy: string | null
  createdByName: string | null
  createdAt: string
  recipe?: ClipRecipe
}

export interface BundleView {
  status: "NONE" | "PENDING" | "READY" | "FAILED"
  url: string | null
}

export interface RunView extends RunResponse {
  sourceName: string | null
  sourceKind: "UPLOAD" | "URL"
  sourceDurationMs: number | null
  /** The source picture in pixels; 0 until the first clip exists. */
  sourceWidth: number
  sourceHeight: number
  progress: number
  stages: StageView[]
  clips: ClipView[]
  bundle: BundleView
  /** An AI model is connected, so clip texts can be written. */
  aiReady: boolean
}
