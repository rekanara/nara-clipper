// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Picking a watermark and its place: used by the editor, the results page and Settings.

import { useRef } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import {
  WATERMARK_ANCHORS,
  WATERMARK_MAX_BYTES,
  type ClipWatermark,
} from "@app/contracts"
import { errorText, useLocale, useT } from "@/i18n"
import { WATERMARK_DEFAULTS } from "@/features/editor/edits"
import { watermarksApi } from "./api"

export const useWatermarks = () =>
  useQuery({
    queryKey: ["watermarks"],
    queryFn: watermarksApi.list,
    staleTime: 30 * 60_000, // the links in it last an hour
  })

export function WatermarkFields({
  value,
  onChange,
  removeLabel,
}: {
  value: ClipWatermark | null
  onChange: (w: ClipWatermark | null) => void
  removeLabel: string
}) {
  const t = useT()
  const locale = useLocale()
  const qc = useQueryClient()
  const list = useWatermarks()
  const file = useRef<HTMLInputElement>(null)
  const pick = (asset: string) =>
    onChange({ ...(value ?? WATERMARK_DEFAULTS), asset })
  const upload = useMutation({
    mutationFn: (f: File) => {
      if (f.size > WATERMARK_MAX_BYTES) throw new Error(t("wm.tooBig"))
      return watermarksApi.upload(f)
    },
    onSuccess: async (w) => {
      await qc.invalidateQueries({ queryKey: ["watermarks"] })
      pick(w.id)
    },
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const images = list.data ?? []
  const cur = images.find((x) => x.id === value?.asset)
  return (
    <div className="grid gap-5">
      <div className="grid gap-2.5">
        {value && (
          <div className="flex items-center gap-3 rounded-[14px] bg-surface-2 p-2.5">
            <span className="grid size-14 flex-none place-items-center rounded-[10px] bg-video-frame p-1.5">
              {cur && (
                <img src={cur.url} alt="" className="max-h-full max-w-full" />
              )}
            </span>
            <span className="min-w-0 truncate text-[13px]">{cur?.name}</span>
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className="nc-pill h-9 text-[13px]"
            disabled={upload.isPending}
            onClick={() => file.current?.click()}
          >
            {upload.isPending
              ? t("wm.uploading")
              : t(value ? "wm.replace" : "wm.upload")}
          </button>
          {value && (
            <button
              type="button"
              className="nc-pill h-9 text-[13px]"
              onClick={() => onChange(null)}
            >
              {removeLabel}
            </button>
          )}
        </div>
        <p className="text-xs text-text-muted">{t("wm.formats")}</p>
        <input
          ref={file}
          type="file"
          hidden
          accept="image/png,image/jpeg,image/webp"
          aria-label={t("wm.upload")}
          onChange={(e) => {
            const f = e.target.files?.[0]
            e.target.value = ""
            if (f) upload.mutate(f)
          }}
        />
        {images.some((x) => x.id !== value?.asset) && (
          <div>
            <div className="mb-2 text-[13px] text-text-muted">
              {t("wm.used")}
            </div>
            <div className="flex flex-wrap gap-2">
              {images
                .filter((x) => x.id !== value?.asset)
                .slice(0, 8)
                .map((x) => (
                  <button
                    key={x.id}
                    type="button"
                    title={x.name}
                    aria-label={x.name}
                    className="grid size-12 place-items-center rounded-[10px] bg-video-frame p-1.5"
                    onClick={() => pick(x.id)}
                  >
                    <img src={x.url} alt="" className="max-h-full max-w-full" />
                  </button>
                ))}
            </div>
          </div>
        )}
      </div>
      {value && (
        <>
          <fieldset className="grid gap-2">
            <legend className="mb-2 flex w-full justify-between text-[13px] text-text-muted">
              {t("wm.position")}
              <b className="text-text">{t(`wm.pos.${value.anchor}`)}</b>
            </legend>
            <div className="grid aspect-[9/13] w-[132px] grid-cols-3 gap-1 rounded-[14px] bg-surface-2 p-1.5">
              {WATERMARK_ANCHORS.map((a) => (
                <button
                  key={a}
                  type="button"
                  aria-label={t(`wm.pos.${a}`)}
                  title={t(`wm.pos.${a}`)}
                  aria-pressed={value.anchor === a}
                  className="group grid place-items-center rounded-[8px] hover:bg-surface-3 aria-pressed:bg-mint"
                  onClick={() => onChange({ ...value, anchor: a })}
                >
                  <span className="size-2 rounded-full bg-toggle-off group-aria-pressed:bg-on-mint" />
                </button>
              ))}
            </div>
            {value.anchor === "bottom_center" && (
              <p className="rounded-[14px] bg-lilac-tint px-3 py-2.5 text-[13px] text-lilac-text">
                {t("wm.nearCaption")}
              </p>
            )}
          </fieldset>
          <Slider
            label={t("wm.size")}
            min={10}
            max={60}
            value={Math.round(value.width * 100)}
            onChange={(v) => onChange({ ...value, width: v / 100 })}
          />
          <Slider
            label={t("wm.transparency")}
            min={0}
            max={90}
            value={Math.round((1 - value.opacity) * 100)}
            onChange={(v) => onChange({ ...value, opacity: (100 - v) / 100 })}
          />
        </>
      )}
    </div>
  )
}

function Slider({
  label,
  value,
  onChange,
  ...range
}: {
  label: string
  min: number
  max: number
  value: number
  onChange: (v: number) => void
}) {
  return (
    <label className="grid gap-2 text-[13px] text-text-muted">
      <span className="flex justify-between">
        {label} <b className="text-text tabular-nums">{value}%</b>
      </span>
      <input
        type="range"
        {...range}
        value={value}
        className="nc-range w-full"
        onChange={(e) => onChange(Number(e.target.value))}
      />
    </label>
  )
}
