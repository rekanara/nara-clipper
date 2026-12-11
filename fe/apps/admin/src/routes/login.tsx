// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { createFileRoute, Navigate, redirect } from "@tanstack/react-router"
import { Button } from "@app/ui/components/button"
import { AuthLayout } from "@/features/auth/components/auth-layout"
import { LoginForm } from "@/features/auth/components/login-form"
import { useSetupStatus } from "@/features/setup/api"
import { settledStatus } from "@/lib/auth-context"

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
      throw redirect({ to: "/admin/dashboard" })
    }
  },
  component: LoginPage,
})

function LoginPage() {
  const { redirect: redirectTo, error, challenge } = Route.useSearch()
  const setup = useSetupStatus()
  if (setup.data?.needsAdmin) return <Navigate to="/setup" />
  return (
    <AuthLayout
      title="Sign in to your account"
      description="Enter your email and password to access the dashboard."
      footer={
        <p className="text-center text-xs text-muted-foreground">
          Don't have an account? Ask your administrator for an invite.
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
            or
            <span className="h-px flex-1 bg-border" />
          </div>
          <Button asChild variant="outline" size="lg" className="w-full">
            {/* A full-page navigation: the API redirects to Google. */}
            <a
              href={`${import.meta.env.VITE_API_BASE_URL || "/api/v1"}/auth/google`}
            >
              Sign in with Google
            </a>
          </Button>
        </div>
      )}
    </AuthLayout>
  )
}
