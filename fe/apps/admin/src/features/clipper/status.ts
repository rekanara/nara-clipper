// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import type { ClipView, RunStatus, RunView, StageView } from "@app/contracts"
import type { MessageKey, useT } from "@/i18n"

export type Tone = "ok" | "run" | "bad" | "muted"

export const ACTIVE: RunStatus[] = [
  "QUEUED",
  "PREPARING",
  "TRANSCRIBING",
  "ANALYZING",
  "SELECTING",
  "RENDERING",
  "CANCELING",
]
export const isActive = (s: RunStatus) => ACTIVE.includes(s)

/** DESIGN §2.5: run status → tag colour and label key. */
export function statusTag(s: RunStatus): { tone: Tone; key: MessageKey } {
  switch (s) {
    case "DONE":
      return { tone: "ok", key: "run.status.done" }
    case "DONE_WITH_WARNINGS":
      return { tone: "ok", key: "run.status.doneWarnings" }
    case "FAILED":
      return { tone: "bad", key: "run.status.failed" }
    case "CANCELING":
      return { tone: "muted", key: "run.status.canceling" }
    case "CANCELED":
      return { tone: "muted", key: "run.status.canceled" }
    case "QUEUED":
      return { tone: "run", key: "run.status.queued" }
    default:
      return { tone: "run", key: `stage.${stageOf(s)}` as MessageKey }
  }
}

function stageOf(s: RunStatus): StageView["key"] {
  switch (s) {
    case "TRANSCRIBING":
      return "transcribe"
    case "ANALYZING":
      return "analyze"
    case "SELECTING":
      return "select"
    case "RENDERING":
      return "render"
    default:
      return "prepare"
  }
}

export const toneClass: Record<Tone, string> = {
  ok: "nc-tag nc-tag--ok",
  run: "nc-tag nc-tag--run",
  bad: "nc-tag nc-tag--bad",
  muted: "nc-tag bg-surface-2 text-text-muted",
}

/** Meta line of a stage row: "part 3 of 10" / "clip 2 of 10". */
export function stageMeta(s: StageView): {
  key: MessageKey
  vars?: Record<string, number>
} | null {
  if (s.status === "queued") return { key: "stage.meta.queued" }
  if (s.key === "transcribe" && s.total > 0)
    return { key: "stage.meta.parts", vars: { done: s.done, total: s.total } }
  if (s.key === "render" && s.total > 0)
    return { key: "stage.meta.clips", vars: { done: s.done, total: s.total } }
  if (s.status === "running")
    return {
      key: "stage.meta.percent",
      vars: { percent: Math.round(s.progress * 100) },
    }
  if (s.status === "waiting") return { key: "stage.meta.waiting" }
  return null
}

/** Engine errors are "CODE: message"; the code is what users can look up. */
/** Why an AI model could not be used, in words; null: only its own message says. */
export function aiProblem(error: string | null): MessageKey | null {
  if (!error) return null
  if (/credit balance|quota|billing|HTTP 402/i.test(error))
    return "ai.problem.credit"
  if (/\b40[13]\b|authentication|invalid.{0,3}api.key/i.test(error))
    return "ai.problem.key"
  if (/\b404\b|not_found/i.test(error)) return "ai.problem.model"
  if (/\b(429|529)\b|overloaded/i.test(error)) return "ai.problem.busy"
  if (/connection error|urlopen|timed? ?out|refused/i.test(error))
    return "ai.problem.network"
  if (/E_LLM_INVALID|invalid answer/i.test(error)) return "ai.problem.answer"
  return null
}

export const errorCode = (e: string | null) => e?.split(":")[0] ?? ""

/** Which model picked the run's moments (decision D50): the bare model names, and whether a fallback took over. */
export function pickedBy(run: Pick<RunView, "clips" | "warnings">) {
  const names = run.clips
    .map((c) => c.model?.replace(/^[a-z]+:/, "").replace(/@.*$/, ""))
    .filter((m): m is string => !!m)
  return {
    models: [...new Set(names)],
    heuristic: run.clips.length > 0 && names.length < run.clips.length,
    fallback: run.warnings.some((w) => w.code === "W_LLM_FALLBACK"),
  }
}

/**
 * The URL a player should keep. The server signs a new one with every run
 * event, and a changed `src` restarts the video, so the shown URL stays until
 * it points at another file (a new version of the clip).
 */
export function steadyUrl(shown: string, latest: string): string {
  const file = (u: string) => u.split("?")[0]
  return file(shown) === file(latest) ? shown : latest
}

/** What a clip on its way to a video says; no percentage until the worker has sent one. */
export function renderText(t: ReturnType<typeof useT>, clip: ClipView) {
  if (clip.status !== "RENDERING") return t("clip.queued")
  const n = Math.round(clip.progress * 100)
  return n ? t("clip.rendering", { n }) : t("clip.status.RENDERING")
}
