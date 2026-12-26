// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

/** Saves a fetched blob through a temporary link. */
export function saveDownload(blob: Blob, filename: string | null) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = filename ?? "download"
  a.click()
  URL.revokeObjectURL(url)
}

/** Saves a signed storage link that names its file. It loads in a hidden frame:
 * in WebKit, a download that starts as a page navigation cuts off everything
 * the page is still loading (clip players, API calls). */
export function saveUrl(url: string) {
  const frame = document.createElement("iframe")
  frame.hidden = true
  frame.src = url
  document.body.append(frame)
  setTimeout(() => frame.remove(), 60_000)
}
