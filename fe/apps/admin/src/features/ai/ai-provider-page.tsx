// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

import { useState, type FormEvent } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import type { AiProviderRequest } from "@app/contracts"
import { Button } from "@app/ui/components/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@app/ui/components/card"
import { Input } from "@app/ui/components/input"
import { Label } from "@app/ui/components/label"
import { PageHeader } from "@/components/page"
import { RequirePermission } from "@/features/auth/require-permission"
import { aiProviderApi } from "./api"

const selectClass =
  "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm shadow-xs"

export function AiProviderPage() {
  const queryClient = useQueryClient()
  const provider = useQuery({
    queryKey: ["ai-provider"],
    queryFn: aiProviderApi.get,
  })
  const [clearKey, setClearKey] = useState(false)
  const save = useMutation({
    mutationFn: aiProviderApi.update,
    onSuccess: async (data) => {
      toast.success("AI provider saved")
      setClearKey(false)
      queryClient.setQueryData(["ai-provider"], data)
    },
  })

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const key = String(form.get("apiKey") ?? "")
    const model = String(form.get("model") ?? "").trim()
    const body: AiProviderRequest = {
      protocol: form.get("protocol") === "openai" ? "openai" : "claude",
      baseUrl: String(form.get("baseUrl") ?? "").trim() || null,
      models: model ? { moments: model } : {},
    }
    // Empty field keeps the stored key; "Remove key" clears it.
    if (clearKey) body.apiKey = ""
    else if (key) body.apiKey = key
    save.mutate(body)
  }

  const data = provider.data
  return (
    <RequirePermission resource="aiProviders" action="manage">
      <PageHeader
        title="AI provider"
        description="The model that picks moments for this workspace."
      />
      {data && (
        <form onSubmit={onSubmit} key={data.updatedAt ?? "new"}>
          <Card className="max-w-2xl">
            <CardHeader>
              <CardTitle>Provider</CardTitle>
              <CardDescription>
                OpenAI-compatible endpoints include local models (Ollama, vLLM).
                Without a provider, clips are picked with offline heuristics.
              </CardDescription>
            </CardHeader>
            <CardContent className="grid gap-4">
              <div className="grid gap-2">
                <Label htmlFor="protocol">Protocol</Label>
                <select
                  id="protocol"
                  name="protocol"
                  defaultValue={data.protocol}
                  className={selectClass}
                >
                  <option value="claude">Claude-compatible</option>
                  <option value="openai">OpenAI-compatible</option>
                </select>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="baseUrl">Base URL</Label>
                <Input
                  id="baseUrl"
                  name="baseUrl"
                  maxLength={500}
                  defaultValue={data.baseUrl ?? ""}
                  placeholder="Default for the protocol, e.g. http://localhost:11434/v1"
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="model">Model for moments</Label>
                <Input
                  id="model"
                  name="model"
                  maxLength={200}
                  defaultValue={data.models.moments ?? ""}
                  placeholder="Default: claude-opus-5-5"
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="apiKey">API key</Label>
                <Input
                  id="apiKey"
                  name="apiKey"
                  type="password"
                  autoComplete="off"
                  maxLength={500}
                  disabled={clearKey}
                  placeholder={
                    data.hasKey
                      ? `Saved (${data.keyHint}). Leave empty to keep it.`
                      : "Not set"
                  }
                />
                <p className="text-xs text-muted-foreground">
                  Stored encrypted. It is never shown again.
                </p>
              </div>
            </CardContent>
            <CardFooter className="justify-between gap-3">
              {data.hasKey ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setClearKey((v) => !v)}
                >
                  {clearKey ? "Keep key" : "Remove key"}
                </Button>
              ) : (
                <span />
              )}
              <Button disabled={save.isPending}>Save provider</Button>
            </CardFooter>
          </Card>
        </form>
      )}
    </RequirePermission>
  )
}
