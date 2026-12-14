// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import type { RunView } from "@app/contracts"
import { getAccessToken, setAccessToken } from "@/lib/token-store"
import { refreshSession } from "@/lib/refresh-session"
import { runsApi } from "./api"

// Live run progress (PRD 6.5): Server-Sent Events read with fetch, because
// EventSource cannot send the bearer token. Polling is the fallback.

const API_BASE_URL = import.meta.env.VITE_API_BASE_URL || "/api/v1"

export interface Frame {
  event: string
  data: string
  retry?: number
}

/** Splits buffered SSE text into complete frames; returns the unparsed rest. */
export function parseFrames(buf: string): { frames: Frame[]; rest: string } {
  const frames: Frame[] = []
  const blocks = buf.replace(/\r\n/g, "\n").split("\n\n")
  const rest = blocks.pop() ?? ""
  for (const block of blocks) {
    const f: Frame = { event: "message", data: "" }
    const data: string[] = []
    for (const line of block.split("\n")) {
      if (!line || line.startsWith(":")) continue
      const i = line.indexOf(":")
      const field = i < 0 ? line : line.slice(0, i)
      const value = i < 0 ? "" : line.slice(i + 1).replace(/^ /, "")
      if (field === "event") f.event = value
      else if (field === "data") data.push(value)
      else if (field === "retry" && /^\d+$/.test(value)) f.retry = +value
    }
    f.data = data.join("\n")
    if (f.data || f.retry !== undefined) frames.push(f)
  }
  return { frames, rest }
}

async function open(id: string, signal: AbortSignal) {
  const go = (tok: string | null) =>
    fetch(`${API_BASE_URL}/runs/${id}/events`, {
      credentials: "include",
      headers: tok ? { Authorization: `Bearer ${tok}` } : {},
      signal,
    })
  let res = await go(getAccessToken())
  if (res.status === 401) {
    const s = await refreshSession()
    if (!s) throw new Error("session expired")
    setAccessToken(s.accessToken)
    res = await go(s.accessToken)
  }
  if (!res.ok || !res.body) throw new Error(`events: ${res.status}`)
  return res.body
}

/**
 * Follows a run: every `run` event replaces the ["run", id] query data.
 * Streams end every ~50 s by design; the loop reconnects. After three
 * failures in a row it gives up and the query polls every 3 s instead.
 */
export function useRunStream(id: string) {
  const qc = useQueryClient()
  const query = useQuery({
    queryKey: ["run", id],
    queryFn: () => runsApi.get(id),
    refetchInterval: (q) => (q.state.data && streamDead.has(id) ? 3000 : false),
  })
  useEffect(() => {
    const ctl = new AbortController()
    streamDead.delete(id)
    void (async () => {
      let failures = 0
      let wait = 2000
      while (!ctl.signal.aborted && failures < 3) {
        try {
          const body = await open(id, ctl.signal)
          const reader = body.pipeThrough(new TextDecoderStream()).getReader()
          let buf = ""
          for (;;) {
            const { value, done } = await reader.read()
            if (done) break
            const { frames, rest } = parseFrames(buf + value)
            buf = rest
            for (const f of frames) {
              if (f.retry) wait = f.retry
              if (f.event === "run" && f.data) {
                qc.setQueryData(["run", id], JSON.parse(f.data) as RunView)
                failures = 0
              }
            }
          }
        } catch {
          if (ctl.signal.aborted) return
          failures++
        }
        await new Promise((r) => setTimeout(r, wait * Math.max(1, failures)))
      }
      if (!ctl.signal.aborted) {
        streamDead.add(id)
        void qc.invalidateQueries({ queryKey: ["run", id] })
      }
    })()
    return () => ctl.abort()
  }, [id, qc])
  return query
}

// Runs whose stream gave up; their query polls instead.
const streamDead = new Set<string>()
