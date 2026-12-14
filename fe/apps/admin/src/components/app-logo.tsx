// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { cn } from "@app/ui/lib/utils"
import symbolDark from "@/assets/nara-clipper-symbol-color-on-dark-small.svg"
import symbolLight from "@/assets/nara-clipper-symbol-color-on-light-small.svg"

/** Nara Clipper symbol, shown until a logo is uploaded in Settings. */
export function AppLogo({
  logoUrl,
  className,
}: {
  logoUrl?: string | null
  className?: string
}) {
  const cls = cn("size-7 shrink-0 object-contain", className)
  if (logoUrl) return <img src={logoUrl} alt="" className={cls} />
  return (
    <>
      <img src={symbolDark} alt="" className={cn(cls, "hidden dark:block")} />
      <img src={symbolLight} alt="" className={cn(cls, "dark:hidden")} />
    </>
  )
}
