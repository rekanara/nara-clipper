// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain holds video sources (uploads and links) and the resumable
// multipart upload session that feeds them. Video bytes never touch the API.
package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

var (
	ErrUploadNotFound   = kernel.E(kernel.NotFound, "UPLOAD_NOT_FOUND", "Upload session not found")
	ErrUploadClosed     = kernel.E(kernel.Conflict, "UPLOAD_CLOSED", "Upload session is no longer open")
	ErrUploadExpired    = kernel.E(kernel.Conflict, "UPLOAD_EXPIRED", "Upload session has expired")
	ErrUploadIncomplete = kernel.E(kernel.Invalid, "UPLOAD_INCOMPLETE", "Upload is missing parts or its size does not match")
	ErrChecksumMismatch = kernel.E(kernel.Invalid, "UPLOAD_CHECKSUM_MISMATCH", "Uploaded parts do not match the declared checksum")
	ErrUploadNotDone    = kernel.E(kernel.Conflict, "UPLOAD_NOT_COMPLETED", "Complete the upload before creating a source")
	ErrTooLarge         = kernel.E(kernel.TooLarge, "UPLOAD_TOO_LARGE", "File is larger than the upload limit")
	ErrBadPart          = kernel.E(kernel.Invalid, "UPLOAD_PART_INVALID", "Part number is out of range")
	ErrSourceNotFound   = kernel.E(kernel.NotFound, "SOURCE_NOT_FOUND", "Source not found")
	ErrURLNotAllowed    = kernel.E(kernel.Invalid, "SOURCE_URL_NOT_ALLOWED", "Only YouTube video links are supported")
	ErrRightsRequired   = kernel.E(kernel.Invalid, "RIGHTS_NOT_CONFIRMED", "Confirm you have the right to use this video")
	ErrURLDisabled      = kernel.E(kernel.Forbidden, "URL_DOWNLOAD_DISABLED", "Downloading from links is turned off")
	ErrDownloadBusy     = kernel.E(kernel.Conflict, "DOWNLOAD_IN_PROGRESS", "Wait for your current download to finish")
)

// Statuses (PRD 3). UPLOADING is unused: a source is created after its upload.
const (
	KindUpload = "UPLOAD"
	KindURL    = "URL"

	StatusDownloading = "DOWNLOADING"
	StatusReady       = "READY"
	StatusArchived    = "ARCHIVED"

	UploadOpen      = "OPEN"
	UploadCompleted = "COMPLETED"
	UploadAborted   = "ABORTED"
)

// PartSize is fixed so the composite checksum of a file is deterministic.
const PartSize = 16 << 20

// UploadTTL is how long an open session lives (PRD 6.5).
const UploadTTL = 24 * time.Hour

