// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedRequest } from "@/lib/authed-request"
import type {
  ClipRecipe,
  ClipVersion,
  ClipView,
  EditorView,
} from "@app/contracts"
import type { FaceTrack } from "./edits"

const base = (runId: string, clipId: string) => `/runs/${runId}/clips/${clipId}`

export const editorApi = {
  get: (runId: string, clipId: string) =>
    authedRequest<EditorView>(`${base(runId, clipId)}/editor`),
  /** `version` is the version the edit started from (409 CLIP_VERSION_CONFLICT if newer exists). */
  save: (runId: string, clipId: string, version: number, recipe: ClipRecipe) =>
    authedRequest<ClipView, { version: number; recipe: ClipRecipe }>(
      `${base(runId, clipId)}/recipe`,
      { method: "PUT", body: { version, recipe } }
    ),
  versions: (runId: string, clipId: string) =>
    authedRequest<ClipVersion[]>(`${base(runId, clipId)}/versions`),
  version: (runId: string, clipId: string, v: number) =>
    authedRequest<ClipVersion>(`${base(runId, clipId)}/versions/${v}`),
  /** Saves version `v` again as a new version; `version` as in save. */
  restore: (runId: string, clipId: string, version: number, v: number) =>
    authedRequest<ClipView, { version: number }>(
      `${base(runId, clipId)}/versions/${v}/restore`,
      { method: "POST", body: { version } }
    ),
}

/** A transcript word in source time (engine transcript.json). */
export interface SourceWord {
  t0_ms: number
  t1_ms: number
  text: string
}

/** transcript.json from its signed URL, as paragraphs of words. */
export async function fetchTranscript(url: string): Promise<SourceWord[][]> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`transcript: ${res.status}`)
  const t = (await res.json()) as { segments: { words: SourceWord[] }[] }
  return t.segments.map((s) => s.words.filter((w) => w.text.trim()))
}

/** faces.json from its signed URL: face tracks in source time. */
export async function fetchFaces(url: string): Promise<FaceTrack[]> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`faces: ${res.status}`)
  return ((await res.json()) as { tracks: FaceTrack[] }).tracks
}
