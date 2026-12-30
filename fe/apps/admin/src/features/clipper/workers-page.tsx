// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState, type FormEvent } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { CopyIcon } from "lucide-react"
import { toast } from "sonner"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@app/ui/components/dialog"
import { workersApi } from "@/features/workers/api"
import { errorText, fmtDateTime, useLocale, useT } from "@/i18n"
import { copyText } from "@/lib/copy"
import { useAuth } from "@/lib/auth-context"

// The worker reaches the server at the address the browser uses. GPU image by
// default (PRD 8.2: CPU server + GPU worker); the hint covers CPU and the CLI.
const command = (token: string) =>
  `docker run -d --restart unless-stopped --gpus all -e NARACLIPPER_SERVER=${window.location.origin} -e NARACLIPPER_WORKER_TOKEN=${token} ghcr.io/rekanara/nara-clipper-worker:cuda`

function CommandBlock({ token, shown }: { token: string; shown: string }) {
  const t = useT()
  return (
    <div className="flex items-start gap-2 rounded-thumb bg-ink p-4 text-on-ink">
      <code className="flex-1 font-mono text-xs break-all">
        {command(shown)}
      </code>
      <button
        type="button"
        aria-label={t("workers.copy")}
        className="shrink-0 opacity-80 hover:opacity-100"
        onClick={() =>
          void copyText(command(token)).then(
            (ok) => ok && toast.success(t("workers.copied"))
          )
        }
      >
        <CopyIcon className="size-4" />
      </button>
    </div>
  )
}

export function ClipperWorkersPage() {
  const t = useT()
  const locale = useLocale()
  const canManage = useAuth().can("workers", "manage")
  const qc = useQueryClient()
  const [token, setToken] = useState<string | null>(null)
  const [open, setOpen] = useState(false)
  const workers = useQuery({
    queryKey: ["workers"],
    queryFn: workersApi.list,
    refetchInterval: 10_000,
    enabled: canManage,
  })
  const create = useMutation({
    mutationFn: workersApi.create,
    onSuccess: async (res) => {
      setToken(res.token)
      await qc.invalidateQueries({ queryKey: ["workers"] })
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })

  if (!canManage)
    return (
      <div className="grid gap-3">
        <h1 className="font-heading text-4xl font-bold tracking-tight">
          {t("nav.workers")}
        </h1>
        <p className="max-w-prose text-text-muted">{t("workers.noAccess")}</p>
      </div>
    )

  function onCreate(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    create.mutate({ name: String(form.get("name")), shared: false })
  }

  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="font-heading text-4xl font-bold tracking-tight">
            {t("nav.workers")}
          </h1>
          <p className="text-sm text-text-muted">{t("workers.subtitle")}</p>
        </div>
        <Dialog
          open={open}
          onOpenChange={(v) => {
            setOpen(v)
            if (!v) setToken(null)
          }}
        >
          <DialogTrigger asChild>
            <button type="button" className="nc-btn-primary">
              {t("workers.add")}
            </button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t("workers.add")}</DialogTitle>
            </DialogHeader>
            {token ? (
              <div className="grid gap-3">
                <p className="text-sm text-text-muted">
                  {t("workers.tokenOnce")}
                </p>
                <CommandBlock token={token} shown={token} />
              </div>
            ) : (
              <form onSubmit={onCreate} className="grid gap-4">
                <label className="grid gap-2 text-sm">
                  {t("workers.name")}
                  <input
                    name="name"
                    required
                    maxLength={80}
                    className="h-11 rounded-thumb border border-surface-3 bg-surface px-3"
                  />
                </label>
                <button
                  type="submit"
                  className="nc-btn-primary"
                  disabled={create.isPending}
                >
                  {t("workers.create")}
                </button>
              </form>
            )}
          </DialogContent>
        </Dialog>
      </div>
      <div className="nc-card grid gap-3">
        <div className="nc-label">{t("workers.install")}</div>
        <CommandBlock token="ncw_TOKEN" shown="ncw_••••••••" />
        <p className="text-sm text-text-muted">{t("workers.installHint")}</p>
      </div>
      <div className="grid [grid-template-columns:repeat(auto-fill,minmax(260px,1fr))] gap-4">
        {workers.data?.map((w) => (
          <div key={w.id} className="grid gap-2 rounded-panel bg-surface p-5">
            <div className="flex items-center gap-2">
              <span
                className={`size-2.5 rounded-full ${w.status === "ONLINE" ? "bg-mint-graphic" : "bg-toggle-off"}`}
              />
              <span className="font-semibold">{w.name}</span>
              <span className="ml-auto text-xs text-text-muted">
                {t(`workers.status.${w.status}`)}
              </span>
            </div>
            <div className="text-sm text-text-muted">
              {w.jobId ? t("workers.busy") : t("workers.idle")}
              {w.engineVersion ? ` · ${w.engineVersion}` : ""}
            </div>
            {w.lastSeenAt && (
              <div className="text-xs text-text-faint">
                {t("workers.lastSeen", {
                  at: fmtDateTime(locale, w.lastSeenAt),
                })}
              </div>
            )}
          </div>
        ))}
        {workers.data?.length === 0 && (
          <p className="text-text-muted">{t("worker.card.none")}</p>
        )}
      </div>
    </div>
  )
}
