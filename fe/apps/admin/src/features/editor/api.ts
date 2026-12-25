// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedRequest } from "@/lib/authed-request"
import type { ClipRecipe, ClipView, EditorView } from "@app/contracts"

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
