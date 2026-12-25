// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Editor tabs past cutting (plan M11c): position, caption, title, history.
// Every panel edits the `base` recipe (see edits.ts).

import { useEffect, useRef, useState } from "react"
import { useMutation, useQuery } from "@tanstack/react-query"
import { toast } from "sonner"
import type {
  CaptionPosition,
  ClipRecipe,
  ClipVersion,
  LayoutSpan,
  Segment,
} from "@app/contracts"
import { errorText, fmtDateTime, fmtDuration, useLocale, useT } from "@/i18n"
import { editorApi, fetchFaces } from "./api"
import {
  facecamRect,
  facesIn,
  partAt,
  partChanged,
  resetPart,
  setFocus,
  setLayout,
  setTitle,
  setWord,
  stackRects,
  titleOf,
  type Face,
  type Title,
} from "./edits"
import { cropRect } from "./frame"
import { cameraAt, pieces, toClip, toSource } from "./model"

const pill = (on: boolean) => ({
  "aria-pressed": on,
  className: "nc-pill h-9 text-[13px]",
})

function Card({
  title,
  help,
  children,
}: {
  title: string
  help: string
  children: React.ReactNode
}) {
  return (
    <div className="rounded-card bg-surface p-5">
      <h2 className="font-semibold">{title}</h2>
      <p className="mt-1 mb-4 text-sm text-text-muted">{help}</p>
      {children}
    </div>
  )
}

const Label = ({ children }: { children: React.ReactNode }) => (
  <div className="nc-label mt-5 mb-2">{children}</div>
)

// --- position ---------------------------------------------------------------

const KINDS: LayoutSpan["type"][] = [
  "crop_follow",
  "stack",
  "screen_facecam",
  "full_blur",
]

