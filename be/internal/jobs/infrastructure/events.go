// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package infrastructure

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Channel is the Postgres NOTIFY channel the run triggers write to
// (migration 00005): payload = run id, or "a:<analysis id>".
const Channel = "nara_run"

// Hub fans Postgres notifications out to the SSE streams of this instance
// (PRD 6.5 "Skala server"): one LISTEN connection per instance, not per client.
type Hub struct {
	Pool *pgxpool.Pool

	mu     sync.Mutex
	subs   map[string]map[*Sub]struct{}
	done   chan struct{}
	closed bool
}

// Sub is one stream's wake-up signal; C holds at most one pending wake-up.
type Sub struct {
	C    chan struct{}
	keys []string
}

func NewHub(pool *pgxpool.Pool) *Hub {
	return &Hub{Pool: pool, subs: map[string]map[*Sub]struct{}{}, done: make(chan struct{})}
}

// Done is closed when the server shuts down, so streams can tell clients to reconnect.
func (h *Hub) Done() <-chan struct{} { return h.done }

func (h *Hub) Subscribe(keys ...string) *Sub {
	s := &Sub{C: make(chan struct{}, 1)}
	for _, k := range keys {
		h.Watch(s, k)
	}
	return s
}

// Watch adds a key (a run id or "a:<analysis id>") to a subscription.
func (h *Hub) Watch(s *Sub, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range s.keys {
		if k == key {
			return
		}
	}
	s.keys = append(s.keys, key)
	if h.subs[key] == nil {
		h.subs[key] = map[*Sub]struct{}{}
	}
	h.subs[key][s] = struct{}{}
}

func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range s.keys {
		delete(h.subs[k], s)
		if len(h.subs[k]) == 0 {
			delete(h.subs, k)
		}
	}
}

func (h *Hub) notify(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs[key] {
		select {
		case s.C <- struct{}{}:
		default: // a wake-up is already pending
		}
	}
}

// Run listens until ctx ends, reconnecting after errors. Streams catch up
// on reconnect because every wake-up re-reads the whole run.
func (h *Hub) Run(ctx context.Context) {
	defer func() {
		h.mu.Lock()
		if !h.closed {
			h.closed = true
			close(h.done)
		}
		h.mu.Unlock()
	}()
	for ctx.Err() == nil {
		if err := h.listen(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "run events: listen failed, retrying", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func (h *Hub) listen(ctx context.Context) error {
	pc, err := h.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection carries LISTEN state; never hand it back to the pool.
	conn := pc.Hijack()
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return err
	}
	// Notifications sent while disconnected are lost: wake every stream once.
	h.mu.Lock()
	keys := make([]string, 0, len(h.subs))
	for k := range h.subs {
		keys = append(keys, k)
	}
	h.mu.Unlock()
	for _, k := range keys {
		h.notify(k)
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		h.notify(n.Payload)
	}
}
