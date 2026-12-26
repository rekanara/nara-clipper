// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { createFileRoute } from "@tanstack/react-router"
import { EditorPage } from "@/features/editor/editor-page"
import { requireSession } from "@/features/shell/app-shell"

export const Route = createFileRoute("/app_/runs/$id/clips/$clipId/edit")({
  beforeLoad: requireSession,
  component: function Edit() {
    const { id, clipId } = Route.useParams()
    return <EditorPage key={clipId} runId={id} clipId={clipId} />
  },
})
