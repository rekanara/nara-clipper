// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { toast } from "sonner"
import { getLocale, translate } from "@/i18n"

type Port = { postMessage(message: string): void }

/** The desktop app's own window (WebView2 on Windows, WKWebView on a Mac);
 * undefined in a browser, also when the desktop app opened that browser. */
function port(): Port | undefined {
  const w = window as {
    chrome?: { webview?: Port }
    webkit?: { messageHandlers?: { external?: Port } }
  }
  return w.chrome?.webview ?? w.webkit?.messageHandlers?.external
}

export const inAppWindow = () => port() !== undefined

/** Asks the launcher for something the page cannot do itself. The other side
 * is `pageMessage` in be/internal/desktop/app.go. */
export const askApp = (
  message: "ready" | "signin" | `open:${string}` | `reveal:${string}`
) => port()?.postMessage(`nara:${message}`)

/** What a browser does around a page and an app window does not. */
export function setupAppWindow() {
  if (!inAppWindow()) return
  // Links to other sites open in the default browser.
  document.addEventListener("click", (e) => {
    const a = (e.target as Element | null)?.closest?.<HTMLAnchorElement>(
      'a[target="_blank"]'
    )
    if (!a) return
    e.preventDefault()
    askApp(`open:${a.href}`)
  })
  // A video dropped next to the upload box must not replace the dashboard.
  for (const type of ["dragover", "drop"])
    window.addEventListener(type, (e) => e.preventDefault())
  window.addEventListener("nara:download", (e) => {
    const name = (e as CustomEvent<string>).detail
    const locale = getLocale()
    if (!name) {
      toast.error(translate(locale, "download.failed"))
      return
    }
    toast.success(translate(locale, "download.saved", { name }), {
      action: {
        label: translate(locale, "download.reveal"),
        onClick: () => askApp(`reveal:${name}`),
      },
    })
  })
  port()?.postMessage("wails:runtime:ready") // from now on Go may call the page
  askApp("ready")
}
