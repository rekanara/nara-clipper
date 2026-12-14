// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useRef, useState, type FormEvent } from "react"
import { SECURITY_POLICY } from "@app/contracts"
import { Link, useNavigate, useRouter } from "@tanstack/react-router"
import { QRCodeSVG } from "qrcode.react"
import { Button } from "@app/ui/components/button"
import { Input } from "@app/ui/components/input"
import { Label } from "@app/ui/components/label"
import { useAuth } from "@/lib/auth-context"
import { ApiError } from "@/lib/api-client"
import { BackupCodes } from "./backup-codes"
import { useT, type MessageKey } from "@/i18n"

// Errors the Google sign-in callback sends back as /login?error=CODE.
const GOOGLE_ERRORS = new Set([
  "GOOGLE_NO_ACCOUNT",
  "GOOGLE_EMAIL_UNVERIFIED",
  "GOOGLE_STATE_INVALID",
  "GOOGLE_TWO_FACTOR_SETUP",
  "INVALID_CREDENTIALS",
])

export function LoginForm({
  redirectTo,
  initialChallenge,
  initialError,
}: {
  redirectTo?: string
  /** 2FA challenge token from the Google sign-in callback. */
  initialChallenge?: string
  /** Error code from the Google sign-in callback. */
  initialError?: string
}) {
  const t = useT()
  const { login, verifyTwoFactor, verifyTwoFactorBackup } = useAuth()
  const navigate = useNavigate()
  const router = useRouter()
  const passwordRef = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<string | null>(
    initialError
      ? GOOGLE_ERRORS.has(initialError)
        ? t(`login.error.${initialError}` as MessageKey)
        : t("login.googleFailed")
      : null
  )
  const [pending, setPending] = useState(false)
  const [useBackup, setUseBackup] = useState(false)
  const [backupCodes, setBackupCodes] = useState<string[] | null>(null)
  const [challenge, setChallenge] = useState<{
    token: string
    setupRequired: boolean
    manualKey?: string
    otpauthUrl?: string
  } | null>(
    initialChallenge ? { token: initialChallenge, setupRequired: false } : null
  )

  async function finish() {
    if (redirectTo) router.history.push(redirectTo)
    else await navigate({ to: "/app/new" })
  }

  async function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setError(null)
    setPending(true)
    try {
      const result = await login(
        String(form.get("email")),
        String(form.get("password"))
      )
      if (result.requiresTwoFactor) {
        setChallenge({
          token: result.challengeToken,
          setupRequired: result.setupRequired,
          manualKey: result.manualKey,
          otpauthUrl: result.otpauthUrl,
        })
        return
      }
      await finish()
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 429
          ? t("login.error.tooMany")
          : t("login.error.credentials")
      )
      if (passwordRef.current) passwordRef.current.value = ""
    } finally {
      setPending(false)
    }
  }

  async function onTwoFactor(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (!challenge) return
    const form = new FormData(e.currentTarget)
    setError(null)
    setPending(true)
    try {
      const result = useBackup
        ? await verifyTwoFactorBackup(
            challenge.token,
            String(form.get("backupCode"))
          )
        : await verifyTwoFactor(challenge.token, String(form.get("code")))
      if (result.requiresTwoFactor) return
      if (result.backupCodes?.length) setBackupCodes(result.backupCodes)
      else await finish()
    } catch {
      setError(useBackup ? t("login.error.backupCode") : t("login.error.code"))
    } finally {
      setPending(false)
    }
  }

  if (backupCodes) {
    return (
      <div className="space-y-4">
        <p className="font-medium">{t("login.2fa.on")}</p>
        <BackupCodes codes={backupCodes} />
        <Button size="lg" className="w-full" onClick={() => void finish()}>
          {t("login.2fa.savedContinue")}
        </Button>
      </div>
    )
  }

  if (challenge) {
    return (
      <form onSubmit={onTwoFactor} className="space-y-4">
        {challenge.setupRequired && challenge.manualKey && (
          <div className="space-y-3 rounded-lg border p-3 text-sm">
            <p className="font-medium">{t("login.2fa.setupTitle")}</p>
            <p className="text-muted-foreground">{t("login.2fa.setupHint")}</p>
            {challenge.otpauthUrl && (
              <div className="flex justify-center rounded-md bg-white p-3">
                <QRCodeSVG value={challenge.otpauthUrl} size={176} />
              </div>
            )}
            <p className="font-mono text-xs break-all">{challenge.manualKey}</p>
          </div>
        )}
        {useBackup ? (
          <div className="space-y-1.5">
            <Label htmlFor="backupCode">{t("login.2fa.backupCode")}</Label>
            <Input
              id="backupCode"
              name="backupCode"
              autoComplete="off"
              placeholder="12345-67890"
              maxLength={32}
              required
            />
          </div>
        ) : (
          <div className="space-y-1.5">
            <Label htmlFor="code">{t("login.2fa.code")}</Label>
            <Input
              id="code"
              name="code"
              inputMode="numeric"
              pattern="[0-9]{6}"
              autoComplete="one-time-code"
              maxLength={6}
              required
            />
          </div>
        )}
        {!challenge.setupRequired && (
          <button
            type="button"
            className="text-xs font-semibold text-mint-text hover:underline"
            onClick={() => {
              setUseBackup((v) => !v)
              setError(null)
            }}
          >
            {useBackup ? t("login.2fa.useApp") : t("login.2fa.useBackup")}
          </button>
        )}
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <Button type="submit" size="lg" className="w-full" disabled={pending}>
          {pending ? t("login.2fa.verifying") : t("login.2fa.verify")}
        </Button>
      </form>
    )
  }

  return (
    <form onSubmit={onSubmit} className="space-y-4">
      <div className="space-y-1.5">
        <Label htmlFor="email">{t("login.email")}</Label>
        <Input
          id="email"
          name="email"
          type="email"
          autoComplete="email"
          placeholder="name@company.com"
          required
        />
      </div>
      <div className="space-y-1.5">
        <div className="flex items-center justify-between">
          <Label htmlFor="password">{t("login.password")}</Label>
          <Link
            to="/forgot-password"
            className="text-xs font-semibold text-mint-text hover:underline"
          >
            {t("login.forgot")}
          </Link>
        </div>
        <Input
          ref={passwordRef}
          id="password"
          name="password"
          type="password"
          autoComplete="current-password"
          placeholder="••••••••"
          minLength={SECURITY_POLICY.passwordMinLength}
          maxLength={SECURITY_POLICY.passwordMaxLength}
          required
          aria-invalid={!!error}
          aria-describedby={error ? "login-error" : undefined}
        />
      </div>
      {error && (
        <p id="login-error" role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <Button type="submit" size="lg" className="w-full" disabled={pending}>
        {pending ? t("login.submitting") : t("login.submit")}
      </Button>
    </form>
  )
}
