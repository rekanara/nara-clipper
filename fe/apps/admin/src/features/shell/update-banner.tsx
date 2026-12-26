// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { XIcon } from "lucide-react"
import { Button } from "@app/ui/components/button"
import { systemApi } from "@/features/system/api"
import { useT } from "@/i18n"
import { useAuth } from "@/lib/auth-context"
import { usePublicSettings } from "@/lib/public-settings"

const DISMISSED = "nc-update-dismissed"

/** "Version X is available", for people who can act on it. Closing it hides
 * that version only; the next release shows again. */
export function UpdateBanner() {
  const t = useT()
  const allowed = useAuth().can("settings", "manage")
  const desktop = usePublicSettings().data?.desktop
  const [dismissed, setDismissed] = useState(() =>
    localStorage.getItem(DISMISSED)
  )
  const { data } = useQuery({
    queryKey: ["system", "update"],
    queryFn: systemApi.update,
    enabled: allowed,
    staleTime: 60 * 60 * 1000,
    refetchInterval: 60 * 60 * 1000, // the server asks GitHub once a day
    retry: false,
  })
  if (!allowed || !data?.version || !data.url || data.version === dismissed)
    return null
  const version = data.version
  return (
    <section
      aria-label={t("update.title", { version })}
      className="flex items-start gap-3 rounded-panel bg-mint-tint p-4"
    >
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-3">
        <div className="min-w-0 flex-1 basis-60 text-sm">
          <p className="font-semibold">{t("update.title", { version })}</p>
          <p className="text-text-muted">
            {t(desktop ? "update.desktop" : "update.server")}{" "}
            {data.notesUrl && (
              <a
                href={data.notesUrl}
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-4 hover:text-foreground"
              >
                {t("update.notes")}
              </a>
            )}
          </p>
        </div>
        <Button asChild size="sm">
          <a href={data.url} target="_blank" rel="noreferrer">
            {t(desktop ? "update.download" : "update.guide")}
          </a>
        </Button>
      </div>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("update.dismiss")}
        onClick={() => {
          localStorage.setItem(DISMISSED, version)
          setDismissed(version)
        }}
      >
        <XIcon />
      </Button>
    </section>
  )
}
