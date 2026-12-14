// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"log/slog"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/source/domain"
)

// SweepLockKey is the advisory lock that keeps sweeping to one instance.
const SweepLockKey = 0x6e617261_0001 // "nara" 1

// Sweeper cleans storage per workspace: expired upload sessions, sources past
// their retention, and objects or multipart uploads nothing references.
type Sweeper struct {
	Repo  domain.SweepRepository
	Store domain.SweepStorage // nil: storage not configured, nothing to sweep
	// Lock runs fn only if this instance takes the lock (false = skipped).
	Lock func(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error)
	Now  func() time.Time
}

type SweepResult struct {
	Ran              bool `json:"ran"`
	UploadsAborted   int  `json:"uploadsAborted"`
	SourcesArchived  int  `json:"sourcesArchived"`
	OrphansRemoved   int  `json:"orphansRemoved"`
	MultipartAborted int  `json:"multipartAborted"`
}

func (s *Sweeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Run sweeps every interval until ctx ends.
func (s *Sweeper) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if r, err := s.Sweep(ctx); err != nil {
				slog.ErrorContext(ctx, "storage sweep failed", "err", err)
			} else if r.Ran {
				slog.InfoContext(ctx, "storage sweep", "result", r)
			}
		}
	}
}

// Sweep runs one pass over every workspace, if no other instance is.
func (s *Sweeper) Sweep(ctx context.Context) (SweepResult, error) {
	var r SweepResult
	if s.Store == nil {
		return r, nil
	}
	ran, err := s.Lock(ctx, SweepLockKey, func(ctx context.Context) error {
		tenants, err := s.Repo.Tenants(ctx)
		if err != nil {
			return err
		}
		for _, t := range tenants {
			if err := s.tenant(kernel.WithTenant(ctx, t), &r); err != nil {
				return err
			}
		}
		return nil
	})
	r.Ran = ran
	return r, err
}

func (s *Sweeper) tenant(ctx context.Context, r *SweepResult) error {
	uploads, err := s.Repo.ExpiredUploads(ctx)
	if err != nil {
		return err
	}
	for _, u := range uploads {
		if err := s.Store.AbortMultipart(ctx, u.StorageKey, u.S3UploadID); err != nil {
			return err
		}
		// Status update is idempotent; a stale row just gets aborted next time.
		if _, err := s.Repo.SetUploadStatus(ctx, u.ID, domain.UploadAborted); err != nil {
			return err
		}
		r.UploadsAborted++
	}

	sources, err := s.Repo.ExpiredSources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.StorageKey != nil {
			if err := s.Store.Remove(ctx, *src.StorageKey); err != nil {
				return err
			}
		}
		if err := s.Repo.Archive(ctx, src.ID); err != nil {
			return err
		}
		r.SourcesArchived++
	}

	cutoff := s.now().Add(-domain.OrphanAge)
	prefix := domain.Prefix(kernel.TenantFrom(ctx))
	pending, err := s.Store.PendingMultiparts(ctx, prefix)
	if err != nil {
		return err
	}
	for _, p := range pending {
		if p.Started.After(cutoff) {
			continue
		}
		if used, err := s.Repo.KeyInUse(ctx, p.Key); err != nil || used {
			if err != nil {
				return err
			}
			continue
		}
		if err := s.Store.AbortMultipart(ctx, p.Key, p.UploadID); err != nil {
			return err
		}
		r.MultipartAborted++
	}

	if err := s.orphans(ctx, prefix, cutoff, s.Repo.KeyInUse, r); err != nil {
		return err
	}
	for _, p := range domain.ArtifactPrefixes(kernel.TenantFrom(ctx)) {
		if err := s.orphans(ctx, p, cutoff, s.Repo.ArtifactKnown, r); err != nil {
			return err
		}
	}
	return nil
}

// orphans removes objects under prefix older than cutoff that known rejects.
func (s *Sweeper) orphans(ctx context.Context, prefix string, cutoff time.Time, known func(context.Context, string) (bool, error), r *SweepResult) error {
	objects, err := s.Store.Objects(ctx, prefix)
	if err != nil {
		return err
	}
	for _, o := range objects {
		if o.Modified.After(cutoff) {
			continue
		}
		if used, err := known(ctx, o.Key); err != nil || used {
			if err != nil {
				return err
			}
			continue
		}
		if err := s.Store.Remove(ctx, o.Key); err != nil {
			return err
		}
		r.OrphansRemoved++
	}
	return nil
}

// Usage is stored source bytes against the optional quota (PRD 6.5).
type Usage struct {
	UsedBytes  int64 `json:"usedBytes"`
	QuotaBytes int64 `json:"quotaBytes"`
	Warning    bool  `json:"warning"` // above 80% of the quota
}

func (s *Sweeper) Usage(ctx context.Context, quota int64) (Usage, error) {
	used, err := s.Repo.UsedBytes(ctx)
	return Usage{UsedBytes: used, QuotaBytes: quota, Warning: quota > 0 && used*5 > quota*4}, err
}
