// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { MoonIcon, SunIcon } from "lucide-react"
import { Button } from "@app/ui/components/button"
import { useTheme } from "@/components/theme-provider"
import { useT } from "@/i18n"

export function ThemeToggle() {
  const t = useT()
  const { theme, setTheme } = useTheme()
  const dark =
    theme === "dark" ||
    (theme === "system" &&
      window.matchMedia("(prefers-color-scheme: dark)").matches)
  return (
    <Button
      variant="outline"
      size="icon"
      className="rounded-full"
      aria-label={t("shell.toggleTheme")}
      onClick={() => setTheme(dark ? "light" : "dark")}
    >
      {dark ? <SunIcon /> : <MoonIcon />}
    </Button>
  )
}
