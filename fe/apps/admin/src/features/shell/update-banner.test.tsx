// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { beforeEach, expect, it, vi } from "vitest"
import { UpdateBanner } from "./update-banner"
import { click, render } from "@/test-utils"

const state = vi.hoisted(() => ({ update: vi.fn(), allowed: true }))
vi.mock("@/features/system/api", () => ({
  systemApi: { update: state.update },
}))
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({ can: () => state.allowed }),
}))
vi.mock("@/lib/public-settings", () => ({
  usePublicSettings: () => ({ data: { desktop: true } }),
}))

const show = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UpdateBanner />
    </QueryClientProvider>
  )
const offer = (version: string) =>
  state.update.mockResolvedValue({
    version,
    url: `https://x.test/${version}.dmg`,
    notesUrl: null,
  })

beforeEach(() => {
  localStorage.clear()
  state.update.mockReset()
  state.allowed = true
})

it("links the installer and stays closed for that version only", async () => {
  offer("1.4.0")
  const first = await show()
  await vi.waitFor(() =>
    expect(first.host.querySelector("a")?.href).toBe("https://x.test/1.4.0.dmg")
  )
  await click(first.host.querySelector("button")!)
  expect(first.host.textContent).toBe("")
  await first.unmount()

  const again = await show()
  await vi.waitFor(() => expect(state.update).toHaveBeenCalledTimes(2))
  expect(again.host.textContent).toBe("")
  await again.unmount()

  offer("1.5.0")
  const next = await show()
  await vi.waitFor(() => expect(next.host.textContent).toContain("1.5.0"))
  await next.unmount()
})

it("does not ask for people who cannot act on it", async () => {
  state.allowed = false
  const { host, unmount } = await show()
  expect(host.textContent).toBe("")
  expect(state.update).not.toHaveBeenCalled()
  await unmount()
})
