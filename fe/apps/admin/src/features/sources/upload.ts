// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { UPLOAD_PART_SIZE, type CreatedSourceResponse } from "@app/contracts"
import { sourcesApi, uploadsApi } from "./api"

// Resumable upload straight to storage: the API only signs part URLs.
// Each part is signed with its own sha256 (storage rejects a corrupt part);
// the file checksum is sha256 over the part digests, so it can be computed
// part by part (WebCrypto has no streaming digest) and checked by the server.

const toHex = (b: ArrayBuffer) =>
  Array.from(new Uint8Array(b), (x) => x.toString(16).padStart(2, "0")).join("")

export interface Hashed {
  sha256: string
  parts: string[] // hex sha256 per part
}

export async function hashParts(
  file: Blob,
  onProgress?: (done: number, total: number) => void
): Promise<Hashed> {
  const count = Math.max(1, Math.ceil(file.size / UPLOAD_PART_SIZE))
  const raw = new Uint8Array(count * 32)
  const parts: string[] = []
  for (let i = 0; i < count; i++) {
    const slice = file.slice(i * UPLOAD_PART_SIZE, (i + 1) * UPLOAD_PART_SIZE)
    const sum = await crypto.subtle.digest("SHA-256", await slice.arrayBuffer())
    raw.set(new Uint8Array(sum), i * 32)
    parts.push(toHex(sum))
    onProgress?.(i + 1, count)
  }
  return { sha256: toHex(await crypto.subtle.digest("SHA-256", raw)), parts }
}

export type UploadPhase = "hashing" | "uploading" | "finishing"

export interface UploadOptions {
  signal?: AbortSignal
  onProgress?: (phase: UploadPhase, done: number, total: number) => void
  /** Parallel part uploads. */
  concurrency?: number
  /** Where an in-flight upload id is remembered across reloads. */
  storage?: Pick<Storage, "getItem" | "setItem" | "removeItem">
}

const resumeKey = (f: File) => `nc-upload:${f.name}:${f.size}:${f.lastModified}`

async function putPart(
  url: string,
  headers: Record<string, string>,
  body: Blob,
  signal?: AbortSignal
) {
  for (let attempt = 0; ; attempt++) {
    let res: Response | null = null
    try {
      res = await fetch(url, { method: "PUT", headers, body, signal })
    } catch (err) {
      // Network error: retry, unless cancelled or out of attempts.
      if (signal?.aborted || attempt >= 2) throw err
    }
    if (res?.ok) return
    // 4xx (bad checksum, expired signature) will not fix itself.
    if (res && (res.status < 500 || attempt >= 2))
      throw new Error(`Storage refused part (${res.status})`)
    await new Promise((r) => setTimeout(r, 500 * 2 ** attempt))
  }
}

/** Uploads file and returns its source (possibly an existing duplicate). */
export async function uploadFile(
  file: File,
  opts: UploadOptions = {}
): Promise<CreatedSourceResponse> {
  const store = opts.storage ?? globalThis.localStorage
  const progress = opts.onProgress ?? (() => {})
  const hashed = await hashParts(file, (d, t) => progress("hashing", d, t))

  let uploadId: string | null = store?.getItem(resumeKey(file)) ?? null
  let have = new Set<number>()
  if (uploadId) {
    const s = await uploadsApi.status(uploadId).catch(() => null)
    if (s?.status === "OPEN" && s.sha256 === hashed.sha256) {
      have = new Set(s.uploadedParts)
    } else {
      uploadId = null
    }
  }
  if (!uploadId) {
    const started = await uploadsApi.start({
      filename: file.name,
      sizeBytes: file.size,
      sha256: hashed.sha256,
    })
    if (started.source) return { source: started.source, duplicate: true }
    uploadId = started.upload!.id
    store?.setItem(resumeKey(file), uploadId)
  }

  const todo = hashed.parts.map((_, i) => i + 1).filter((n) => !have.has(n))
  let done = hashed.parts.length - todo.length
  progress("uploading", done, hashed.parts.length)
  const id = uploadId
  const worker = async () => {
    for (let n = todo.shift(); n !== undefined; n = todo.shift()) {
      opts.signal?.throwIfAborted()
      const signed = await uploadsApi.partUrl(id, n, hashed.parts[n - 1]!)
      const body = file.slice((n - 1) * UPLOAD_PART_SIZE, n * UPLOAD_PART_SIZE)
      await putPart(signed.url, signed.headers, body, opts.signal)
      progress("uploading", ++done, hashed.parts.length)
    }
  }
  await Promise.all(
    Array.from({ length: Math.min(opts.concurrency ?? 3, todo.length) }, worker)
  )

  progress("finishing", 0, 1)
  await uploadsApi.complete(id)
  const created = await sourcesApi.fromUpload(id)
  store?.removeItem(resumeKey(file))
  progress("finishing", 1, 1)
  return created
}
