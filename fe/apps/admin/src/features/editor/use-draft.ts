// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState } from "react"
import type { ClipDraft, EditorView } from "@app/contracts"
import { ApiError } from "@/lib/api-client"
import { editorApi } from "./api"
import { autosaver, type SaveState } from "./autosave"

/** Keeps the clip's draft on the server in step with the editor. */
export function useDraft(view: EditorView, onConflict: (e: ApiError) => void) {
  const [state, setState] = useState<SaveState>("saved")
  const [hasDraft, setHasDraft] = useState(!!view.draft)
  const [version, setVersion] = useState(view.clip.version)
  const [link] = useState(() => {
    // What the server holds: the next save starts from it.
    const seen = { version: view.clip.version, rev: view.draftRev }
    let conflicted = false
    const saver = autosaver<ClipDraft>(async (d) => {
      if (conflicted) throw new Error("conflict")
      try {
        const out = await editorApi.draft(view.runId, view.clip.id, {
          ...d,
          ...seen,
        })
        seen.rev = out.rev
        setHasDraft(out.hasDraft)
      } catch (err) {
        if (err instanceof ApiError && err.code === "CLIP_VERSION_CONFLICT") {
          conflicted = true
          onConflict(err)
        }
        throw err
      }
    }, setState)
    return { saver, seen }
  })
  const { saver, seen } = link
  return {
    state,
    hasDraft,
    version,
    pending: saver.pending,
    flush: saver.flush,
    save(d: ClipDraft) {
      setHasDraft(true)
      saver.set(d)
    },
    /** The draft became version `v`. */
    rendered(v: number) {
      Object.assign(seen, { version: v, rev: 0 })
      setVersion(v)
      setHasDraft(false)
    },
  }
}
