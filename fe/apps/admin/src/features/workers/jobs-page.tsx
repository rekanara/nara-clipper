// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { JOB_STATUSES, type JobResponse, type JobStatus } from "@app/contracts"
import { Badge } from "@app/ui/components/badge"
import { Button } from "@app/ui/components/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@app/ui/components/select"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@app/ui/components/table"
import {
  ListCard,
  ListToolbar,
  Pagination,
  TableState,
} from "@/components/list-controls"
import { PageHeader } from "@/components/page"
import { RequirePermission } from "@/features/auth/require-permission"
import { useAuth } from "@/lib/auth-context"
import { jobsApi } from "@/features/workers/api"

const ANY = "any"
const statusVariant: Record<JobStatus, "success" | "danger" | "neutral"> = {
  QUEUED: "neutral",
  CLAIMED: "neutral",
  RUNNING: "neutral",
  SUCCEEDED: "success",
  FAILED: "danger",
  CANCELED: "neutral",
}
const live = (j: JobResponse) =>
  j.status === "QUEUED" || j.status === "CLAIMED" || j.status === "RUNNING"

export function JobsPage() {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState(ANY)
  const canManage = useAuth().can("jobs", "manage")
  const queryClient = useQueryClient()
  const jobs = useQuery({
    queryKey: ["jobs", page, status],
    queryFn: () =>
      jobsApi.list({
        page,
        limit: 20,
        status: status === ANY ? undefined : (status as JobStatus),
      }),
    refetchInterval: 5_000,
  })
  const onDone = (msg: string) => async () => {
    toast.success(msg)
    await queryClient.invalidateQueries({ queryKey: ["jobs"] })
  }
  const retry = useMutation({
    mutationFn: jobsApi.retry,
    onSuccess: onDone("Job queued again"),
    onError: (err) => toast.error(err.message),
  })
  const cancel = useMutation({
    mutationFn: jobsApi.cancel,
    onSuccess: onDone("Cancel requested"),
    onError: (err) => toast.error(err.message),
  })

  return (
    <RequirePermission resource="jobs" action="view">
      <PageHeader
        title="Jobs"
        description="Worker queue: stages, attempts and errors."
      />
      <ListCard>
        <ListToolbar>
          <Select
            value={status}
            onValueChange={(v) => {
              setStatus(v)
              setPage(1)
            }}
          >
            <SelectTrigger className="w-44">
              <SelectValue placeholder="All statuses" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ANY}>All statuses</SelectItem>
              {JOB_STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {s}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ListToolbar>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Kind</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Progress</TableHead>
              <TableHead>Attempts</TableHead>
              <TableHead>Created</TableHead>
              <TableHead>Error</TableHead>
              {canManage && (
                <TableHead className="text-right">Actions</TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableState
              colSpan={canManage ? 7 : 6}
              loading={jobs.isLoading}
              empty={jobs.data?.data.length === 0}
              error={jobs.error}
              emptyText="No jobs found."
            />
            {jobs.data?.data.map((j) => (
              <TableRow key={j.id}>
                <TableCell>
                  {j.kind}
                  {j.chunkIndex !== null && ` #${j.chunkIndex}`}
                </TableCell>
                <TableCell>
                  <Badge variant={statusVariant[j.status]}>
                    {j.cancelRequested && live(j) ? "CANCELING" : j.status}
                  </Badge>
                </TableCell>
                <TableCell>{Math.round(j.progress * 100)}%</TableCell>
                <TableCell>
                  {j.attempts}/{j.maxAttempts}
                </TableCell>
                <TableCell>{new Date(j.createdAt).toLocaleString()}</TableCell>
                <TableCell className="max-w-sm truncate" title={j.error ?? ""}>
                  {j.errorCode ?? "—"}
                </TableCell>
                {canManage && (
                  <TableCell className="space-x-2 text-right">
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={
                        !(j.status === "FAILED" || j.status === "CANCELED") ||
                        retry.isPending
                      }
                      onClick={() => retry.mutate(j.id)}
                    >
                      Retry
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={
                        !live(j) || j.cancelRequested || cancel.isPending
                      }
                      onClick={() => cancel.mutate(j.id)}
                    >
                      Cancel
                    </Button>
                  </TableCell>
                )}
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <Pagination
          page={page}
          totalPages={jobs.data?.meta.totalPages ?? 1}
          onPageChange={setPage}
        />
      </ListCard>
    </RequirePermission>
  )
}