export function PositionPanel({
  base,
  loaded,
  recipe,
  segs,
  now,
  facesUrl,
  video,
  splits,
  onSplit,
  onChange,
}: {
  base: ClipRecipe
  loaded: ClipRecipe
  recipe: ClipRecipe
  segs: Segment[]
  now: number
  facesUrl: string
  video: () => HTMLVideoElement | null
  /** Extra part boundaries in base time. */
  splits: number[]
  onSplit: (baseMs: number) => void
  onChange: (r: ClipRecipe) => void
}) {
  const t = useT()
  const faces = useQuery({
    queryKey: ["faces", facesUrl.split("?")[0]],
    queryFn: () => fetchFaces(facesUrl),
    staleTime: Infinity,
  })
  const part = partAt(base, segs, now, splits)
  const label: Record<string, string> = {
    crop_follow: t("layout.speaker"),
    stack: t("layout.stack"),
    full_blur: t("layout.full"),
    screen_facecam: t("editor.layout.screen"),
  }
  if (!part)
    return (
      <Card title={t("editor.pos.title")} help={t("editor.pos.help")}>
        <p className="rounded-thumb bg-lilac-tint px-4 py-3 text-sm text-lilac-text">
          {t("editor.pos.new")}
        </p>
      </Card>
    )
  const shift = pieces(base.segments, segs).find(
    (p) => p.a <= now && now < p.b
  )!.shift
  const span = base.layout?.find(
    (l) => l.from_ms <= part[0] && part[0] < l.to_ms
  )
  const kind = span?.type ?? "crop_follow"
  const src: [number, number] = [
    toSource(base.segments, part[0]),
    toSource(base.segments, part[1] - 1) + 1,
  ]
  const seen = facesIn(faces.data ?? [], ...src).slice(0, 4)
  const o = base.outputs[0]
  const { width: sw, height: sh } = base.source
  const apply = (type: LayoutSpan["type"], picked: Face[]) => {
    if (type === "stack") {
      if (picked.length < 2) return
      onChange(
        setLayout(base, part, {
          type,
          ...stackRects([picked[0], picked[1]], sw, sh, o.width, o.height),
        })
      )
    } else if (type === "screen_facecam") {
      if (!picked.length) return
      onChange(setLayout(base, part, { type, facecam: facecamRect(picked[0]) }))
    } else onChange(setLayout(base, part, { type }))
  }
  // Faces in the current stack / facecam: the ones whose box centre is in its regions.
  const inRect = (
    f: Face,
    r?: { x: number; y: number; w: number; h: number }
  ) =>
    !!r &&
    f.box.x + f.box.w / 2 >= r.x &&
    f.box.x + f.box.w / 2 <= r.x + r.w &&
    f.box.y + f.box.h / 2 >= r.y &&
    f.box.y + f.box.h / 2 <= r.y + r.h
  const chosen = seen.filter((f) =>
    kind === "stack"
      ? inRect(f, span?.top) || inRect(f, span?.bottom)
      : kind === "screen_facecam" && inRect(f, span?.facecam)
  )
  // Clicking a face swaps it in for the first chosen one (stack keeps two).
  const pick = (f: Face) => {
    if (kind === "screen_facecam") return apply("screen_facecam", [f])
    if (chosen.includes(f)) return
    const other = chosen[chosen.length - 1] ?? seen.find((x) => x.id !== f.id)
    if (other) apply("stack", [other, f])
  }
  const needsFaces = kind === "stack" || kind === "screen_facecam"
  const [cx, cy, zoom] = cameraAt(
    recipe.camera?.[o.aspect]?.keyframes ?? [],
    now
  )
  // A split needs half a second on each side.
  const at = now + shift
  const canSplit = at - part[0] >= 500 && part[1] - at >= 500
  return (
    <Card title={t("editor.pos.title")} help={t("editor.pos.help")}>
      <Minimap
        recipe={recipe}
        span={recipe.layout?.find((l) => l.from_ms <= now && now < l.to_ms)}
        now={now}
        video={video}
        onFocus={
          kind === "crop_follow"
            ? (x, y) => onChange(setFocus(base, part, x, y))
            : undefined
        }
      />
      {kind === "crop_follow" && (
        <label className="mt-3 flex items-center gap-3 text-sm">
          <span className="nc-label w-14 flex-none">
            {t("editor.pos.zoom")}
          </span>
          <input
            type="range"
            min={1}
            max={2.5}
            step={0.05}
            value={zoom}
            className="flex-1 accent-mint-graphic"
            onChange={(e) =>
              onChange(setFocus(base, part, cx, cy, Number(e.target.value)))
            }
          />
          <span className="w-12 text-right tabular-nums">
            {zoom.toFixed(2)}×
          </span>
        </label>
      )}
      {kind !== "crop_follow" && (
        <p className="mt-2 text-xs text-text-muted">
          {t("editor.pos.followOnly")}
        </p>
      )}
      <Label>
        {t("editor.pos.part", {
          from: fmtDuration(part[0] - shift),
          to: fmtDuration(part[1] - shift),
        })}
      </Label>
      <div className="flex flex-wrap gap-2">
        {KINDS.map((k) => (
          <button
            key={k}
            type="button"
            {...pill(kind === k)}
            disabled={
              (k === "stack" && seen.length < 2) ||
              (k === "screen_facecam" && !seen.length)
            }
            onClick={() => kind !== k && apply(k, seen)}
          >
            {label[k]}
          </button>
        ))}
      </div>
      {needsFaces && (
        <>
          <Label>
            {t(
              kind === "stack"
                ? "editor.pos.facesStack"
                : "editor.pos.facesScreen"
            )}
          </Label>
          <div className="flex flex-wrap gap-3">
            {seen.map((f, i) => (
              <button
                key={f.id}
                type="button"
                aria-pressed={chosen.includes(f)}
                aria-label={t("editor.pos.face", { n: i + 1 })}
                className="relative h-12 w-[86px] overflow-hidden rounded-[10px] bg-video-placeholder aria-pressed:ring-2 aria-pressed:ring-mint-graphic"
                onClick={() => pick(f)}
              >
                <span
                  className="absolute rounded-[3px] border-2 border-mint-graphic"
                  style={{
                    left: `${f.box.x * 100}%`,
                    top: `${f.box.y * 100}%`,
                    width: `${f.box.w * 100}%`,
                    height: `${f.box.h * 100}%`,
                  }}
                />
                <span className="absolute bottom-0.5 left-1.5 text-[11px] font-semibold text-white">
                  {i + 1}
                </span>
              </button>
            ))}
          </div>
        </>
      )}
      {faces.isSuccess && !seen.length && (
        <p className="mt-3 text-xs text-text-muted">
          {t("editor.pos.noFaces")}
        </p>
      )}
      <div className="mt-5 flex flex-wrap gap-2">
        <button
          type="button"
          className="nc-pill h-9 text-[13px]"
          disabled={!canSplit}
          title={t("editor.pos.splitHelp")}
          onClick={() => onSplit(at)}
        >
          {t("editor.pos.split")}
        </button>
        <button
          type="button"
          className="nc-pill h-9 text-[13px]"
          disabled={!partChanged(base, loaded, part)}
          onClick={() => onChange(resetPart(base, loaded, part))}
        >
          {t("editor.pos.reset")}
        </button>
      </div>
    </Card>
  )
}

