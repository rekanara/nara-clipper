// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useSyncExternalStore } from "react"
import { ApiError } from "@/lib/api-client"
import { en } from "./en"
import { id, type MessageKey } from "./id"

export type { MessageKey }
export type Locale = "id" | "en"

const KEY = "locale"
const dictionaries: Record<Locale, Record<MessageKey, string>> = { id, en }
const listeners = new Set<() => void>()

function initial(): Locale {
  const stored = localStorage.getItem(KEY)
  if (stored === "id" || stored === "en") return stored
  return /^id/i.test(navigator.language) ? "id" : "en"
}

let current: Locale = initial()
document.documentElement.lang = current

export const getLocale = () => current

export function setLocale(next: Locale) {
  current = next
  localStorage.setItem(KEY, next)
  document.documentElement.lang = next
  listeners.forEach((l) => l())
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

export const useLocale = () => useSyncExternalStore(subscribe, getLocale)

/** `{name}` placeholders are replaced from `vars`. */
export function translate(
  locale: Locale,
  key: MessageKey,
  vars?: Record<string, string | number>
): string {
  const text = dictionaries[locale][key]
  return vars
    ? text.replace(/\{(\w+)\}/g, (m, k: string) =>
        k in vars ? String(vars[k]) : m
      )
    : text
}

/** Narrows dynamic keys (e.g. `warn.${code}` from the engine) to known ones. */
export const hasKey = (key: string): key is MessageKey => key in id

export function useT() {
  const locale = useLocale()
  return (key: MessageKey, vars?: Record<string, string | number>) =>
    translate(locale, key, vars)
}

const tag = (l: Locale) => (l === "id" ? "id-ID" : "en-US")

export const fmtNumber = (l: Locale, n: number, digits = 0) =>
  new Intl.NumberFormat(tag(l), { maximumFractionDigits: digits }).format(n)

const UNITS = ["B", "KB", "MB", "GB", "TB"]
/** 1.8 * 2**30 → "1,8 GB" (id) / "1.8 GB" (en); 1024-based. */
export function fmtBytes(l: Locale, bytes: number) {
  let i = 0
  let v = bytes
  while (v >= 1024 && i < UNITS.length - 1) {
    v /= 1024
    i++
  }
  return `${fmtNumber(l, v, i === 0 ? 0 : 1)} ${UNITS[i]}`
}

/** 5530000 → "1:32:10", 45000 → "0:45". */
export function fmtDuration(ms: number) {
  const s = Math.max(0, Math.round(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const pad = (n: number) => String(n).padStart(2, "0")
  return h > 0 ? `${h}:${pad(m)}:${pad(s % 60)}` : `${m}:${pad(s % 60)}`
}

export const fmtTime = (l: Locale, d: Date | string) =>
  new Intl.DateTimeFormat(tag(l), { timeStyle: "short" }).format(new Date(d))

export const fmtDate = (l: Locale, d: Date | string) =>
  new Intl.DateTimeFormat(tag(l), { dateStyle: "medium" }).format(new Date(d))

export const fmtDateTime = (l: Locale, d: Date | string) =>
  new Intl.DateTimeFormat(tag(l), {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(new Date(d))

/** API errors carry an Indonesian message; use it when the UI is in Indonesian. */
export function errorText(err: unknown, locale: Locale = current): string {
  if (err instanceof ApiError && locale === "id" && err.messageInd)
    return err.messageInd
  return err instanceof Error ? err.message : String(err)
}
