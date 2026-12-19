// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import {
  BotIcon,
  KeyRoundIcon,
  ListChecksIcon,
  LayoutDashboardIcon,
  MegaphoneIcon,
  ActivityIcon,
  ScrollTextIcon,
  ServerIcon,
  SettingsIcon,
  ShieldIcon,
  UsersIcon,
  WebhookIcon,
} from "lucide-react"
import type { Resource, Action } from "@app/contracts"
import type { NavItem } from "@/features/shell/nav-main"
import { useAuth } from "@/lib/auth-context"
import { usePublicSettings } from "@/lib/public-settings"

/** People and access: meaningless in the desktop app, which has one owner. */
type Guarded = NavItem & { permission?: [Resource, Action]; accounts?: true }

const overview: Guarded[] = [
  {
    title: "Dashboard",
    url: "/admin/dashboard",
    icon: <LayoutDashboardIcon />,
  },
]

const administration: Guarded[] = [
  {
    title: "Users",
    url: "/admin/administration/users",
    icon: <UsersIcon />,
    permission: ["users", "manage"],
    accounts: true,
  },
  {
    title: "Announcements",
    url: "/admin/administration/announcements",
    icon: <MegaphoneIcon />,
    permission: ["announcements", "manage"],
  },
  {
    title: "Roles",
    url: "/admin/administration/roles",
    icon: <ShieldIcon />,
    permission: ["roles", "manage"],
    accounts: true,
  },
  {
    title: "Permissions",
    url: "/admin/administration/permissions",
    icon: <KeyRoundIcon />,
    permission: ["permissions", "view"],
    accounts: true,
  },
  {
    title: "Audit log",
    url: "/admin/administration/audit",
    icon: <ScrollTextIcon />,
    permission: ["audit", "view"],
  },
  {
    title: "Webhooks",
    url: "/admin/administration/webhooks",
    icon: <WebhookIcon />,
    permission: ["webhooks", "manage"],
  },
  {
    title: "API keys",
    url: "/admin/administration/api-keys",
    icon: <KeyRoundIcon />,
    permission: ["apiKeys", "manage"],
  },
  {
    title: "AI provider",
    url: "/admin/administration/ai-provider",
    icon: <BotIcon />,
    permission: ["aiProviders", "manage"],
  },
  {
    title: "Workers",
    url: "/admin/administration/workers",
    icon: <ServerIcon />,
    permission: ["workers", "manage"],
  },
  {
    title: "Jobs",
    url: "/admin/administration/jobs",
    icon: <ListChecksIcon />,
    permission: ["jobs", "view"],
  },
  {
    title: "Settings",
    url: "/admin/administration/settings",
    icon: <SettingsIcon />,
    permission: ["settings", "manage"],
  },
  {
    title: "System status",
    url: "/admin/administration/system",
    icon: <ActivityIcon />,
    permission: ["settings", "manage"],
  },
]

/** Menu groups the current user may open; shared by the sidebar and search. */
export function useNavGroups() {
  const { can } = useAuth()
  const desktop = usePublicSettings().data?.desktop
  const visible = (items: Guarded[]) =>
    items.filter(
      (i) => (!i.permission || can(...i.permission)) && !(desktop && i.accounts)
    )
  return [
    { label: "Overview", items: visible(overview) },
    { label: "Administration", items: visible(administration) },
  ].filter((g) => g.items.length > 0)
}