/**
 * The whole source frame with what the output shows of it: the crop box for
 * "follow the speaker" (drag it to move the focus), or the stack / facecam regions.
 */
function Minimap({
  recipe,
  span,
  now,
  video,
  onFocus,
}: {
  recipe: ClipRecipe
  span: LayoutSpan | undefined
  now: number
  video: () => HTMLVideoElement | null
  onFocus?: (cx: number, cy: number) => void
}) {
  const t = useT()
  const canvas = useRef<HTMLCanvasElement>(null)
  const dragging = useRef(false)
  const o = recipe.outputs[0]
  const { width: sw, height: sh } = recipe.source
  const W = 480
  const H = Math.round((W * sh) / sw)
  const [cx, cy, zoom] = cameraAt(
    recipe.camera?.[o.aspect]?.keyframes ?? [],
    now
  )
  const draw = () => {
    const v = video()
    const ctx = canvas.current?.getContext("2d")
    if (!ctx) return
    ctx.fillStyle = "#0B0B0C"
    ctx.fillRect(0, 0, W, H)
    if (v?.videoWidth) ctx.drawImage(v, 0, 0, W, H)
    ctx.fillStyle = "rgba(11,11,12,0.55)"
    ctx.lineWidth = 3
    ctx.strokeStyle = "#42F5C8"
    const box = (r: { x: number; y: number; w: number; h: number }) =>
      ctx.strokeRect(r.x * W, r.y * H, r.w * W, r.h * H)
    if (!span || span.type === "crop_follow") {
      const c = cropRect(sw, sh, o.width, o.height, cx, cy, zoom)
      const r = { x: c.x / sw, y: c.y / sh, w: c.w / sw, h: c.h / sh }
      ctx.fillRect(0, 0, r.x * W, H)
      ctx.fillRect((r.x + r.w) * W, 0, W - (r.x + r.w) * W, H)
      box(r)
    } else if (span.type === "stack") {
      if (span.top) box(span.top)
      if (span.bottom) box(span.bottom)
    } else if (span.type === "screen_facecam") {
      if (span.screen) box(span.screen)
      if (span.facecam) box(span.facecam)
    }
  }
  useEffect(() => {
    draw()
    const v = video()
    v?.addEventListener("seeked", draw)
    return () => v?.removeEventListener("seeked", draw)
  })
  const move = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    onFocus?.((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height)
  }
  return (
    <canvas
      ref={canvas}
      width={W}
      height={H}
      tabIndex={onFocus ? 0 : -1}
      aria-label={t("editor.pos.source")}
      className={`block w-full touch-none rounded-[12px] ${onFocus ? "cursor-move" : ""}`}
      onPointerDown={(e) => {
        if (!onFocus) return
        e.currentTarget.setPointerCapture(e.pointerId)
        dragging.current = true
        move(e)
      }}
      onPointerMove={(e) => dragging.current && move(e)}
      onPointerUp={() => (dragging.current = false)}
      onKeyDown={(e) => {
        const d = {
          ArrowLeft: [-1, 0],
          ArrowRight: [1, 0],
          ArrowUp: [0, -1],
          ArrowDown: [0, 1],
        }[e.key]
        if (!onFocus || !d) return
        e.preventDefault()
        onFocus(cx + d[0] * 0.02, cy + d[1] * 0.02)
      }}
    />
  )
}

// --- caption ----------------------------------------------------------------

const STYLES = ["karaoke-tebal", "bersih", "kotak"] as const
const POSITIONS: CaptionPosition[] = ["lower_safe", "middle", "upper_safe"]

