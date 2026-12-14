// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import { parseFrames } from "./run-stream"

describe("parseFrames", () => {
  it("parses run events, pings, retry and partial frames", () => {
    const { frames, rest } = parseFrames(
      'retry: 2000\nevent: run\ndata: {"id":"a"}\n\n: ping\n\nevent: run\ndata: {"id'
    )
    expect(frames).toEqual([{ event: "run", data: '{"id":"a"}', retry: 2000 }])
    expect(rest).toBe('event: run\ndata: {"id')
    const next = parseFrames(rest + '":"b"}\n\n')
    expect(next.frames[0]).toEqual({ event: "run", data: '{"id":"b"}' })
    expect(next.rest).toBe("")
  })
  it("joins multi-line data and handles CRLF", () => {
    expect(parseFrames("data: a\r\ndata: b\r\n\r\n").frames).toEqual([
      { event: "message", data: "a\nb" },
    ])
  })
})
