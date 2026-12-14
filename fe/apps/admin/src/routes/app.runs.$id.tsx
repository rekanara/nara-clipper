// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { RunPage } from "@/features/clipper/run-page"

export const Route = createFileRoute("/app/runs/$id")({
  component: function Run() {
    const { id } = Route.useParams()
    return <RunPage key={id} id={id} />
  },
})
