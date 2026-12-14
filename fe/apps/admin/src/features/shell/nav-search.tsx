// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect, useState } from "react"
import { useNavigate } from "@tanstack/react-router"
import { SearchIcon } from "lucide-react"
import {
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@app/ui/components/command"
import { useClipperNav } from "@/features/shell/clipper-nav"
import { useNavGroups } from "@/features/shell/nav-items"
import { useT } from "@/i18n"

/** Top-bar search: jump to any menu the user may open (Ctrl/⌘ K). */
export function NavSearch() {
  const [open, setOpen] = useState(false)
  const t = useT()
  // Clipper pages first, then the admin groups the user may open.
  const groups = [
    { label: t("nav.clipper"), items: useClipperNav() },
    ...useNavGroups(),
  ]
  const navigate = useNavigate()

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        setOpen((o) => !o)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex h-9 max-w-[480px] min-w-0 flex-1 items-center gap-2.5 rounded-md border border-input bg-background px-3 text-sm text-muted-foreground outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50"
      >
        <SearchIcon className="size-4 shrink-0" />
        <span className="truncate">{t("search.placeholder")}</span>
        <kbd className="ml-auto hidden rounded-sm border bg-subtle px-1.5 font-sans text-2xs text-subtle-foreground sm:inline">
          Ctrl K
        </kbd>
      </button>
      <CommandDialog
        open={open}
        onOpenChange={setOpen}
        title={t("search.title")}
        description={t("search.description")}
      >
        <Command>
          <CommandInput placeholder={t("search.placeholder")} />
          <CommandList>
            <CommandEmpty>{t("search.empty")}</CommandEmpty>
            {groups.map((g) => (
              <CommandGroup key={g.label} heading={g.label}>
                {g.items.map((item) => (
                  <CommandItem
                    key={item.title}
                    // Unique per group: "Settings" exists in Clipper and Admin.
                    value={`${g.label} ${item.title}`}
                    onSelect={() => {
                      setOpen(false)
                      void navigate({ to: item.url, search: item.search })
                    }}
                  >
                    {item.icon}
                    {item.title}
                  </CommandItem>
                ))}
              </CommandGroup>
            ))}
          </CommandList>
        </Command>
      </CommandDialog>
    </>
  )
}
