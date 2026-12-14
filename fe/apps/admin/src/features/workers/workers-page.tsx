// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState, type FormEvent } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { Badge } from "@app/ui/components/badge"
import { Button } from "@app/ui/components/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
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
import { workersApi } from "@/features/workers/api"

const statusVariant = {
  ONLINE: "success",
  OFFLINE: "danger",
  NEW: "neutral",
} as const

export function WorkersPage() {
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState<string | null>(null)
  const queryClient = useQueryClient()
  const workers = useQuery({
    queryKey: ["workers"],
    queryFn: workersApi.list,
    refetchInterval: 10_000,
  })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["workers"] })
  const create = useMutation({
    mutationFn: workersApi.create,
    onSuccess: async (res) => {
      setToken(res.token)
      toast.success("Worker created")
      await refresh()
    },
    onError: (err) => toast.error(err.message),
  })
  const remove = useMutation({
    mutationFn: workersApi.remove,
    onSuccess: refresh,
    onError: (err) => toast.error(err.message),
  })

  function onCreate(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    create.mutate({
      name: String(form.get("name")),
      shared: form.get("shared") === "on",
    })
  }

  return (
    <RequirePermission resource="workers" action="manage">
      <PageHeader
        title="Workers"
        description="Machines that run analysis and render jobs. The token is shown once."
        actions={
          <Dialog
            open={open}
            onOpenChange={(v) => {
              setOpen(v)
              if (!v) setToken(null)
            }}
          >
            <DialogTrigger asChild>
              <Button>Add worker</Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Add worker</DialogTitle>
              </DialogHeader>
              {token ? (
                <div className="grid gap-2">
                  <Label htmlFor="workerToken">Copy this token now</Label>
                  <Input id="workerToken" value={token} readOnly />
                  <p className="text-sm text-muted-foreground">
                    Run:{" "}
                    <code>naraclipper worker --server URL --token TOKEN</code>
                  </p>
                </div>
              ) : (
                <form
                  id="create-worker"
                  onSubmit={onCreate}
                  className="grid gap-4"
                >
                  <div className="grid gap-2">
                    <Label htmlFor="name">Name</Label>
                    <Input id="name" name="name" required maxLength={80} />
                  </div>
                  <label className="flex items-center gap-2 text-sm">
                    <input type="checkbox" name="shared" />
                    Shared across all workspaces (super admin)
                  </label>
                </form>
              )}
              <DialogFooter>
                {token ? (
                  <Button onClick={() => setOpen(false)}>Done</Button>
                ) : (
                  <Button
                    type="submit"
                    form="create-worker"
                    disabled={create.isPending}
                  >
                    Create
                  </Button>
                )}
              </DialogFooter>
            </DialogContent>
          </Dialog>
        }
      />
      <ListCard>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Engine</TableHead>
              <TableHead>Job</TableHead>
              <TableHead>Last seen</TableHead>
              <TableHead className="text-right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableState
              colSpan={6}
              loading={workers.isLoading}
              empty={workers.data?.length === 0}
              error={workers.error}
              emptyText="No workers yet."
            />
            {workers.data?.map((w) => (
              <TableRow key={w.id}>
                <TableCell>
                  {w.name}
                  {w.shared && (
                    <Badge variant="neutral" className="ml-2">
                      shared
                    </Badge>
                  )}
                </TableCell>
                <TableCell>
                  <Badge variant={statusVariant[w.status]}>{w.status}</Badge>
                </TableCell>
                <TableCell>{w.engineVersion ?? "—"}</TableCell>
                <TableCell className="font-mono text-xs">
                  {w.jobId ? w.jobId.slice(0, 8) : "idle"}
                </TableCell>
                <TableCell>
                  {w.lastSeenAt ? new Date(w.lastSeenAt).toLocaleString() : "—"}
                </TableCell>
                <TableCell className="text-right">
                  <ConfirmAction
                    trigger={
                      <Button size="sm" variant="destructive">
                        Delete
                      </Button>
                    }
                    title="Delete worker?"
                    description="Its token stops working and any job it holds goes back to the queue."
                    onConfirm={() => remove.mutate(w.id)}
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </ListCard>
    </RequirePermission>
  )
}
