// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { afterEach, expect, it, vi } from "vitest"
import { toast } from "sonner"
import { inAppWindow, setupAppWindow } from "./app-window"

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

afterEach(() => vi.unstubAllGlobals())

it("does nothing in a browser", () => {
  setupAppWindow()
  expect(inAppWindow()).toBe(false)
  window.dispatchEvent(new CustomEvent("nara:download", { detail: "a.mp4" }))
  expect(toast.success).not.toHaveBeenCalled()
})

it("hands links, drops and downloads to the app", () => {
  const postMessage = vi.fn()
  vi.stubGlobal("chrome", { webview: { postMessage } })
  setupAppWindow()
  expect(postMessage).toHaveBeenLastCalledWith("nara:ready")

  document.body.innerHTML = `<a href="https://example.com/x" target="_blank"><b>x</b></a><a href="#in">y</a>`
  const click = () =>
    new MouseEvent("click", { bubbles: true, cancelable: true })
  const outside = click()
  document.querySelector("b")!.dispatchEvent(outside)
  expect(outside.defaultPrevented).toBe(true)
  expect(postMessage).toHaveBeenLastCalledWith(
    "nara:open:https://example.com/x"
  )
  const inside = click()
  document.querySelectorAll("a")[1].dispatchEvent(inside)
  expect(inside.defaultPrevented).toBe(false)

  const drop = new Event("drop", { bubbles: true, cancelable: true })
  document.body.dispatchEvent(drop)
  expect(drop.defaultPrevented).toBe(true)

  window.dispatchEvent(
    new CustomEvent("nara:download", { detail: "clip-01.mp4" })
  )
  const [text, opts] = vi.mocked(toast.success).mock.calls[0]
  expect(text).toContain("clip-01.mp4")
  ;(opts!.action as unknown as { onClick: () => void }).onClick()
  expect(postMessage).toHaveBeenLastCalledWith("nara:reveal:clip-01.mp4")
  window.dispatchEvent(new CustomEvent("nara:download", { detail: "" }))
  expect(toast.error).toHaveBeenCalledOnce()
})
