// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package application holds the upload and source use cases.
package application

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/source/domain"
)

// PartURLTTL is how long a signed part upload stays valid (PRD 6.7).
const PartURLTTL = 15 * time.Minute

type Service struct {
	Repo   domain.Repository
	Store  domain.Storage // nil when object storage is not configured
	Audit  kernel.Auditor
	Limits func(ctx context.Context) domain.Limits
	Now    func() time.Time
	Tx     kernel.Tx
	// EnqueueDownload queues the worker download of a link source (jobs module).
	EnqueueDownload func(ctx context.Context, sourceID string) error
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) storage() (domain.Storage, error) {
	if s.Store == nil {
		return nil, kernel.ErrStorageUnavailable
	}
	return s.Store, nil
}

func (s *Service) expires(ctx context.Context) *time.Time {
	t := s.now().Add(time.Duration(s.Limits(ctx).SourceRetentionDays) * 24 * time.Hour)
	return &t
}

// Started is a new upload session, or the existing source when the
// workspace already holds a file with this checksum (nothing to upload).
type Started struct {
	Upload *domain.Upload `json:"upload"`
	Source *domain.Source `json:"source"`
}

// StartUpload opens a multipart upload for a file of size bytes.
func (s *Service) StartUpload(ctx context.Context, filename string, size int64, sha string) (Started, error) {
	st, err := s.storage()
	if err != nil {
		return Started{}, err
	}
	if size > s.Limits(ctx).UploadMaxBytes {
		return Started{}, domain.ErrTooLarge
	}
	if src, err := s.Repo.SourceBySHA(ctx, sha); err == nil {
		return Started{Source: &src}, nil
	} else if !errors.Is(err, kernel.ErrNotFound) {
		return Started{}, err
	}
	id := kernel.NewID()
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(filename)), ".")
	if ext == "" || len(ext) > 8 {
		ext = "bin"
	}
	key := storage.Key("sources", kernel.TenantFrom(ctx), id, ext, s.now())
	s3ID, err := st.StartMultipart(ctx, key)
	if err != nil {
		return Started{}, err
	}
	u, err := s.Repo.CreateUpload(ctx, domain.Upload{
		ID: id, Filename: filename, SizeBytes: size, PartSize: domain.PartSize, SHA256: sha,
		OwnerID: kernel.PrincipalFrom(ctx).ID, StorageKey: key, S3UploadID: s3ID,
	}, s.now().Add(domain.UploadTTL))
	if err != nil {
		_ = st.AbortMultipart(context.WithoutCancel(ctx), key, s3ID)
		return Started{}, err
	}
	return Started{Upload: &u}, nil
}

func (s *Service) open(ctx context.Context, id string) (domain.Upload, error) {
	u, err := s.Repo.Upload(ctx, id, kernel.PrincipalFrom(ctx).ID)
	if errors.Is(err, kernel.ErrNotFound) {
		return u, domain.ErrUploadNotFound
	}
	if err != nil {
		return u, err
	}
	if u.Status != domain.UploadOpen {
		return u, domain.ErrUploadClosed
	}
	if s.now().After(u.ExpiresAt) {
		return u, domain.ErrUploadExpired
	}
	return u, nil
}

