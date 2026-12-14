// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState, type FormEvent } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import type {
  AiConnectionRequest,
  AiConnectionResponse,
  AiModelResponse,
} from "@app/contracts"
import { Badge } from "@app/ui/components/badge"
import { Button } from "@app/ui/components/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@app/ui/components/dialog"
import { Input } from "@app/ui/components/input"
import { Label } from "@app/ui/components/label"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@app/ui/components/table"
import { ConfirmAction } from "@/components/confirm-action"
import { ListCard, TableState } from "@/components/list-controls"
import { PageHeader } from "@/components/page"
import { RequirePermission } from "@/features/auth/require-permission"
import { aiApi } from "./api"

const selectClass =
  "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm shadow-xs"

const protocolLabel = {
  claude: "Claude-compatible",
  openai: "OpenAI-compatible",
}

type Editing<T> = T | "new" | null

/** Primary = the lowest enabled priority; equal priorities take turns (decision D50). */
export function chainRoles(models: AiModelResponse[]) {
  const enabled = models.filter((m) => m.enabled)
  const top = Math.min(...enabled.map((m) => m.priority))
  const count = (p: number) => enabled.filter((m) => m.priority === p).length
  return (m: AiModelResponse) => ({
    role: !m.enabled ? "off" : m.priority === top ? "primary" : "fallback",
    turns: m.enabled && count(m.priority) > 1,
  })
}

function TestCell({ c }: { c: AiConnectionResponse }) {
  const t = c.test
  if (!t) return <span className="text-muted-foreground">Not tested</span>
  if (t.status === "PENDING")
    return <Badge variant="warning">Testing… waits for a worker</Badge>
  if (t.status === "OK")
    return (
      <Badge variant="success">
        OK{t.ms != null ? ` · ${t.ms} ms` : ""}
        {t.model ? ` · ${t.model}` : ""}
      </Badge>
    )
  return (
    <div className="grid max-w-72 gap-1">
      <Badge variant="danger">Failed</Badge>
      <span
        className="truncate text-xs text-muted-foreground"
        title={t.error ?? ""}
      >
        {t.error}
      </span>
    </div>
  )
}

