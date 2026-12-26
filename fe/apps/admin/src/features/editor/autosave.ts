// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Saves the latest value a moment after the last change, one request at a time.

export type SaveState = "saved" | "saving" | "error"

export function autosaver<T>(
  send: (v: T) => Promise<void>,
  onState: (s: SaveState) => void,
  wait = 800
) {
  let next: { v: T } | null = null
  let running: Promise<boolean> | null = null
  let timer: ReturnType<typeof setTimeout> | undefined

  const run = async () => {
    while (next) {
      const cur: { v: T } = next
      next = null
      try {
        await send(cur.v)
      } catch {
        next ??= cur // kept for the next change or flush
        onState("error")
        return false
      }
    }
    onState("saved")
    return true
  }
  /** Sends what is waiting now; false when it could not be saved. */
  const flush = (): Promise<boolean> => {
    clearTimeout(timer)
    if (!next && !running) return Promise.resolve(true)
    onState("saving")
    running ??= run().finally(() => (running = null))
    return running
  }
  return {
    set(v: T) {
      next = { v }
      onState("saving")
      clearTimeout(timer)
      timer = setTimeout(() => void flush(), wait)
    },
    flush,
    pending: () => !!next || !!running,
  }
}
