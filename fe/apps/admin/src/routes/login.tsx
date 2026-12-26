// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useEffect } from "react"
import { createFileRoute, Navigate, redirect } from "@tanstack/react-router"
import { Button } from "@app/ui/components/button"
import { AuthLayout } from "@/features/auth/components/auth-layout"
import { LoginForm } from "@/features/auth/components/login-form"
import { useSetupStatus } from "@/features/setup/api"
import { usePublicSettings } from "@/lib/public-settings"
import { settledStatus } from "@/lib/auth-context"
import { askApp } from "@/lib/app-window"
import { useT } from "@/i18n"

const isInternalPath = (v: unknown): v is string =>
  typeof v === "string" && v.startsWith("/") && !v.startsWith("//")

const shortCode = (v: unknown) =>
  typeof v === "string" && /^[\w.-]{1,200}$/.test(v) ? v : undefined

export const Route = createFileRoute("/login")({
  validateSearch: (
    search
  ): { redirect?: string; error?: string; challenge?: string } => ({
    ...(isInternalPath(search.redirect) ? { redirect: search.redirect } : {}),
    ...(shortCode(search.error) ? { error: shortCode(search.error) } : {}),
    ...(shortCode(search.challenge)
      ? { challenge: shortCode(search.challenge) }
      : {}),
  }),
  beforeLoad: async ({ context }) => {
    if ((await settledStatus(context.auth)) === "authenticated") {
      throw redirect({ to: "/app/new" })
    }
  },
  component: LoginPage,
})

function LoginPage() {
  const t = useT()
  const { redirect: redirectTo, error, challenge } = Route.useSearch()
  const setup = useSetupStatus()
  const settings = usePublicSettings()
  const desktop = settings.data?.desktop
  useEffect(() => {
    if (desktop) askApp("signin") // the app window gets a new link by itself
  }, [desktop])
  if (desktop) {
    // The desktop app signs in through the launcher's link only (D53).
    return (
      <AuthLayout
        title={t("login.desktop.title")}
        description={t("login.desktop.description")}
      >
        {error === "DESKTOP_LINK_EXPIRED" && (
          <p role="alert" className="text-sm text-destructive">
            {t("login.desktop.expired")}
          </p>
        )}
      </AuthLayout>
    )
  }
  if (setup.data?.needsAdmin) return <Navigate to="/setup" />
  return (
    <AuthLayout
      title={t("login.title")}
      description={t("login.description")}
      footer={
        <p className="text-center text-xs text-muted-foreground">
          {t("login.noAccount")}
        </p>
      }
    >
      <LoginForm
        redirectTo={redirectTo}
        initialChallenge={challenge}
        initialError={error}
      />
      {setup.data?.google && !challenge && (
        <div className="mt-4 space-y-4">
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            <span className="h-px flex-1 bg-border" />
            {t("login.or")}
            <span className="h-px flex-1 bg-border" />
          </div>
          <Button asChild variant="outline" size="lg" className="w-full">
            {/* A full-page navigation: the API redirects to Google. */}
            <a
              href={`${import.meta.env.VITE_API_BASE_URL || "/api/v1"}/auth/google`}
            >
              {t("login.google")}
            </a>
          </Button>
        </div>
      )}
    </AuthLayout>
  )
}
