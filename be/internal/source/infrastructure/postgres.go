// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package infrastructure stores sources and uploads in Postgres (tenant
// tables, RLS) and adapts the object store.
package infrastructure

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/source/domain"
)

type Repository struct{ DB *postgres.DB }

func toSource(s store.Source) domain.Source {
	return domain.Source{
		ID: s.ID, OwnerID: s.OwnerID, Kind: s.Kind, Status: s.Status, Filename: s.Filename, URL: s.Url, VideoID: s.VideoID,
		SHA256: s.Sha256, SizeBytes: s.SizeBytes, DurationMs: s.DurationMs, RightsConfirmedAt: s.RightsConfirmedAt,
		ErrorCode: s.ErrorCode, ExpiresAt: s.ExpiresAt, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, StorageKey: s.StorageKey,
	}
}

func toUpload(u store.UploadSession) domain.Upload {
	return domain.Upload{
		ID: u.ID, Filename: u.Filename, SizeBytes: u.SizeBytes, PartSize: u.PartSize, PartCount: domain.Parts(u.SizeBytes),
		SHA256: u.Sha256, Status: u.Status, ExpiresAt: u.ExpiresAt, OwnerID: u.OwnerID, StorageKey: u.StorageKey, S3UploadID: u.S3UploadID,
	}
}

func (r Repository) CreateUpload(ctx context.Context, u domain.Upload, expires time.Time) (domain.Upload, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (domain.Upload, error) {
		row, err := q.CreateUploadSession(ctx, store.CreateUploadSessionParams{
			ID: u.ID, TenantID: kernel.TenantFrom(ctx), OwnerID: u.OwnerID, Filename: u.Filename, SizeBytes: u.SizeBytes,
			PartSize: u.PartSize, Sha256: u.SHA256, StorageKey: u.StorageKey, S3UploadID: u.S3UploadID, ExpiresAt: expires,
		})
		return toUpload(row), err
	})
}

func (r Repository) Upload(ctx context.Context, id, ownerID string) (domain.Upload, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (domain.Upload, error) {
		row, err := q.GetUploadSession(ctx, store.GetUploadSessionParams{ID: id, OwnerID: ownerID})
		return toUpload(row), postgres.Err(err)
	})
}

func (r Repository) SetUploadStatus(ctx context.Context, id, status string) (bool, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (bool, error) {
		n, err := q.SetUploadStatus(ctx, store.SetUploadStatusParams{ID: id, Status: status})
		return n > 0, err
	})
}

func (r Repository) CreateSource(ctx context.Context, s domain.Source, rightsBy *string) (domain.Source, bool, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.Source, error) {
		return q.CreateSource(ctx, store.CreateSourceParams{
			ID: s.ID, TenantID: kernel.TenantFrom(ctx), OwnerID: s.OwnerID, Kind: s.Kind, Status: s.Status,
			Filename: s.Filename, Url: s.URL, VideoID: s.VideoID, Sha256: s.SHA256, SizeBytes: s.SizeBytes,
			StorageKey: s.StorageKey, RightsConfirmedBy: rightsBy, RightsConfirmedAt: s.RightsConfirmedAt, ExpiresAt: s.ExpiresAt,
		})
	})
	if err = postgres.Err(err); errors.Is(err, kernel.ErrNotFound) { // ON CONFLICT DO NOTHING
		return domain.Source{}, false, nil
	}
	return toSource(row), err == nil, err
}

func (r Repository) one(ctx context.Context, fn func(ctx context.Context, q *store.Queries) (store.Source, error)) (domain.Source, error) {
	row, err := postgres.Run(ctx, r.DB, fn)
	return toSource(row), postgres.Err(err)
}

func (r Repository) Source(ctx context.Context, id string) (domain.Source, error) {
	return r.one(ctx, func(ctx context.Context, q *store.Queries) (store.Source, error) { return q.GetSource(ctx, id) })
}

func (r Repository) SourceBySHA(ctx context.Context, sha string) (domain.Source, error) {
	return r.one(ctx, func(ctx context.Context, q *store.Queries) (store.Source, error) { return q.SourceBySha(ctx, &sha) })
}

func (r Repository) SourceByVideo(ctx context.Context, videoID string) (domain.Source, error) {
	return r.one(ctx, func(ctx context.Context, q *store.Queries) (store.Source, error) {
		return q.SourceByVideo(ctx, &videoID)
	})
}

func (r Repository) ActiveDownloads(ctx context.Context, ownerID string) (int64, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int64, error) {
		return q.CountActiveDownloads(ctx, ownerID)
	})
}

