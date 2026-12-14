// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { afterEach, describe, expect, it, vi } from "vitest"
import { UPLOAD_PART_SIZE } from "@app/contracts"
import { hashParts, uploadFile } from "./upload"
import { sourcesApi, uploadsApi } from "./api"

const sha = async (b: Uint8Array<ArrayBuffer>) =>
  new Uint8Array(await crypto.subtle.digest("SHA-256", b))
const hex = (b: Uint8Array) =>
  Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("")

function memoryStorage() {
  const m = new Map<string, string>()
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    m,
  }
}

const bytes = new Uint8Array(UPLOAD_PART_SIZE + 10).map((_, i) => i % 251)
const file = () => new File([bytes], "talk.mp4", { lastModified: 1 })

afterEach(() => vi.restoreAllMocks())

describe("hashParts", () => {
  it("matches the server's composite checksum", async () => {
    const p1 = await sha(bytes.slice(0, UPLOAD_PART_SIZE))
    const p2 = await sha(bytes.slice(UPLOAD_PART_SIZE))
    const joined = new Uint8Array(64)
    joined.set(p1)
    joined.set(p2, 32)
    const got = await hashParts(file())
    expect(got.sha256).toBe(hex(await sha(joined)))
    expect(got.parts).toEqual([hex(p1), hex(p2)])
  })
})

describe("uploadFile", () => {
  it("resumes: only the missing part is uploaded", async () => {
    const storage = memoryStorage()
    const f = file()
    const { sha256 } = await hashParts(f)
    storage.setItem(`nc-upload:talk.mp4:${f.size}:1`, "u1")
    vi.spyOn(uploadsApi, "status").mockResolvedValue({
      id: "u1",
      status: "OPEN",
      sha256,
      uploadedParts: [1],
      partCount: 2,
    } as never)
    const start = vi.spyOn(uploadsApi, "start")
    const partUrl = vi
      .spyOn(uploadsApi, "partUrl")
      .mockResolvedValue({
        url: "https://s3/p",
        headers: { "X-Amz-Checksum-Sha256": "x" },
        expiresAt: "",
      })
    const put = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValue(new Response(null, { status: 200 }))
    vi.spyOn(uploadsApi, "complete").mockResolvedValue({} as never)
    vi.spyOn(sourcesApi, "fromUpload").mockResolvedValue({
      source: { id: "s1" },
      duplicate: false,
    } as never)

    const res = await uploadFile(f, { storage })
    expect(res.source.id).toBe("s1")
    expect(start).not.toHaveBeenCalled()
    expect(partUrl).toHaveBeenCalledTimes(1)
    expect(partUrl.mock.calls[0]![1]).toBe(2)
    expect(put).toHaveBeenCalledTimes(1)
    expect(storage.m.size).toBe(0)
  })

  it("skips the upload when the workspace already has the file", async () => {
    vi.spyOn(uploadsApi, "start").mockResolvedValue({
      upload: null,
      source: { id: "dup" },
    } as never)
    const partUrl = vi.spyOn(uploadsApi, "partUrl")
    const res = await uploadFile(file(), { storage: memoryStorage() })
    expect(res).toEqual({ source: { id: "dup" }, duplicate: true })
    expect(partUrl).not.toHaveBeenCalled()
  })

  it("does not retry a part storage refused", async () => {
    vi.spyOn(uploadsApi, "start").mockResolvedValue({
      upload: { id: "u2" },
      source: null,
    } as never)
    vi.spyOn(uploadsApi, "partUrl").mockResolvedValue({
      url: "https://s3/p",
      headers: {},
      expiresAt: "",
    })
    const put = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValue(new Response(null, { status: 400 }))
    await expect(
      uploadFile(file(), { storage: memoryStorage(), concurrency: 1 })
    ).rejects.toThrow("Storage refused part (400)")
    expect(put).toHaveBeenCalledTimes(1)
  })
})
