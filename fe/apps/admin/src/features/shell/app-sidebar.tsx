// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState } from "react"
import { Link, useRouterState } from "@tanstack/react-router"
import { ChevronRightIcon } from "lucide-react"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@app/ui/components/collapsible"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
} from "@app/ui/components/sidebar"
import { AppLogo } from "@/components/app-logo"
import lockupDark from "@/assets/nara-clipper-lockup-color-on-dark.svg"
import lockupLight from "@/assets/nara-clipper-lockup-color-on-light.svg"
import { useClipperNav } from "@/features/shell/clipper-nav"
import { NavMain } from "@/features/shell/nav-main"
import { useNavGroups } from "@/features/shell/nav-items"
import { WorkerStatusCard } from "@/features/shell/worker-status-card"
import { useT } from "@/i18n"
import { usePublicSettings } from "@/lib/public-settings"

export function AppSidebar(props: React.ComponentProps<typeof Sidebar>) {
  const t = useT()
  const clipper = useClipperNav()
  const admin = useNavGroups()
  const settings = usePublicSettings()
  const logoUrl = settings.data?.logoUrl ?? null
  // The Admin group opens by itself on admin pages, so the active item shows.
  const onAdmin = useRouterState({
    select: (s) => s.location.pathname.startsWith("/admin"),
  })
  // A manual toggle wins until the user moves between clipper and admin.
  const [toggled, setToggled] = useState<boolean | null>(null)
  const [wasAdmin, setWasAdmin] = useState(onAdmin)
  if (wasAdmin !== onAdmin) {
    setWasAdmin(onAdmin)
    setToggled(null)
  }
  const adminOpen = toggled ?? onAdmin

  return (
    <Sidebar {...props}>
      <SidebarHeader className="px-4.5 pt-6 pb-2">
        <Link to="/app/new" className="flex h-[34px] items-center gap-2">
          {logoUrl ? (
            <>
              <AppLogo logoUrl={logoUrl} className="size-8!" />
              <span className="truncate font-heading text-lg font-semibold">
                {settings.data?.appName}
              </span>
            </>
          ) : (
            <>
              <img
                src={lockupDark}
                alt="Nara Clipper"
                className="hidden h-[34px] dark:block"
              />
              <img
                src={lockupLight}
                alt="Nara Clipper"
                className="h-[34px] dark:hidden"
              />
            </>
          )}
        </Link>
      </SidebarHeader>
      <SidebarContent>
        <NavMain items={clipper} />
        {admin.length > 0 && (
          <Collapsible
            className="group/admin"
            open={adminOpen}
            onOpenChange={setToggled}
          >
            <SidebarGroup>
              <SidebarGroupLabel asChild>
                <CollapsibleTrigger className="flex w-full items-center gap-1">
                  {t("nav.admin")}
                  <ChevronRightIcon className="ml-auto transition-transform group-data-[state=open]/admin:rotate-90" />
                </CollapsibleTrigger>
              </SidebarGroupLabel>
            </SidebarGroup>
            <CollapsibleContent>
              {admin.map((g) => (
                <NavMain key={g.label} label={g.label} items={g.items} />
              ))}
            </CollapsibleContent>
          </Collapsible>
        )}
      </SidebarContent>
      <SidebarFooter className="p-4">
        <WorkerStatusCard />
      </SidebarFooter>
    </Sidebar>
  )
}