func (r Repository) List(ctx context.Context, limit, offset int32) ([]domain.Source, int64, error) {
	var total int64
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.Source, error) {
		var err error
		if total, err = q.CountSources(ctx); err != nil {
			return nil, err
		}
		return q.ListSources(ctx, store.ListSourcesParams{Lim: limit, Off: offset})
	})
	out := make([]domain.Source, len(rows))
	for i, s := range rows {
		out[i] = toSource(s)
	}
	return out, total, err
}

// Storage adapts *storage.Store; a nil store makes the service answer 503.
type Storage struct{ Store *storage.Store }

func (s Storage) StartMultipart(ctx context.Context, key string) (string, error) {
	return s.Store.StartMultipart(ctx, key)
}

func (s Storage) PartURL(ctx context.Context, key, uploadID string, n int, sha string, ttl time.Duration) (string, http.Header, error) {
	return s.Store.PartURL(ctx, key, uploadID, n, sha, ttl)
}

func (s Storage) Parts(ctx context.Context, key, uploadID string) ([]domain.Part, error) {
	parts, err := s.Store.Parts(ctx, key, uploadID)
	out := make([]domain.Part, len(parts))
	for i, p := range parts {
		out[i] = domain.Part{Number: p.Number, Size: p.Size, ETag: p.ETag, SHA256: p.SHA256}
	}
	return out, err
}

func (s Storage) CompleteMultipart(ctx context.Context, key, uploadID string, parts []domain.Part) error {
	sp := make([]storage.Part, len(parts))
	for i, p := range parts {
		sp[i] = storage.Part{Number: p.Number, Size: p.Size, ETag: p.ETag, SHA256: p.SHA256}
	}
	return s.Store.CompleteMultipart(ctx, key, uploadID, sp)
}

func (s Storage) AbortMultipart(ctx context.Context, key, uploadID string) error {
	return s.Store.AbortMultipart(ctx, key, uploadID)
}

func (s Storage) Remove(ctx context.Context, key string) error { return s.Store.Remove(ctx, key) }

// Sweeper queries. Tenants is global; the rest run under the ctx tenant.

func (r Repository) Tenants(ctx context.Context) ([]string, error) {
	return r.DB.Q(ctx).ListWorkspaceIDs(ctx)
}

func (r Repository) ExpiredUploads(ctx context.Context) ([]domain.Upload, error) {
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.UploadSession, error) {
		return q.ExpiredUploads(ctx)
	})
	out := make([]domain.Upload, len(rows))
	for i, u := range rows {
		out[i] = toUpload(u)
	}
	return out, err
}

func (r Repository) ExpiredSources(ctx context.Context) ([]domain.Source, error) {
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.Source, error) {
		return q.ExpiredSources(ctx)
	})
	out := make([]domain.Source, len(rows))
	for i, s := range rows {
		out[i] = toSource(s)
	}
	return out, err
}

func (r Repository) Archive(ctx context.Context, id string) error {
	_, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (struct{}, error) {
		return struct{}{}, q.ArchiveSource(ctx, id)
	})
	return err
}

func (r Repository) KeyInUse(ctx context.Context, key string) (bool, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (bool, error) {
		if used, err := q.SourceKeyKnown(ctx, &key); err != nil || used {
			return used, err
		}
		return q.UploadKeyKnown(ctx, key)
	})
}

func (r Repository) ArtifactKnown(ctx context.Context, key string) (bool, error) {
	// analysis|renders / private / tenant / owner id / ...
	parts := strings.Split(key, "/")
	if len(parts) < 5 {
		return true, nil // not a layout we wrote: leave it alone
	}
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (bool, error) {
		if parts[0] == "analysis" {
			return q.AnalysisKnown(ctx, parts[3])
		}
		run, err := q.RunBundleKey(ctx, parts[3])
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		if strings.HasPrefix(parts[4], "bundle-") { // superseded ZIPs are orphans
			return run.BundleKey != nil && *run.BundleKey == key, nil
		}
		return true, nil
	})
}

func (r Repository) UsedBytes(ctx context.Context) (int64, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int64, error) {
		return q.StorageUsedBytes(ctx)
	})
}

func (s Storage) PendingMultiparts(ctx context.Context, prefix string) ([]domain.Pending, error) {
	rows, err := s.Store.PendingMultiparts(ctx, prefix)
	out := make([]domain.Pending, len(rows))
	for i, p := range rows {
		out[i] = domain.Pending{Key: p.Key, UploadID: p.UploadID, Started: p.Started}
	}
	return out, err
}

func (s Storage) Objects(ctx context.Context, prefix string) ([]domain.Object, error) {
	rows, err := s.Store.Objects(ctx, prefix)
	out := make([]domain.Object, len(rows))
	for i, o := range rows {
		out[i] = domain.Object{Key: o.Key, Modified: o.Modified}
	}
	return out, err
}
