// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import type { RunStatus } from "@app/contracts"
import { useT } from "@/i18n"
import { statusTag, toneClass } from "./status"

export function RunTag({
  status,
  extra,
}: {
  status: RunStatus
  extra?: string
}) {
  const t = useT()
  const { tone, key } = statusTag(status)
  return (
    <span className={toneClass[tone]}>
      {t(key)}
      {extra ? ` · ${extra}` : ""}
    </span>
  )
}
