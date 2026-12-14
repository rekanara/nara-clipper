// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
)

type txKey struct{}

// DB is the shared adapter: it implements kernel.Tx and hands repositories
// the query set bound to the transaction carried in ctx, if any.
type DB struct {
	Pool *pgxpool.Pool
	q    *store.Queries
}

func New(pool *pgxpool.Pool) *DB { return &DB{Pool: pool, q: store.New(pool)} }

// Do runs fn in one transaction. Nested calls join the outer transaction.
// A tenant in ctx (kernel.WithTenant) is set as app.tenant_id for the
// transaction, so RLS policies see it; tenant tables are only reachable here.
func (d *DB) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if t := kernel.TenantFrom(ctx); t != "" {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", t); err != nil {
				return err
			}
		}
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

// AppRole makes every pooled connection act as nara_app, the non-owner role
// RLS applies to. The server pool uses it; migrate and seed run as the owner.
func AppRole(pc *pgxpool.Config) {
	pc.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE nara_app")
		return err
	}
}

// TryLock takes a session advisory lock for the duration of fn and reports
// whether it ran; another instance holding the lock means skip, not wait.
func (d *DB) TryLock(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error) {
	conn, err := d.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var ok bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&ok); err != nil || !ok {
		return false, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key) //nolint:errcheck
	return true, fn(ctx)
}

// Q returns queries bound to the ctx transaction, or to the pool.
func (d *DB) Q(ctx context.Context) *store.Queries {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return d.q.WithTx(tx)
	}
	return d.q
}

// Err turns a missing row into kernel.ErrNotFound; other errors pass through.
func Err(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return kernel.ErrNotFound
	}
	return err
}

// IsUnique reports a unique violation on a constraint containing `on`.
func IsUnique(err error, on string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && strings.Contains(pg.ConstraintName, on)
}

// Run calls fn inside DB.Do with the bound queries and returns its value.
// Repositories of tenant tables use it so RLS always sees app.tenant_id.
func Run[T any](ctx context.Context, d *DB, fn func(ctx context.Context, q *store.Queries) (T, error)) (T, error) {
	var out T
	err := d.Do(ctx, func(ctx context.Context) error {
		var err error
		out, err = fn(ctx, d.Q(ctx))
		return err
	})
	return out, err
}
