// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import {
  ActivityIcon,
  ClapperboardIcon,
  HistoryIcon,
  ServerIcon,
  SettingsIcon,
  UploadIcon,
} from "lucide-react"
import type { NavItem } from "@/features/shell/nav-main"
import { useT } from "@/i18n"

/** The six clipper items (DESIGN §4.3). */
export function useClipperNav(): NavItem[] {
  const t = useT()
  return [
    { title: t("nav.new"), url: "/app/new", icon: <UploadIcon /> },
    {
      title: t("nav.progress"),
      url: "/app/runs",
      search: { view: "active" },
      icon: <ActivityIcon />,
    },
    {
      title: t("nav.results"),
      url: "/app/runs",
      search: { view: "done" },
      icon: <ClapperboardIcon />,
    },
    { title: t("nav.history"), url: "/app/runs", icon: <HistoryIcon /> },
    { title: t("nav.workers"), url: "/app/workers", icon: <ServerIcon /> },
    { title: t("nav.settings"), url: "/app/settings", icon: <SettingsIcon /> },
  ]
}