export function AiProviderPage() {
  const queryClient = useQueryClient()
  const connections = useQuery({
    queryKey: ["ai-connections"],
    queryFn: aiApi.connections,
    // A test runs on a worker: poll while one is pending.
    refetchInterval: (q) =>
      q.state.data?.some((c) => c.test?.status === "PENDING") ? 2000 : false,
  })
  const models = useQuery({ queryKey: ["ai-models"], queryFn: aiApi.models })
  const [conn, setConn] = useState<Editing<AiConnectionResponse>>(null)
  const [model, setModel] = useState<Editing<AiModelResponse>>(null)
  const [clearKey, setClearKey] = useState(false)
  const refresh = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: ["ai-connections"] }),
      queryClient.invalidateQueries({ queryKey: ["ai-models"] }),
    ])
  const onError = (err: Error) => toast.error(err.message)

  const saveConn = useMutation({
    mutationFn: (v: { id?: string; body: AiConnectionRequest }) =>
      v.id
        ? aiApi.updateConnection(v.id, v.body)
        : aiApi.createConnection(v.body),
    onSuccess: async () => {
      toast.success("Connection saved")
      setConn(null)
      await refresh()
    },
    onError,
  })
  const removeConn = useMutation({
    mutationFn: aiApi.removeConnection,
    onSuccess: refresh,
    onError,
  })
  const testConn = useMutation({
    mutationFn: aiApi.testConnection,
    onSuccess: refresh,
    onError,
  })
  const saveModel = useMutation({
    mutationFn: (v: {
      id?: string
      body: Parameters<typeof aiApi.createModel>[0]
    }) => (v.id ? aiApi.updateModel(v.id, v.body) : aiApi.createModel(v.body)),
    onSuccess: async () => {
      toast.success("Model saved")
      setModel(null)
      await refresh()
    },
    onError,
  })
  const removeModel = useMutation({
    mutationFn: aiApi.removeModel,
    onSuccess: refresh,
    onError,
  })

  function onSaveConn(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const key = String(form.get("apiKey") ?? "")
    const body: AiConnectionRequest = {
      name: String(form.get("name") ?? "").trim(),
      protocol: form.get("protocol") === "openai" ? "openai" : "claude",
      baseUrl: String(form.get("baseUrl") ?? "").trim() || null,
    }
    // Empty field keeps the stored key; "Remove key" clears it.
    if (clearKey) body.apiKey = ""
    else if (key) body.apiKey = key
    saveConn.mutate({ id: conn && conn !== "new" ? conn.id : undefined, body })
  }

  function onSaveModel(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    saveModel.mutate({
      id: model && model !== "new" ? model.id : undefined,
      body: {
        connectionId: String(form.get("connectionId")),
        model: String(form.get("model") ?? "").trim() || null,
        priority: Number(form.get("priority")),
        enabled: form.get("enabled") === "on",
      },
    })
  }

  const conns = connections.data ?? []
  const chain = models.data ?? []
  const byId = new Map(conns.map((c) => [c.id, c]))
  const role = chainRoles(chain)
  const editConn = conn && conn !== "new" ? conn : null
  const editModel = model && model !== "new" ? model : null

  return (
    <RequirePermission resource="aiProviders" action="manage">
      <PageHeader
        title="AI provider"
        description="Models that pick moments. Lower priority runs first; models with the same priority take turns, the next priority is the fallback. With no model, moments are picked with offline heuristics."
      />

      <section className="grid gap-3">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-lg font-semibold">Model chain</h2>
          <Button onClick={() => setModel("new")} disabled={conns.length === 0}>
            Add model
          </Button>
        </div>
        <ListCard>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Priority</TableHead>
                <TableHead>Model</TableHead>
                <TableHead>Connection</TableHead>
                <TableHead>Role</TableHead>
                <TableHead>Last used</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableState
                colSpan={6}
                loading={models.isLoading}
                empty={chain.length === 0}
                error={models.error}
                emptyText={
                  conns.length === 0
                    ? "Add a connection first, then its models."
                    : "No models: moments are picked with offline heuristics."
                }
              />
              {chain.map((m) => {
                const c = byId.get(m.connectionId)
                const r = role(m)
                return (
                  <TableRow key={m.id}>
                    <TableCell className="tabular-nums">{m.priority}</TableCell>
                    <TableCell className="font-mono text-xs">
                      {m.model ?? "default (claude-opus-5-5)"}
                    </TableCell>
                    <TableCell>{c?.name ?? "—"}</TableCell>
                    <TableCell className="space-x-1">
                      {r.role === "off" ? (
                        <Badge variant="neutral">Off</Badge>
                      ) : r.role === "primary" ? (
                        <Badge variant="soft">Primary</Badge>
                      ) : (
                        <Badge variant="neutral">Fallback</Badge>
                      )}
                      {r.turns && <Badge variant="outline">Takes turns</Badge>}
                    </TableCell>
                    <TableCell>
                      {m.lastUsedAt
                        ? new Date(m.lastUsedAt).toLocaleString()
                        : "—"}
                    </TableCell>
                    <TableCell className="space-x-2 text-right">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setModel(m)}
                      >
                        Edit
                      </Button>
                      <ConfirmAction
                        trigger={
                          <Button size="sm" variant="destructive">
                            Delete
                          </Button>
                        }
                        title="Remove model?"
                        description="Runs stop using it. The connection stays."
                        onConfirm={() => removeModel.mutate(m.id)}
                      />
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </ListCard>
      </section>

      <section className="mt-8 grid gap-3">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-lg font-semibold">Connections</h2>
          <Button
            onClick={() => {
              setClearKey(false)
              setConn("new")
            }}
          >
            Add connection
          </Button>
        </div>
        <ListCard>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Protocol</TableHead>
                <TableHead>Base URL</TableHead>
                <TableHead>API key</TableHead>
                <TableHead>Test</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableState
                colSpan={6}
                loading={connections.isLoading}
                empty={conns.length === 0}
                error={connections.error}
                emptyText="No connections yet."
              />
              {conns.map((c) => (
                <TableRow key={c.id}>
                  <TableCell>{c.name}</TableCell>
                  <TableCell>{protocolLabel[c.protocol]}</TableCell>
                  <TableCell className="font-mono text-xs">
                    {c.baseUrl ?? "default"}
                  </TableCell>
                  <TableCell className="font-mono text-xs">
                    {c.hasKey ? c.keyHint : "none"}
                  </TableCell>
                  <TableCell>
                    <TestCell c={c} />
                  </TableCell>
                  <TableCell className="space-x-2 text-right whitespace-nowrap">
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={c.test?.status === "PENDING"}
                      onClick={() => testConn.mutate(c.id)}
                    >
                      Test
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setClearKey(false)
                        setConn(c)
                      }}
                    >
                      Edit
                    </Button>
                    <ConfirmAction
                      trigger={
                        <Button size="sm" variant="destructive">
                          Delete
                        </Button>
                      }
                      title="Delete connection?"
                      description="Its key is erased and its models leave the chain."
                      onConfirm={() => removeConn.mutate(c.id)}
                    />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </ListCard>
      </section>

      <Dialog open={conn !== null} onOpenChange={(v) => !v && setConn(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {editConn ? "Edit connection" : "Add connection"}
            </DialogTitle>
            <DialogDescription>
              OpenAI-compatible endpoints include local models (Ollama, vLLM).
              The test runs on a worker, so it checks the worker's network.
            </DialogDescription>
          </DialogHeader>
          <form
            id="ai-connection"
            key={editConn?.id ?? "new"}
            onSubmit={onSaveConn}
            className="grid gap-4"
          >
            <div className="grid gap-2">
              <Label htmlFor="name">Name</Label>
              <Input
                id="name"
                name="name"
                required
                maxLength={80}
                defaultValue={editConn?.name ?? ""}
                placeholder="e.g. Claude, GPU server"
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="protocol">Protocol</Label>
              <select
                id="protocol"
                name="protocol"
                defaultValue={editConn?.protocol ?? "claude"}
                className={selectClass}
              >
                <option value="claude">{protocolLabel.claude}</option>
                <option value="openai">{protocolLabel.openai}</option>
              </select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="baseUrl">Base URL</Label>
              <Input
                id="baseUrl"
                name="baseUrl"
                maxLength={500}
                defaultValue={editConn?.baseUrl ?? ""}
                placeholder="Default for the protocol, e.g. http://localhost:11434/v1"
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
                  editConn?.hasKey
                    ? `Saved (${editConn.keyHint}). Leave empty to keep it.`
                    : "Not set"
                }
              />
              <p className="text-xs text-muted-foreground">
                Stored encrypted. It is never shown again.
              </p>
              {editConn?.hasKey && (
                <label className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={clearKey}
                    onChange={(e) => setClearKey(e.target.checked)}
                  />
                  Remove the saved key
                </label>
              )}
            </div>
          </form>
          <DialogFooter>
            <Button
              type="submit"
              form="ai-connection"
              disabled={saveConn.isPending}
            >
              Save connection
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={model !== null} onOpenChange={(v) => !v && setModel(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editModel ? "Edit model" : "Add model"}</DialogTitle>
            <DialogDescription>
              Give two models the same priority to spread runs across them; a
              higher number is only used when the ones before it fail.
            </DialogDescription>
          </DialogHeader>
          <form
            id="ai-model"
            key={editModel?.id ?? "new"}
            onSubmit={onSaveModel}
            className="grid gap-4"
          >
            <div className="grid gap-2">
              <Label htmlFor="connectionId">Connection</Label>
              <select
                id="connectionId"
                name="connectionId"
                defaultValue={editModel?.connectionId ?? conns[0]?.id}
                className={selectClass}
              >
                {conns.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name} ({protocolLabel[c.protocol]})
                  </option>
                ))}
              </select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="model">Model</Label>
              <Input
                id="model"
                name="model"
                maxLength={200}
                defaultValue={editModel?.model ?? ""}
                placeholder="e.g. claude-sonnet-5-5 or qwen3:32b; empty = claude-opus-5-5"
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="priority">Priority</Label>
              <Input
                id="priority"
                name="priority"
                type="number"
                min={1}
                max={99}
                required
                defaultValue={
                  editModel?.priority ??
                  Math.min(99, Math.max(0, ...chain.map((m) => m.priority)) + 1)
                }
              />
            </div>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                name="enabled"
                defaultChecked={editModel?.enabled ?? true}
              />
              Enabled
            </label>
          </form>
          <DialogFooter>
            <Button
              type="submit"
              form="ai-model"
              disabled={saveModel.isPending}
            >
              Save model
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </RequirePermission>
  )
}
