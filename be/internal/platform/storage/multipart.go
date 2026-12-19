// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package storage

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/minio/minio-go/v7"
)

// Multipart uploads go browser -> storage directly; the API only signs.
// Each part is signed with its SHA-256, so storage rejects a corrupted part.

func (s *Store) core() minio.Core { return minio.Core{Client: s.client} }

// StartMultipart opens a multipart upload with SHA-256 part checksums.
func (s *Store) StartMultipart(ctx context.Context, key string) (string, error) {
	if s.Local() {
		return s.lStartMultipart(key)
	}
	return s.core().NewMultipartUpload(ctx, s.bucket, key, minio.PutObjectOptions{
		UserMetadata: map[string]string{"X-Amz-Checksum-Algorithm": "SHA256"},
	})
}

// PartURL signs one PUT for part n. The caller must send the returned headers
// unchanged; sha256Hex is the part's digest, checked by storage on receipt.
func (s *Store) PartURL(ctx context.Context, key, uploadID string, n int, sha256Hex string, ttl time.Duration) (string, http.Header, error) {
	sum, err := hex.DecodeString(sha256Hex)
	if err != nil || len(sum) != 32 {
		return "", nil, errors.New("storage: bad sha256")
	}
	if s.Local() {
		u, err := s.signedURL(http.MethodPut, key, url.Values{"upload": {uploadID}, "part": {strconv.Itoa(n)}, "sha": {sha256Hex}}, ttl)
		return u, http.Header{}, err
	}
	h := http.Header{}
	h.Set("X-Amz-Checksum-Sha256", base64.StdEncoding.EncodeToString(sum))
	u, err := s.signer.PresignHeader(ctx, http.MethodPut, s.bucket, key, ttl,
		url.Values{"partNumber": {strconv.Itoa(n)}, "uploadId": {uploadID}}, h)
	if err != nil {
		return "", nil, err
	}
	return u.String(), h, nil
}

// Part is a stored part; SHA256 is base64, as storage verified it.
type Part struct {
	Number int
	Size   int64
	ETag   string
	SHA256 string
}

// Parts lists what storage already holds, so a client can resume.
func (s *Store) Parts(ctx context.Context, key, uploadID string) ([]Part, error) {
	if s.Local() {
		return s.lParts(key, uploadID)
	}
	var out []Part
	marker := 0
	for {
		res, err := s.core().ListObjectParts(ctx, s.bucket, key, uploadID, marker, 1000)
		if err != nil {
			return nil, err
		}
		for _, p := range res.ObjectParts {
			out = append(out, Part{Number: p.PartNumber, Size: p.Size, ETag: p.ETag, SHA256: p.ChecksumSHA256})
		}
		if !res.IsTruncated {
			return out, nil
		}
		marker = res.NextPartNumberMarker
	}
}

// CompleteMultipart assembles exactly these parts (as listed) into the object.
func (s *Store) CompleteMultipart(ctx context.Context, key, uploadID string, parts []Part) error {
	if s.Local() {
		return s.lCompleteMultipart(key, uploadID, parts)
	}
	cp := make([]minio.CompletePart, len(parts))
	for i, p := range parts {
		cp[i] = minio.CompletePart{PartNumber: p.Number, ETag: p.ETag, ChecksumSHA256: p.SHA256}
	}
	_, err := s.core().CompleteMultipartUpload(ctx, s.bucket, key, uploadID, cp, minio.PutObjectOptions{})
	return err
}

// AbortMultipart drops an upload and its parts; a missing upload is fine.
func (s *Store) AbortMultipart(ctx context.Context, key, uploadID string) error {
	if s.Local() {
		return s.lAbortMultipart(uploadID)
	}
	err := s.core().AbortMultipartUpload(ctx, s.bucket, key, uploadID)
	if minio.ToErrorResponse(err).Code == "NoSuchUpload" {
		return nil
	}
	return err
}

type Pending struct {
	Key, UploadID string
	Started       time.Time
}

// PendingMultiparts lists open multipart uploads under prefix. AWS S3 and R2
// match by prefix; MinIO only by exact key (its own stale_uploads_expiry,
// default 24 h, drops uploads nobody tracks).
func (s *Store) PendingMultiparts(ctx context.Context, prefix string) ([]Pending, error) {
	if s.Local() {
		return s.lPendingMultiparts(prefix)
	}
	var out []Pending
	keyMarker, idMarker := "", ""
	for {
		res, err := s.core().ListMultipartUploads(ctx, s.bucket, prefix, keyMarker, idMarker, "", 1000)
		if err != nil {
			return nil, err
		}
		for _, u := range res.Uploads {
			out = append(out, Pending{Key: u.Key, UploadID: u.UploadID, Started: u.Initiated})
		}
		if !res.IsTruncated {
			return out, nil
		}
		keyMarker, idMarker = res.NextKeyMarker, res.NextUploadIDMarker
	}
}

type Object struct {
	Key      string
	Size     int64
	Modified time.Time
}

// Objects lists stored objects under prefix.
func (s *Store) Objects(ctx context.Context, prefix string) ([]Object, error) {
	if s.Local() {
		return s.lObjects(prefix)
	}
	var out []Object
	for o := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		out = append(out, Object{Key: o.Key, Size: o.Size, Modified: o.LastModified})
	}
	return out, nil
}

// PutURL is a presigned single PUT: how a worker uploads one output file.
func (s *Store) PutURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if s.Local() {
		return s.signedURL(http.MethodPut, key, url.Values{}, ttl)
	}
	u, err := s.signer.PresignedPutObject(ctx, s.bucket, key, ttl)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// Stat returns the stored size of key.
func (s *Store) Stat(ctx context.Context, key string) (int64, error) {
	if s.Local() {
		return s.lStat(key)
	}
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	return info.Size, err
}

// Probe writes, reads back and deletes a small object: the setup check.
func (s *Store) Probe(ctx context.Context) error {
	if s == nil {
		return ErrUnavailable
	}
	key := "misc/private/probe/" + strconv.FormatInt(time.Now().UnixNano(), 10) + ".txt"
	if err := s.Put(ctx, key, []byte("ok"), "text/plain"); err != nil {
		return err
	}
	if _, err := s.Stat(ctx, key); err != nil {
		return err
	}
	return s.Remove(ctx, key)
}
