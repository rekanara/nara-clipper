// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { authedRequest } from "@/lib/authed-request"
import type {
  ClipDraft,
  ClipVersion,
  ClipView,
  DraftSaved,
  EditorView,
} from "@app/contracts"
import type { FaceTrack } from "./edits"

const base = (runId: string, clipId: string) => `/runs/${runId}/clips/${clipId}`

export const editorApi = {
  get: (runId: string, clipId: string) =>
    authedRequest<EditorView>(`${base(runId, clipId)}/editor`),
  /** Autosave: `version` and `rev` are what the editor last saw (409 CLIP_VERSION_CONFLICT otherwise). */
  draft: (
    runId: string,
    clipId: string,
    body: ClipDraft & { version: number; rev: number }
  ) =>
    authedRequest<DraftSaved, typeof body>(`${base(runId, clipId)}/draft`, {
      method: "PUT",
      quiet: true,
      body,
    }),
  /** The draft becomes the next version and renders. */
  render: (runId: string, clipId: string, version: number) =>
    authedRequest<ClipView, { version: number }>(
      `${base(runId, clipId)}/render`,
      { method: "POST", quiet: true, body: { version } }
    ),
  versions: (runId: string, clipId: string) =>
    authedRequest<ClipVersion[]>(`${base(runId, clipId)}/versions`),
  version: (runId: string, clipId: string, v: number) =>
    authedRequest<ClipVersion>(`${base(runId, clipId)}/versions/${v}`),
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

/** signals.json (engine): sound level in dB, one value per hop. */
export interface Signals {
  hop_ms: number
  energy_db: number[]
}

export async function fetchSignals(url: string): Promise<Signals> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`signals: ${res.status}`)
  return (await res.json()) as Signals
}

/** faces.json from its signed URL: face tracks in source time. */
export async function fetchFaces(url: string): Promise<FaceTrack[]> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`faces: ${res.status}`)
  return ((await res.json()) as { tracks: FaceTrack[] }).tracks
}
