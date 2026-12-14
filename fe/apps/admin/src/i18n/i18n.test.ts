// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { describe, expect, it } from "vitest"
import { ApiError } from "@/lib/api-client"
import { en } from "./en"
import { id } from "./id"
import { errorText, fmtBytes, fmtDuration, fmtNumber, translate } from "."

describe("i18n", () => {
  it("has the same keys and placeholders in every language", () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(id).sort())
    const vars = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort()
    for (const k of Object.keys(id) as (keyof typeof id)[])
      expect(vars(en[k]), k).toEqual(vars(id[k]))
  })

  it("interpolates", () => {
    expect(translate("en", "worker.card.online", { count: 2 })).toBe("2 online")
  })

  it("formats numbers, bytes and durations", () => {
    expect(fmtNumber("id", 25000)).toBe("25.000")
    expect(fmtBytes("id", 1.8 * 2 ** 30)).toBe("1,8 GB")
    expect(fmtBytes("en", 1.8 * 2 ** 30)).toBe("1.8 GB")
    expect(fmtBytes("en", 512)).toBe("512 B")
    expect(fmtDuration(5_530_000)).toBe("1:32:10")
    expect(fmtDuration(45_000)).toBe("0:45")
  })

  it("prefers the Indonesian API message in id", () => {
    const err = new ApiError(400, "BAD", "Bad", "Salah")
    expect(errorText(err, "id")).toBe("Salah")
    expect(errorText(err, "en")).toBe("Bad")
  })
})