export function CaptionPanel({
  base,
  segs,
  now,
  sel,
  onSelect,
  onSeek,
  onChange,
}: {
  base: ClipRecipe
  segs: Segment[]
  now: number
  /** Index of the selected word in base.captions.words. */
  sel: number | null
  onSelect: (i: number) => void
  onSeek: (clipMs: number) => void
  onChange: (r: ClipRecipe) => void
}) {
  const t = useT()
  // Base words still in the clip, with their clip time now.
  const words = base.captions.words.flatMap((w, i) => {
    const c = toClip(segs, toSource(base.segments, w.t0_ms))
    return c == null ? [] : [{ i, w, c }]
  })
  const picked = words.find((x) => x.i === sel)
  const choose = (i: number, c: number) => {
    onSelect(i)
    onSeek(c)
  }
  const cap = base.captions
  return (
    <Card title={t("editor.cap.title")} help={t("editor.cap.help")}>
      {words.length ? (
        <div className="max-h-[220px] overflow-auto rounded-thumb bg-surface-2 p-3 text-sm leading-[2]">
          {words.map(({ i, w, c }) => (
            <button
              key={i}
              type="button"
              aria-pressed={i === sel}
              className={`mr-1 rounded-[5px] px-1 aria-pressed:bg-ink aria-pressed:text-on-ink ${w.emphasis ? "font-bold text-mint-text" : ""} ${now >= c && now < c + w.t1_ms - w.t0_ms ? "bg-mint-tint" : ""}`}
              onClick={() => choose(i, c)}
            >
              {w.text}
            </button>
          ))}
        </div>
      ) : (
        <p className="text-sm text-text-muted">{t("editor.cap.none")}</p>
      )}
      {picked && (
        <div className="mt-4 grid gap-2">
          <label className="grid gap-2">
            <span className="nc-label">{t("editor.cap.word")}</span>
            <WordText
              key={picked.i}
              text={picked.w.text}
              onText={(text) => onChange(setWord(base, picked.i, { text }))}
            />
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="accent-mint-graphic"
              checked={!!picked.w.emphasis}
              onChange={(e) =>
                onChange(
                  setWord(base, picked.i, { emphasis: e.target.checked })
                )
              }
            />
            {t("editor.cap.emphasis")}
          </label>
          {cap.style !== "karaoke-tebal" && (
            <p className="text-xs text-text-muted">
              {t("editor.cap.emphasisNote")}
            </p>
          )}
        </div>
      )}
      <Label>{t("editor.cap.style")}</Label>
      <div className="flex flex-wrap gap-2">
        {STYLES.map((s) => (
          <button
            key={s}
            type="button"
            {...pill(cap.style === s)}
            onClick={() =>
              onChange({ ...base, captions: { ...cap, style: s } })
            }
          >
            {t(`style.${s}`)}
          </button>
        ))}
      </div>
      <Label>{t("editor.cap.position")}</Label>
      <div className="flex flex-wrap gap-2">
        {POSITIONS.map((p) => (
          <button
            key={p}
            type="button"
            {...pill(cap.position === p)}
            onClick={() =>
              onChange({ ...base, captions: { ...cap, position: p } })
            }
          >
            {t(`editor.cap.pos.${p}`)}
          </button>
        ))}
      </div>
    </Card>
  )
}

/** The word's text; a blank field is allowed while typing but never saved. */
function WordText({
  text,
  onText,
}: {
  text: string
  onText: (t: string) => void
}) {
  const [blank, setBlank] = useState(false)
  return (
    <input
      className="h-11 rounded-thumb border border-surface-3 bg-surface px-3"
      value={blank ? "" : text}
      onChange={(e) => {
        const v = e.target.value.trim()
        setBlank(!v)
        if (v) onText(v)
      }}
    />
  )
}

// --- title ------------------------------------------------------------------

const SHOW = [2000, 3000, 5000, null]

