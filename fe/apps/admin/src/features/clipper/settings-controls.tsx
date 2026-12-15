// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { MinusIcon, PlusIcon } from "lucide-react"
import {
  ASPECTS,
  CAPTION_STYLES,
  LAYOUTS,
  DEFAULT_RUN_SETTINGS,
  type RunSettings,
  type RunSettingsRequest,
} from "@app/contracts"
import { useT, type MessageKey } from "@/i18n"
import { usePublicSettings } from "@/lib/public-settings"

export const DURATIONS = [
  [15_000, 30_000],
  [30_000, 60_000],
  [60_000, 90_000],
] as const

export const toRequest = (s: RunSettings): RunSettingsRequest => ({
  clips: s.clips,
  minMs: s.minMs,
  maxMs: s.maxMs,
  aspect: s.aspect,
  style: s.style,
  layout: s.layout || "auto",
  language: s.language ?? "auto",
})

/** Install defaults for the form, from the public settings (any signed-in role). */
export function useClipDefaults(): RunSettings {
  return usePublicSettings().data?.clipDefaults ?? DEFAULT_RUN_SETTINGS
}

function Label({ children }: { children: string }) {
  return <div className="nc-label mb-2">{children}</div>
}

export function SettingsControls({
  value,
  onChange,
}: {
  value: RunSettings
  onChange: (v: RunSettings) => void
}) {
  const t = useT()
  const set = (p: Partial<RunSettings>) => onChange({ ...value, ...p })
  const round =
    "grid size-10 place-items-center rounded-full bg-surface-2 text-text disabled:opacity-40"
  return (
    <div className="grid gap-5">
      <fieldset>
        <legend className="contents">
          <Label>{t("settings.aspect")}</Label>
        </legend>
        <div className="flex flex-wrap gap-2">
          {ASPECTS.map((a) => (
            <button
              key={a}
              type="button"
              className="nc-pill"
              aria-pressed={value.aspect === a}
              onClick={() => set({ aspect: a })}
            >
              {a}
            </button>
          ))}
        </div>
      </fieldset>
      <fieldset>
        <legend className="contents">
          <Label>{t("settings.layout")}</Label>
        </legend>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(140px,1fr))] gap-3">
          {LAYOUTS.map((l) => (
            <button
              key={l}
              type="button"
              aria-pressed={(value.layout || "auto") === l}
              onClick={() => set({ layout: l })}
              className="grid gap-2 rounded-clip bg-surface-2 p-3 text-left aria-pressed:ring-2 aria-pressed:ring-mint-graphic"
            >
              <span className="grid h-16 place-items-center rounded-sm bg-video-frame">
                <LayoutSample layout={l} />
              </span>
              <span className="text-sm font-semibold">
                {t(`layout.${l}` as MessageKey)}
              </span>
              <span className="text-xs text-text-muted">
                {t(`layout.${l}.desc` as MessageKey)}
              </span>
            </button>
          ))}
        </div>
        {value.layout === "stack" &&
          (value.aspect === "1:1" || value.aspect === "16:9") && (
            <p className="mt-2 text-xs text-text-muted">
              {t("settings.layout.stackNote")}
            </p>
          )}
      </fieldset>
      <fieldset>
        <legend className="contents">
          <Label>{t("settings.duration")}</Label>
        </legend>
        <div className="flex flex-wrap gap-2">
          {DURATIONS.map(([min, max]) => (
            <button
              key={min}
              type="button"
              className="nc-pill"
              aria-pressed={value.minMs === min && value.maxMs === max}
              onClick={() => set({ minMs: min, maxMs: max })}
            >
              {t("settings.seconds", { min: min / 1000, max: max / 1000 })}
            </button>
          ))}
        </div>
      </fieldset>
      <div>
        <Label>{t("settings.count")}</Label>
        <div className="flex items-center gap-4">
          <button
            type="button"
            className={round}
            aria-label={t("settings.fewer")}
            disabled={value.clips <= 1}
            onClick={() => set({ clips: value.clips - 1 })}
          >
            <MinusIcon className="size-4" />
          </button>
          <span
            className="w-8 text-center font-heading text-2xl font-bold"
            aria-live="polite"
          >
            {value.clips}
          </span>
          <button
            type="button"
            className={round}
            aria-label={t("settings.more")}
            disabled={value.clips >= 30}
            onClick={() => set({ clips: value.clips + 1 })}
          >
            <PlusIcon className="size-4" />
          </button>
        </div>
      </div>
      <label className="grid gap-2">
        <Label>{t("settings.language")}</Label>
        <select
          className="h-12 rounded-thumb border border-surface-3 bg-surface px-3 text-sm text-text"
          value={value.language ?? "auto"}
          onChange={(e) =>
            set({ language: e.target.value === "auto" ? null : e.target.value })
          }
        >
          <option value="auto">{t("settings.language.auto")}</option>
          <option value="id">{t("settings.language.id")}</option>
          <option value="en">{t("settings.language.en")}</option>
        </select>
      </label>
      <fieldset>
        <legend className="contents">
          <Label>{t("settings.style")}</Label>
        </legend>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(140px,1fr))] gap-3">
          {CAPTION_STYLES.map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={value.style === s}
              onClick={() => set({ style: s })}
              className="grid gap-2 rounded-clip bg-surface-2 p-3 text-left aria-pressed:ring-2 aria-pressed:ring-mint-graphic"
            >
              <span className="grid h-16 place-items-center rounded-sm bg-video-frame">
                <StyleSample style={s} />
              </span>
              <span className="text-sm font-semibold">
                {t(`style.${s}` as MessageKey)}
              </span>
              <span className="text-xs text-text-muted">
                {t(`style.${s}.desc` as MessageKey)}
              </span>
            </button>
          ))}
        </div>
      </fieldset>
    </div>
  )
}

/** Caption look-alikes; the video frame stays dark in both themes (DESIGN 1.6). */
function StyleSample({ style }: { style: string }) {
  if (style === "kotak")
    return (
      <span className="rounded-[6px] bg-white px-2 py-0.5 text-xs font-bold text-video-frame">
        Naik terus
      </span>
    )
  if (style === "bersih")
    return <span className="text-xs font-semibold text-white">naik terus</span>
  return (
    <span className="text-xs font-extrabold text-white uppercase">
      Naik <span className="text-mint">terus</span>
    </span>
  )
}

/** A 9:16 frame sketch of each layout; the video frame stays dark in both themes (DESIGN 1.6). */
function LayoutSample({ layout }: { layout: string }) {
  const frame =
    "relative grid h-12 w-[27px] overflow-hidden rounded-[3px] bg-white/15"
  const face = (cls = "") => (
    <span className={`mx-auto size-2.5 rounded-full bg-white ${cls}`} />
  )
  const stack = (
    <span className={`${frame} grid-rows-2 divide-y divide-video-frame`}>
      <span className="grid place-items-center">{face()}</span>
      <span className="grid place-items-center">{face("bg-mint")}</span>
    </span>
  )
  const single = (
    <span className={`${frame} place-items-center`}>{face("bg-mint")}</span>
  )
  if (layout === "stack") return stack
  if (layout === "speaker") return single
  if (layout === "full")
    return (
      <span className={`${frame} place-items-center`}>
        <span className="h-3.5 w-full bg-white/60" />
      </span>
    )
  return (
    <span className="flex items-center gap-1.5">
      {single}
      {stack}
    </span>
  )
}
