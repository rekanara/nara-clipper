// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { Outlet, redirect } from "@tanstack/react-router"
import { MoonIcon, SunIcon } from "lucide-react"
import { Button } from "@app/ui/components/button"
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from "@app/ui/components/sidebar"
import { TooltipProvider } from "@app/ui/components/tooltip"
import { useTheme } from "@/components/theme-provider"
import { AppSidebar } from "@/features/shell/app-sidebar"
import { NavSearch } from "@/features/shell/nav-search"
import { NavUser } from "@/features/shell/nav-user"
import { NotificationBell } from "@/features/shell/notification-bell"
import { UpdateBanner } from "@/features/shell/update-banner"
import { setLocale, useLocale, useT } from "@/i18n"
import type { RouterContext } from "@/router-context"
import { settledStatus } from "@/lib/auth-context"

/** beforeLoad for signed-in layouts: send guests to /login. */
export async function requireSession({
  context,
  location,
}: {
  context: RouterContext
  location: { href: string }
}) {
  if ((await settledStatus(context.auth)) !== "authenticated") {
    throw redirect({ to: "/login", search: { redirect: location.href } })
  }
}

/** Signed-in layout shared by /app (clipper) and /admin (boilerplate). */
export function AppShell() {
  const t = useT()
  const locale = useLocale()
  const { theme, setTheme } = useTheme()
  const dark =
    theme === "dark" ||
    (theme === "system" &&
      window.matchMedia("(prefers-color-scheme: dark)").matches)

  return (
    <TooltipProvider>
      <SidebarProvider
        style={{ "--sidebar-width": "15rem" } as React.CSSProperties}
      >
        <AppSidebar />
        <SidebarInset className="bg-canvas">
          <header className="flex h-16 shrink-0 items-center gap-2.5 px-4 md:px-8">
            <SidebarTrigger
              className="md:hidden"
              aria-label={t("shell.openMenu")}
            />
            <NavSearch />
            <div className="ml-auto" />
            <Button
              variant="outline"
              size="sm"
              className="rounded-full"
              aria-label={t("shell.language")}
              onClick={() => setLocale(locale === "id" ? "en" : "id")}
            >
              {locale === "id" ? "EN" : "ID"}
            </Button>
            <Button
              variant="outline"
              size="icon"
              className="rounded-full"
              aria-label={t("shell.toggleTheme")}
              onClick={() => setTheme(dark ? "light" : "dark")}
            >
              {dark ? <SunIcon /> : <MoonIcon />}
            </Button>
            <NotificationBell />
            <NavUser />
          </header>
          <main className="flex flex-1 flex-col gap-4 px-4 pt-5 pb-8 md:px-8">
            <UpdateBanner />
            <Outlet />
          </main>
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
  )
}