export function TitlePanel({
  base,
  aiTitle,
  onChange,
}: {
  base: ClipRecipe
  aiTitle: string
  onChange: (r: ClipRecipe) => void
}) {
  const t = useT()
  const cur = titleOf(base)
  // Options picked while there is no title yet; once there is one, the recipe holds them (undo included).
  const [opts, setOpts] = useState<Omit<Title, "text">>({
    to_ms: cur ? cur.to_ms : 3000,
    anchor: cur?.anchor ?? "top_left",
  })
  const v: Title = cur ?? { text: "", ...opts }
  const { text } = v
  const set = (next: Title) => {
    setOpts({ to_ms: next.to_ms, anchor: next.anchor })
    onChange(setTitle(base, next))
  }
  return (
    <Card title={t("editor.title.title")} help={t("editor.title.help")}>
      <label className="grid gap-2">
        <span className="nc-label">{t("editor.title.text")}</span>
        <input
          className="h-11 rounded-thumb border border-surface-3 bg-surface px-3"
          value={text}
          maxLength={120}
          onChange={(e) => set({ ...v, text: e.target.value })}
        />
      </label>
      {aiTitle && (
        <button
          type="button"
          className="nc-pill mt-3 h-9 text-[13px]"
          disabled={text === aiTitle}
          onClick={() => set({ ...v, text: aiTitle })}
        >
          {t("editor.title.useAi")}
        </button>
      )}
      <div className="flex flex-wrap gap-x-6">
        <div>
          <Label>{t("editor.title.show")}</Label>
          <div className="flex flex-wrap gap-2">
            {SHOW.map((ms) => (
              <button
                key={String(ms)}
                type="button"
                {...pill(v.to_ms === ms)}
                onClick={() => set({ ...v, to_ms: ms })}
              >
                {ms == null
                  ? t("editor.title.whole")
                  : t("editor.title.sec", { n: ms / 1000 })}
              </button>
            ))}
          </div>
        </div>
        <div>
          <Label>{t("editor.title.position")}</Label>
          <div className="flex gap-2">
            {(["top_left", "center"] as const).map((a) => (
              <button
                key={a}
                type="button"
                {...pill(v.anchor === a)}
                onClick={() => set({ ...v, anchor: a })}
              >
                {t(a === "center" ? "editor.title.center" : "editor.title.top")}
              </button>
            ))}
          </div>
        </div>
      </div>
    </Card>
  )
}

// --- history ----------------------------------------------------------------

export function HistoryPanel({
  runId,
  clipId,
  active,
  dirty,
  viewing,
  onView,
  onRestored,
}: {
  runId: string
  clipId: string
  active: number
  dirty: boolean
  viewing: number | null
  onView: (v: ClipVersion | null) => void
  onRestored: (v: number) => void
}) {
  const t = useT()
  const locale = useLocale()
  const list = useQuery({
    queryKey: ["clipVersions", clipId, active],
    queryFn: () => editorApi.versions(runId, clipId),
  })
  const view = useMutation({
    mutationFn: (v: number) => editorApi.version(runId, clipId, v),
    onSuccess: onView,
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const restore = useMutation({
    mutationFn: (v: number) => editorApi.restore(runId, clipId, active, v),
    onSuccess: (_, v) => onRestored(v),
    onError: (err) => toast.error(errorText(err, locale)),
  })
  const rows = [...(list.data ?? [])].sort((a, b) => b.version - a.version)
  return (
    <Card title={t("editor.hist.title")} help={t("editor.hist.help")}>
      {list.isLoading && (
        <p className="text-sm text-text-muted">{t("common.loading")}</p>
      )}
      <ul className="grid">
        {rows.map((r) => (
          <li
            key={r.version}
            className="flex flex-wrap items-center gap-3 border-t border-surface-2 py-3 first:border-0"
          >
            <span
              className={`nc-tag ${r.version === active ? "nc-tag--ok" : "bg-surface-2"}`}
            >
              {r.version === active ? t("editor.hist.active") : `v${r.version}`}
            </span>
            <div className="min-w-0 flex-1">
              <b>{t("editor.hist.version", { v: r.version })}</b>
              <div className="text-[12.5px] text-text-muted">
                {r.createdByName ?? t("editor.hist.ai")} ·{" "}
                {fmtDateTime(locale, r.createdAt)}
                {r.refit && ` · ${t("editor.hist.pending")}`}
              </div>
            </div>
            {r.version !== active && (
              <>
                <button
                  type="button"
                  {...pill(viewing === r.version)}
                  disabled={view.isPending}
                  onClick={() =>
                    viewing === r.version
                      ? onView(null)
                      : view.mutate(r.version)
                  }
                >
                  {t("editor.hist.view")}
                </button>
                <button
                  type="button"
                  className="nc-pill h-9 text-[13px]"
                  disabled={r.refit || restore.isPending}
                  onClick={() => {
                    const msg = t(
                      dirty
                        ? "editor.hist.confirmDirty"
                        : "editor.hist.confirm",
                      { v: r.version }
                    )
                    if (window.confirm(msg)) restore.mutate(r.version)
                  }}
                >
                  {t("editor.hist.restore")}
                </button>
              </>
            )}
          </li>
        ))}
      </ul>
    </Card>
  )
}
