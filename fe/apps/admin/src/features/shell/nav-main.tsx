// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { Link } from "@tanstack/react-router"
import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@app/ui/components/sidebar"

export interface NavItem {
  title: string
  url: string
  icon: React.ReactNode
  search?: Record<string, string>
}

/** DESIGN §5 nav item: 44 px pill, active = ink / on-ink. */
const pill =
  "h-11 rounded-full px-3.5 text-sm font-medium [&>svg]:size-[19px] data-[active=true]:bg-ink data-[active=true]:font-semibold data-[active=true]:text-on-ink"

export function NavMain({
  label,
  items,
}: {
  label?: string
  items: NavItem[]
}) {
  return (
    <SidebarGroup>
      {label && <SidebarGroupLabel>{label}</SidebarGroupLabel>}
      <SidebarMenu className="gap-1">
        {items.map((item) => (
          <SidebarMenuItem key={item.url + JSON.stringify(item.search ?? {})}>
            <SidebarMenuButton asChild tooltip={item.title} className={pill}>
              <Link
                to={item.url}
                search={item.search}
                activeOptions={{ includeSearch: !!item.search }}
                activeProps={{ "data-active": true }}
              >
                {item.icon}
                <span>{item.title}</span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        ))}
      </SidebarMenu>
    </SidebarGroup>
  )
}