type Source struct {
	ID                string     `json:"id"`
	OwnerID           string     `json:"ownerId"`
	Kind              string     `json:"kind"`
	Status            string     `json:"status"`
	Filename          *string    `json:"filename"`
	URL               *string    `json:"url"`
	VideoID           *string    `json:"videoId"`
	SHA256            *string    `json:"sha256"`
	SizeBytes         *int64     `json:"sizeBytes"`
	DurationMs        *int64     `json:"durationMs"`
	RightsConfirmedAt *time.Time `json:"rightsConfirmedAt"`
	ErrorCode         *string    `json:"errorCode"`
	ExpiresAt         *time.Time `json:"expiresAt"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	StorageKey        *string    `json:"-"`
}

type Upload struct {
	ID         string    `json:"id"`
	Filename   string    `json:"filename"`
	SizeBytes  int64     `json:"sizeBytes"`
	PartSize   int64     `json:"partSize"`
	PartCount  int       `json:"partCount"`
	SHA256     string    `json:"sha256"`
	Status     string    `json:"status"`
	ExpiresAt  time.Time `json:"expiresAt"`
	OwnerID    string    `json:"-"`
	StorageKey string    `json:"-"`
	S3UploadID string    `json:"-"`
}

func Parts(size int64) int { return int((size + PartSize - 1) / PartSize) }

// Part is one stored part as storage reports it; SHA256 is base64.
type Part struct {
	Number int
	Size   int64
	ETag   string
	SHA256 string
}

// CompositeSHA256 is the file checksum the client declares: sha256 over the
// concatenated raw sha256 of each 16 MiB part. Browsers can compute it
// incrementally (WebCrypto has no streaming digest), and the server can check
// it from the part checksums storage already verified, without reading bytes.
func CompositeSHA256(partSums [][]byte) string {
	h := sha256.New()
	for _, s := range partSums {
		h.Write(s)
	}
	return hex.EncodeToString(h.Sum(nil))
}

var (
	videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	hexSum  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func ValidSHA256(s string) bool { return hexSum.MatchString(s) }

// ParseYouTube accepts only https links to a single YouTube video and returns
// its ID and canonical URL. Everything else (other hosts, ports, credentials,
// IPs, playlists) is refused, so the worker never fetches an arbitrary URL.
func ParseYouTube(raw string) (id, canonical string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", ErrURLNotAllowed
	}
	host := strings.ToLower(u.Hostname())
	path := strings.Trim(u.EscapedPath(), "/")
	switch host {
	case "youtu.be":
		id = path
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if path == "watch" {
			id = u.Query().Get("v")
		} else if kind, rest, ok := strings.Cut(path, "/"); ok && (kind == "shorts" || kind == "live" || kind == "embed") {
			id = rest
		}
	}
	if !videoID.MatchString(id) {
		return "", "", ErrURLNotAllowed
	}
	return id, "https://www.youtube.com/watch?v=" + id, nil
}

// Limits come from the install settings.
type Limits struct {
	UploadMaxBytes      int64
	SourceRetentionDays int
	URLDownload         bool
}

type Repository interface {
	CreateUpload(ctx context.Context, u Upload, expires time.Time) (Upload, error)
	Upload(ctx context.Context, id, ownerID string) (Upload, error)
	// SetUploadStatus moves an OPEN session; false when it was not open.
	SetUploadStatus(ctx context.Context, id, status string) (bool, error)
	// CreateSource returns ok=false when a unique index (dedup) already holds it.
	CreateSource(ctx context.Context, s Source, rightsBy *string) (Source, bool, error)
	Source(ctx context.Context, id string) (Source, error)
	SourceBySHA(ctx context.Context, sha string) (Source, error)
	SourceByVideo(ctx context.Context, videoID string) (Source, error)
	ActiveDownloads(ctx context.Context, ownerID string) (int64, error)
	List(ctx context.Context, limit, offset int32) ([]Source, int64, error)
}

// Storage is the object store, signing direct browser transfers.
type Storage interface {
	StartMultipart(ctx context.Context, key string) (string, error)
	PartURL(ctx context.Context, key, uploadID string, n int, sha256Hex string, ttl time.Duration) (string, http.Header, error)
	Parts(ctx context.Context, key, uploadID string) ([]Part, error)
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []Part) error
	AbortMultipart(ctx context.Context, key, uploadID string) error
	Remove(ctx context.Context, key string) error
}

// Sweeping (PRD 6.5 "Siklus penyimpanan").

// OrphanAge is how old an unreferenced object must be before it is deleted,
// so an upload being completed right now is never swept.
const OrphanAge = 24 * time.Hour

// Prefix is where a workspace's source objects live.
func Prefix(tenant string) string { return "sources/private/" + tenant + "/" }

// ArtifactPrefixes hold worker outputs (jobs module) for one workspace.
func ArtifactPrefixes(tenant string) []string {
	return []string{"analysis/private/" + tenant + "/", "renders/private/" + tenant + "/"}
}

type Pending struct {
	Key, UploadID string
	Started       time.Time
}

type Object struct {
	Key      string
	Modified time.Time
}

type SweepRepository interface {
	Tenants(ctx context.Context) ([]string, error)
	// The rest run with a tenant in ctx.
	ExpiredUploads(ctx context.Context) ([]Upload, error)
	SetUploadStatus(ctx context.Context, id, status string) (bool, error)
	ExpiredSources(ctx context.Context) ([]Source, error)
	Archive(ctx context.Context, id string) error
	// KeyInUse: a source row or an OPEN upload session references key.
	KeyInUse(ctx context.Context, key string) (bool, error)
	// ArtifactKnown: the analysis or run an analysis/ or renders/ key belongs
	// to still exists (and a bundle ZIP is the run's current one).
	ArtifactKnown(ctx context.Context, key string) (bool, error)
	UsedBytes(ctx context.Context) (int64, error)
}

type SweepStorage interface {
	AbortMultipart(ctx context.Context, key, uploadID string) error
	Remove(ctx context.Context, key string) error
	PendingMultiparts(ctx context.Context, prefix string) ([]Pending, error)
	Objects(ctx context.Context, prefix string) ([]Object, error)
}
