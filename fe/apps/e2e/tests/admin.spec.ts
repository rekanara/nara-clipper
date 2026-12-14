// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { expect, test, type Page } from "@playwright/test"

// Needs a running API seeded with this user, whose role must not require 2FA
// (scripts/e2e.sh sets that up).
const email = process.env.SUPER_ADMIN_EMAIL ?? "smoke@app.local"
const password = process.env.SUPER_ADMIN_PASSWORD ?? "Smoke12345!"

// Every page moved into features/ during the refactor, with its heading.
const pages: [path: string, heading: string][] = [
  ["/app/new", "Create clips"],
  ["/app/runs", "History"],
  ["/app/workers", "Workers"],
  ["/app/settings", "Settings"],
  ["/admin/dashboard", "Dashboard"],
  ["/admin/administration/users", "Users"],
  ["/admin/administration/roles", "Roles"],
  ["/admin/administration/permissions", "Permissions"],
  ["/admin/administration/announcements", "Announcements"],
  ["/admin/administration/audit", "Audit log"],
  ["/admin/administration/settings", "Settings"],
  ["/admin/administration/system", "System"],
  ["/admin/administration/webhooks", "Webhooks"],
  ["/admin/administration/api-keys", "API keys"],
  ["/admin/administration/ai-provider", "AI provider"],
  ["/admin/administration/workers", "Workers"],
  ["/admin/administration/jobs", "Jobs"],
  ["/admin/notifications", "Notifications"],
  ["/admin/account", "Account"],
]

/** Collects console errors and failed API calls so a page that renders but
 *  breaks underneath still fails the test. */
function watch(page: Page) {
  const problems: string[] = []
  page.on("console", (m) => {
    // The browser logs every non-2xx response itself; those are judged by URL
    // in the response handler below instead.
    if (m.type() === "error" && !m.text().startsWith("Failed to load resource"))
      problems.push(`console: ${m.text()}`)
  })
  page.on("pageerror", (e) => problems.push(`pageerror: ${e.message}`))
  page.on("response", (r) => {
    const path = new URL(r.url()).pathname
    // A signed-out visit probes the session with POST /auth/refresh and gets
    // 401 by design; that is the only expected failure.
    if (path === "/api/v1/auth/refresh" && r.status() === 401) return
    if (path.startsWith("/api/") && r.status() >= 400)
      problems.push(`${r.status()} ${r.request().method()} ${path}`)
  })
  return problems
}

async function signIn(page: Page) {
  await page.goto("/login")
  await page.getByLabel("Email").fill(email)
  await page.getByLabel("Password").fill(password)
  await page.getByRole("button", { name: "Sign in" }).click()
  await expect(page).toHaveURL(/\/app\/new/)
}

test("sign in, session survives reload, every page renders, sign out", async ({
  page,
}) => {
  const problems = watch(page)
  await signIn(page)

  // The access token lives in memory; a reload must restore the session
  // through the refresh cookie (path /api/v1/auth, same origin via proxy).
  await page.reload()
  await expect(
    page.getByRole("heading", { level: 1, name: "Create clips" })
  ).toBeVisible()

  // The UI follows the browser (en) until the user switches; the choice sticks.
  await page.getByRole("button", { name: "Language" }).click()
  await expect(
    page.getByRole("heading", { level: 1, name: "Buat klip" })
  ).toBeVisible()
  await page.reload()
  await expect(
    page.getByRole("heading", { level: 1, name: "Buat klip" })
  ).toBeVisible()
  await page.getByRole("button", { name: "Bahasa" }).click()

  for (const [path, heading] of pages) {
    await page.goto(path)
    await expect(
      page.getByRole("heading", { level: 1, name: heading }),
      path
    ).toBeVisible()
    await expect(page.getByText("Access denied")).toHaveCount(0)
  }

  // The sidebar user button shows the role under the name.
  await page.getByRole("button", { name: /Super Admin/ }).click()
  await page.getByRole("menuitem", { name: "Log out" }).click()
  await expect(page).toHaveURL(/\/login/)
  await page.goto("/admin/dashboard")
  await expect(page).toHaveURL(/\/login/)

  expect(problems).toEqual([])
})

test("setup wizard is closed once an admin exists", async ({ page }) => {
  const problems = watch(page)
  await page.goto("/setup")
  await expect(page.getByText("Already set up")).toBeVisible()
  await page.getByRole("link", { name: "Go to sign in" }).click()
  await expect(page).toHaveURL(/\/login/)
  expect(problems).toEqual([])
})

test("create a user from the dialog", async ({ page }) => {
  const problems = watch(page)
  await signIn(page)
  await page.goto("/admin/administration/users")

  const newEmail = `e2e-${Date.now()}@test.local`
  await page.getByRole("button", { name: "Add user" }).click()
  const dialog = page.getByRole("dialog", { name: "New user" })
  await dialog.getByLabel("Full name").fill("E2E User")
  await dialog.getByLabel("Email").fill(newEmail)
  await dialog.getByLabel("Initial password").fill(password)
  await dialog.getByRole("combobox", { name: "Role" }).click()
  await page.getByRole("option").first().click()
  await dialog.getByRole("button", { name: "Create" }).click()

  await expect(dialog).toBeHidden()
  await page.getByPlaceholder(/search/i).fill(newEmail)
  await expect(
    page.getByRole("cell", { name: newEmail, exact: true })
  ).toBeVisible()

  expect(problems).toEqual([])
})

test("add a worker; its token is shown once", async ({ page }) => {
  const problems = watch(page)
  await signIn(page)
  await page.goto("/admin/administration/workers")

  const name = `e2e-worker-${Date.now()}`
  await page.getByRole("button", { name: "Add worker" }).click()
  const dialog = page.getByRole("dialog", { name: "Add worker" })
  await dialog.getByLabel("Name").fill(name)
  await dialog.getByRole("button", { name: "Create" }).click()
  await expect(dialog.getByLabel("Copy this token now")).toHaveValue(/^ncw_/)
  await dialog.getByRole("button", { name: "Done" }).click()
  await expect(page.getByRole("cell", { name })).toBeVisible()

  expect(problems).toEqual([])
})

test("Create clips starts from the defaults; a link needs the rights box", async ({
  page,
}) => {
  const problems = watch(page)
  await signIn(page)

  // PRD 4.18 install defaults: 9:16, 30–60 s, 10 clips, bold karaoke.
  await expect(page.getByRole("button", { name: "9:16" })).toHaveAttribute(
    "aria-pressed",
    "true"
  )
  await expect(page.getByRole("button", { name: "30–60 sec" })).toHaveAttribute(
    "aria-pressed",
    "true"
  )
  await expect(
    page.getByRole("button", { name: /Bold karaoke/ })
  ).toHaveAttribute("aria-pressed", "true")
  await page.getByRole("button", { name: "More" }).click()
  await expect(page.getByText("11", { exact: true })).toBeVisible()

  const submit = page.getByRole("button", { name: "Create clips" })
  await expect(submit).toBeDisabled()
  await page
    .getByLabel("Or paste a YouTube link")
    .fill("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
  await expect(submit).toBeDisabled()
  await page.getByLabel(/I own or have permission/).check()
  await expect(submit).toBeEnabled()

  await page.getByRole("link", { name: "History" }).first().click()
  await expect(
    page.getByRole("heading", { level: 1, name: "History" })
  ).toBeVisible()
  await expect(page.getByRole("button", { name: "All" })).toHaveAttribute(
    "aria-pressed",
    "true"
  )

  expect(problems).toEqual([])
})
