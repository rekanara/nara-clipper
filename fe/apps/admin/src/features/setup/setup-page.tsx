// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState, type FormEvent } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import { CheckCircle2Icon, CircleAlertIcon } from "lucide-react"
import { toast } from "sonner"
import { SECURITY_POLICY } from "@app/contracts"
import { Button } from "@app/ui/components/button"
import { Input } from "@app/ui/components/input"
import { Label } from "@app/ui/components/label"
import { AuthLayout } from "@/features/auth/components/auth-layout"
import { ApiError } from "@/lib/api-client"
import { setupApi, useSetupStatus } from "./api"

const CHECK_LABELS: Record<string, string> = {
  database: "Database",
  storage: "Object storage",
  worker: "Worker",
}

export function SetupPage() {
  const status = useSetupStatus()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setError(null)
    setPending(true)
    try {
      await setupApi.create({
        token: String(form.get("token")).trim(),
        fullName: String(form.get("fullName")).trim(),
        email: String(form.get("email")).trim(),
        password: String(form.get("password")),
      })
      toast.success("Administrator created. Sign in to continue.")
      await queryClient.invalidateQueries({ queryKey: ["setup"] })
      await navigate({ to: "/login" })
    } catch (err) {
      setError(
        err instanceof ApiError
          ? (err.messageInd ?? err.message)
          : "Could not reach the server."
      )
    } finally {
      setPending(false)
    }
  }

  if (status.data && !status.data.needsAdmin) {
    return (
      <AuthLayout
        title="Already set up"
        description="This installation has an administrator."
      >
        <Button asChild size="lg" className="w-full">
          <Link to="/login">Go to sign in</Link>
        </Button>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      title="Set up Nara Clipper"
      description="Check the installation, then create the first administrator."
    >
      {status.data?.checks && (
        <ul className="mb-6 space-y-2 text-sm" aria-label="Installation checks">
          {Object.entries(status.data.checks).map(([name, check]) => (
            <li key={name} className="flex gap-2">
              {check.ok ? (
                <CheckCircle2Icon className="size-4 shrink-0 text-mint-text" />
              ) : (
                <CircleAlertIcon className="size-4 shrink-0 text-destructive" />
              )}
              <span>
                <span className="font-semibold">
                  {CHECK_LABELS[name] ?? name}
                </span>
                {check.detail && (
                  <span className="block text-xs text-muted-foreground">
                    {check.detail}
                  </span>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={onSubmit} className="space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="token">Setup token</Label>
          <Input id="token" name="token" autoComplete="off" required />
          <p className="text-xs text-muted-foreground">
            Printed in the server log as <code>setupToken</code>.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="fullName">Full name</Label>
          <Input id="fullName" name="fullName" maxLength={100} required />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="email">Email</Label>
          <Input
            id="email"
            name="email"
            type="email"
            autoComplete="email"
            required
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="password">Password</Label>
          <Input
            id="password"
            name="password"
            type="password"
            autoComplete="new-password"
            minLength={SECURITY_POLICY.passwordMinLength}
            maxLength={SECURITY_POLICY.passwordMaxLength}
            required
          />
        </div>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <Button type="submit" size="lg" className="w-full" disabled={pending}>
          {pending ? "Creating…" : "Create administrator"}
        </Button>
      </form>
    </AuthLayout>
  )
}