// PartURL signs the PUT for part n, bound to that part's sha256.
func (s *Service) PartURL(ctx context.Context, id string, n int, sha string) (string, http.Header, error) {
	st, err := s.storage()
	if err != nil {
		return "", nil, err
	}
	u, err := s.open(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if n < 1 || n > u.PartCount {
		return "", nil, domain.ErrBadPart
	}
	return st.PartURL(ctx, u.StorageKey, u.S3UploadID, n, sha, PartURLTTL)
}

// Progress is the session plus the part numbers storage already holds.
type Progress struct {
	domain.Upload
	Uploaded []int `json:"uploadedParts"`
}

// Status lets a client resume: it skips the parts already uploaded.
func (s *Service) Status(ctx context.Context, id string) (Progress, error) {
	st, err := s.storage()
	if err != nil {
		return Progress{}, err
	}
	u, err := s.Repo.Upload(ctx, id, kernel.PrincipalFrom(ctx).ID)
	if errors.Is(err, kernel.ErrNotFound) {
		return Progress{}, domain.ErrUploadNotFound
	}
	if err != nil {
		return Progress{}, err
	}
	p := Progress{Upload: u, Uploaded: []int{}}
	if u.Status != domain.UploadOpen {
		return p, nil
	}
	parts, err := st.Parts(ctx, u.StorageKey, u.S3UploadID)
	if err != nil {
		return p, err
	}
	for _, part := range parts {
		p.Uploaded = append(p.Uploaded, part.Number)
	}
	return p, nil
}

// verify checks the stored parts form the declared file: every part present,
// full-size except the last, total size equal, composite checksum equal.
func verify(u domain.Upload, parts []domain.Part) error {
	sort.Slice(parts, func(i, j int) bool { return parts[i].Number < parts[j].Number })
	var missing []string
	var total int64
	sums := make([][]byte, 0, len(parts))
	have := map[int]domain.Part{}
	for _, p := range parts {
		have[p.Number] = p
	}
	for n := 1; n <= u.PartCount; n++ {
		p, ok := have[n]
		if !ok {
			missing = append(missing, fmt.Sprint(n))
			continue
		}
		if n < u.PartCount && p.Size != u.PartSize {
			return domain.ErrUploadIncomplete.WithDetail(fmt.Sprintf("part %d has %d bytes, want %d", n, p.Size, u.PartSize))
		}
		sum, err := base64.StdEncoding.DecodeString(p.SHA256)
		if err != nil || len(sum) != 32 {
			return domain.ErrUploadIncomplete.WithDetail(fmt.Sprintf("part %d has no checksum", n))
		}
		total += p.Size
		sums = append(sums, sum)
	}
	if len(missing) > 0 {
		return domain.ErrUploadIncomplete.WithDetail("missing parts: " + strings.Join(missing, ","))
	}
	if len(parts) != u.PartCount || total != u.SizeBytes {
		return domain.ErrUploadIncomplete.WithDetail(fmt.Sprintf("got %d bytes in %d parts, want %d bytes", total, len(parts), u.SizeBytes))
	}
	if domain.CompositeSHA256(sums) != u.SHA256 {
		return domain.ErrChecksumMismatch
	}
	return nil
}

// CompleteUpload verifies the parts and assembles the object.
func (s *Service) CompleteUpload(ctx context.Context, id string) (domain.Upload, error) {
	st, err := s.storage()
	if err != nil {
		return domain.Upload{}, err
	}
	u, err := s.open(ctx, id)
	if err != nil {
		return u, err
	}
	parts, err := st.Parts(ctx, u.StorageKey, u.S3UploadID)
	if err != nil {
		return u, err
	}
	if err := verify(u, parts); err != nil {
		return u, err
	}
	if err := st.CompleteMultipart(ctx, u.StorageKey, u.S3UploadID, parts); err != nil {
		return u, err
	}
	if ok, err := s.Repo.SetUploadStatus(ctx, id, domain.UploadCompleted); err != nil || !ok {
		return u, errors.Join(err, domain.ErrUploadClosed)
	}
	u.Status = domain.UploadCompleted
	return u, nil
}

// AbortUpload drops the session and its stored parts.
func (s *Service) AbortUpload(ctx context.Context, id string) error {
	st, err := s.storage()
	if err != nil {
		return err
	}
	u, err := s.Repo.Upload(ctx, id, kernel.PrincipalFrom(ctx).ID)
	if errors.Is(err, kernel.ErrNotFound) {
		return domain.ErrUploadNotFound
	}
	if err != nil {
		return err
	}
	if u.Status != domain.UploadOpen {
		return domain.ErrUploadClosed
	}
	if err := st.AbortMultipart(ctx, u.StorageKey, u.S3UploadID); err != nil {
		return err
	}
	_, err = s.Repo.SetUploadStatus(ctx, id, domain.UploadAborted)
	return err
}

// Created is a source and whether it already existed (deduplicated).
type Created struct {
	Source    domain.Source `json:"source"`
	Duplicate bool          `json:"duplicate"`
}

// FromUpload turns a completed upload into a READY source. A file already in
// the workspace (same checksum) returns that source and drops the new copy.
func (s *Service) FromUpload(ctx context.Context, uploadID string) (Created, error) {
	st, err := s.storage()
	if err != nil {
		return Created{}, err
	}
	u, err := s.Repo.Upload(ctx, uploadID, kernel.PrincipalFrom(ctx).ID)
	if errors.Is(err, kernel.ErrNotFound) {
		return Created{}, domain.ErrUploadNotFound
	}
	if err != nil {
		return Created{}, err
	}
	if u.Status != domain.UploadCompleted {
		return Created{}, domain.ErrUploadNotDone
	}
	name, key := u.Filename, u.StorageKey
	src, created, err := s.Repo.CreateSource(ctx, domain.Source{
		ID: kernel.NewID(), OwnerID: u.OwnerID, Kind: domain.KindUpload, Status: domain.StatusReady,
		Filename: &name, SHA256: &u.SHA256, SizeBytes: &u.SizeBytes, StorageKey: &key, ExpiresAt: s.expires(ctx),
	}, nil)
	if err != nil {
		return Created{}, err
	}
	if !created {
		if src, err = s.Repo.SourceBySHA(ctx, u.SHA256); err != nil {
			return Created{}, err
		}
		if src.StorageKey == nil || *src.StorageKey != key {
			_ = st.Remove(context.WithoutCancel(ctx), key)
		}
		return Created{Source: src, Duplicate: true}, nil
	}
	s.Audit.Record(ctx, "source.create", "source", src.ID, nil, map[string]any{"kind": src.Kind, "filename": name, "sizeBytes": u.SizeBytes})
	return Created{Source: src}, nil
}

// FromURL registers a YouTube link. Rights must be confirmed (PRD 5.5); the
// confirmation is audited with who, when and from where. The worker downloads
// it (M5); until then it stays DOWNLOADING.
func (s *Service) FromURL(ctx context.Context, raw string, rightsConfirmed bool, ip, userAgent string) (Created, error) {
	if !s.Limits(ctx).URLDownload {
		return Created{}, domain.ErrURLDisabled
	}
	if !rightsConfirmed {
		return Created{}, domain.ErrRightsRequired
	}
	videoID, canonical, err := domain.ParseYouTube(raw)
	if err != nil {
		return Created{}, err
	}
	if src, err := s.Repo.SourceByVideo(ctx, videoID); err == nil {
		return Created{Source: src, Duplicate: true}, nil
	} else if !errors.Is(err, kernel.ErrNotFound) {
		return Created{}, err
	}
	me := kernel.PrincipalFrom(ctx).ID
	if n, err := s.Repo.ActiveDownloads(ctx, me); err != nil {
		return Created{}, err
	} else if n > 0 {
		return Created{}, domain.ErrDownloadBusy
	}
	now := s.now()
	var src domain.Source
	var created bool
	err = s.Tx.Do(ctx, func(ctx context.Context) error {
		var err error
		src, created, err = s.Repo.CreateSource(ctx, domain.Source{
			ID: kernel.NewID(), OwnerID: me, Kind: domain.KindURL, Status: domain.StatusDownloading,
			URL: &canonical, VideoID: &videoID, RightsConfirmedAt: &now, ExpiresAt: s.expires(ctx),
		}, &me)
		if err != nil || !created {
			return err
		}
		return s.EnqueueDownload(ctx, src.ID)
	})
	if err != nil {
		return Created{}, err
	}
	if !created { // lost a race with the same link
		src, err = s.Repo.SourceByVideo(ctx, videoID)
		return Created{Source: src, Duplicate: true}, err
	}
	s.Audit.Record(ctx, "source.rights_confirmed", "source", src.ID, nil, map[string]any{
		"url": canonical, "submittedUrl": raw, "confirmedAt": now, "ip": ip, "userAgent": userAgent,
	})
	return Created{Source: src}, nil
}

func (s *Service) Get(ctx context.Context, id string) (domain.Source, error) {
	src, err := s.Repo.Source(ctx, id)
	if errors.Is(err, kernel.ErrNotFound) {
		return src, domain.ErrSourceNotFound
	}
	return src, err
}

func (s *Service) List(ctx context.Context, limit, offset int32) ([]domain.Source, int64, error) {
	return s.Repo.List(ctx, limit, offset)
}
