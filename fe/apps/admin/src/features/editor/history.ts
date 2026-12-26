// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Undo / redo for the editor. Every draft is a new object (nothing is changed
// in place), so a step is just the previous draft. Quick runs of the same kind
// of edit (a drag, typing a word) count as one step.

import type { ClipRecipe, Segment } from "@app/contracts"

export interface Draft {
  /** The opened version with every edit but the cuts (edits.ts). */
  base: ClipRecipe
  /** Source time (model.ts). */
  segs: Segment[]
  /** Extra part boundaries in base time ("split here"). */
  splits: number[]
  /** `base` before any edit: what "reset" and fixed captions compare with. */
  orig: ClipRecipe
}

export interface History {
  past: Draft[]
  now: Draft
  future: Draft[]
  tag?: string
  at?: number
}

const LIMIT = 100
const MERGE_MS = 800

export const start = (now: Draft): History => ({ past: [], now, future: [] })

/** `next` as the current draft; within MERGE_MS of an edit with the same tag it replaces that step. */
export function push(
  h: History,
  next: Draft,
  tag?: string,
  at = Date.now()
): History {
  if (next === h.now) return h
  if (tag && h.tag === tag && at - (h.at ?? 0) < MERGE_MS)
    return { ...h, now: next, at }
  return {
    past: [...h.past, h.now].slice(-LIMIT),
    now: next,
    future: [],
    tag,
    at,
  }
}

export const undo = (h: History): History =>
  h.past.length
    ? {
        past: h.past.slice(0, -1),
        now: h.past[h.past.length - 1],
        future: [h.now, ...h.future],
      }
    : h

export const redo = (h: History): History =>
  h.future.length
    ? { past: [...h.past, h.now], now: h.future[0], future: h.future.slice(1) }
    : h
