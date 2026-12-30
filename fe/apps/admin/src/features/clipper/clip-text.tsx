// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// What to post a clip with (plan M14): title choices, a caption and hashtags
// by the connected AI model, ready to copy.

import type { ReactNode } from "react"
import { Link } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { CopyIcon } from "lucide-react"
import type { ClipView } from "@app/contracts"
import { copyText } from "@/lib/copy"
import { useAuth } from "@/lib/auth-context"
import { errorText, useLocale, useT } from "@/i18n"
import { runsApi } from "./api"
import { aiProblem } from "./status"

export function ClipTextPanel({
  clip,
  runId,
  aiReady,
}: {
  clip: ClipView
  runId: string
  aiReady: boolean
}) {
  const t = useT()
  const locale = useLocale()
  const { can } = useAuth()
  const qc = useQueryClient()
  const write = useMutation({
    mutationFn: () => runsApi.writeText(runId, clip.id),
    onError: (err) => toast.error(errorText(err, locale)),
    onSettled: () => qc.invalidateQueries({ queryKey: ["run", runId] }),
  })
  const pending = clip.textStatus === "PENDING" || write.isPending
  const { text } = clip
  const tags = (text?.hashtags ?? clip.hashtags ?? []).join(" ")
  const problem = aiProblem(clip.textError)
  return (
    <section className="grid gap-4 border-t border-surface-3 pt-4">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-2">
        <h3 className="font-semibold">{t("text.title")}</h3>
        {aiReady && can("recipes", "edit") && (
          <button
            type="button"
            className="nc-pill h-9 text-[13px] disabled:opacity-50"
            disabled={pending}
            onClick={() => write.mutate()}
          >
            {t(
              text
                ? "text.again"
                : clip.textStatus === "FAILED"
                  ? "clip.retry"
                  : "text.write"
            )}
          </button>
        )}
      </div>
      <div aria-live="polite" className="empty:hidden">
        {pending ? (
          <p className="animate-pulse text-sm text-text-muted">
            {t("text.pending")}
          </p>
        ) : clip.textStatus === "FAILED" ? (
          <p
            className="text-sm break-words text-coral-text"
            title={clip.textError ?? undefined}
          >
            {t("text.failed")} {problem ? t(problem) : clip.textError}
          </p>
        ) : null}
      </div>
      {text && (
        <>
          <Field label={t("text.titles")}>
            <ul className="grid gap-1">
              {text.titles.map((x) => (
                <Row key={x} value={x} className="font-medium" />
              ))}
            </ul>
          </Field>
          <Field label={t("text.caption")}>
            <Row as="div" value={text.caption} />
          </Field>
        </>
      )}
      {tags && (
        <Field label={t("text.hashtags")}>
          <Row as="div" value={tags} />
        </Field>
      )}
      {text && (
        <CopyButton
          value={`${text.caption}\n\n${tags}`}
          className="nc-pill justify-self-start"
        >
          {t("text.copyAll")}
        </CopyButton>
      )}
      {!aiReady && (
        <p className="text-sm text-text-muted">
          {t("text.connect")}{" "}
          {can("aiProviders", "manage") && (
            <Link to="/app/settings" className="text-mint-text underline">
              {t("text.connectLink")}
            </Link>
          )}
        </p>
      )}
    </section>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      <div className="text-[13px] text-text-muted">{label}</div>
      {children}
    </div>
  )
}

function Row({
  as: Tag = "li",
  value,
  className = "",
}: {
  as?: "li" | "div"
  value: string
  className?: string
}) {
  const t = useT()
  return (
    <Tag className="flex items-start gap-2 text-[15px] leading-snug">
      <span
        className={`min-w-0 flex-1 py-1.5 break-words select-text ${className}`}
      >
        {value}
      </span>
      <CopyButton
        value={value}
        label={`${t("text.copy")}: ${value}`}
        className="inline-flex size-9 flex-none items-center justify-center rounded-full text-text-muted hover:bg-surface-2 hover:text-text"
      >
        <CopyIcon className="size-4" />
      </CopyButton>
    </Tag>
  )
}

function CopyButton({
  value,
  label,
  className,
  children,
}: {
  value: string
  label?: string
  className: string
  children: ReactNode
}) {
  const t = useT()
  return (
    <button
      type="button"
      aria-label={label}
      title={label && t("text.copy")}
      className={className}
      onClick={() =>
        void copyText(value).then((ok) =>
          ok ? toast.success(t("text.copied")) : toast.error(t("text.copyFail"))
        )
      }
    >
      {children}
    </button>
  )
}
