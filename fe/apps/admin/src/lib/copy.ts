// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

/** Copies text; false when the browser refuses. The clipboard API is missing on plain http (a server on the LAN). */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    // Next to the focused element, so an open dialog keeps its focus.
    const near = document.activeElement
    const box = document.createElement("textarea")
    box.value = text
    box.style.cssText = "position:fixed;opacity:0"
    ;(near?.parentElement ?? document.body).append(box)
    box.select()
    const ok = document.execCommand("copy")
    box.remove()
    if (near instanceof HTMLElement) near.focus()
    return ok
  }
}
