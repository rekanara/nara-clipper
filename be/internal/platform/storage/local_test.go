// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func localStore(t *testing.T) (*Store, *httptest.Server) {
	t.Helper()
	var s *Store
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.Handler().ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	s, err := New(Config{Dir: t.TempDir(), PublicURL: srv.URL, SignKey: bytes.Repeat([]byte("k"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	return s, srv
}

func do(t *testing.T, method, u string, body []byte) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, u, bytes.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestLocalObjectsAndSignedURLs(t *testing.T) {
	ctx := context.Background()
	s, srv := localStore(t)
	key := "renders/private/t1/2026/12/clip.mp4"

	put, err := s.PutURL(ctx, key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, "PUT", put, []byte("video")); code != 200 {
		t.Fatalf("signed PUT = %d", code)
	}
	if n, err := s.Stat(ctx, key); err != nil || n != 5 {
		t.Fatalf("Stat = %d, %v", n, err)
	}
	get, _ := s.SignedURL(ctx, key, "Klip 1.mp4", time.Minute)
	res, err := http.Get(get)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(b) != "video" || !strings.Contains(res.Header.Get("Content-Disposition"), "Klip 1.mp4") {
		t.Fatalf("signed GET = %d %q %q", res.StatusCode, b, res.Header.Get("Content-Disposition"))
	}

	// A GET signature does not allow PUT, an edited key, or a late request.
	if code, _ := do(t, "PUT", get, []byte("x")); code != 403 {
		t.Fatalf("PUT with GET signature = %d", code)
	}
	if code, _ := do(t, "GET", strings.Replace(get, "clip.mp4", "other.mp4", 1), nil); code != 403 {
		t.Fatalf("edited key = %d", code)
	}
	old, _ := s.SignedURL(ctx, key, "", -time.Second)
	if code, _ := do(t, "GET", old, nil); code != 403 {
		t.Fatalf("expired = %d", code)
	}
	if code, _ := do(t, "GET", srv.URL+"/"+key, nil); code != 403 {
		t.Fatalf("unsigned private GET = %d", code)
	}
	for _, p := range []string{"/../secret", "/.multipart/x/key", "/a/../../etc/passwd"} {
		if code, _ := do(t, "GET", srv.URL+p, nil); code == 200 {
			t.Fatalf("GET %s = 200", p)
		}
	}

	// Public keys need no signature, and their URL is permanent.
	if err := s.Put(ctx, "avatars/public/a.png", []byte("png"), "image/png"); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, "GET", s.URL("avatars/public/a.png"), nil); code != 200 || body != "png" {
		t.Fatalf("public GET = %d %q", code, body)
	}

	objs, err := s.Objects(ctx, "renders/")
	if err != nil || len(objs) != 1 || objs[0].Key != key {
		t.Fatalf("Objects = %+v, %v", objs, err)
	}
	if err := s.Remove(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, key); err != nil {
		t.Fatalf("second Remove: %v", err)
	}
	if err := s.Probe(ctx); err != nil {
		t.Fatalf("Probe: %v", err)
	}
}

func TestLocalMultipart(t *testing.T) {
	ctx := context.Background()
	s, _ := localStore(t)
	key := "sources/private/t1/2026/12/up.mp4"
	id, err := s.StartMultipart(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := func(b string) string { h := sha256.Sum256([]byte(b)); return hex.EncodeToString(h[:]) }

	part := func(n int, body, sha string) int {
		u, h, err := s.PartURL(ctx, key, id, n, sha, time.Minute)
		if err != nil || len(h) != 0 {
			t.Fatalf("PartURL: %v %v", h, err)
		}
		code, _ := do(t, "PUT", u, []byte(body))
		return code
	}
	if code := part(1, "tampered", sum("hello ")); code != 400 {
		t.Fatalf("bad checksum = %d", code)
	}
	if part(2, "world", sum("world")) != 200 || part(1, "hello ", sum("hello ")) != 200 {
		t.Fatal("part upload failed")
	}
	pend, _ := s.PendingMultiparts(ctx, "sources/")
	if len(pend) != 1 || pend[0].UploadID != id || pend[0].Key != key {
		t.Fatalf("Pending = %+v", pend)
	}
	parts, err := s.Parts(ctx, key, id)
	if err != nil || len(parts) != 2 || parts[0].Number != 1 || parts[1].Size != 5 {
		t.Fatalf("Parts = %+v, %v", parts, err)
	}
	if _, err := s.Parts(ctx, "sources/private/other.mp4", id); err == nil {
		t.Fatal("Parts accepted another key")
	}
	if err := s.CompleteMultipart(ctx, key, id, parts); err != nil {
		t.Fatal(err)
	}
	get, _ := s.SignedURL(ctx, key, "", time.Minute)
	if code, body := do(t, "GET", get, nil); code != 200 || body != "hello world" {
		t.Fatalf("assembled = %d %q", code, body)
	}
	if pend, _ := s.PendingMultiparts(ctx, ""); len(pend) != 0 {
		t.Fatalf("upload left behind: %+v", pend)
	}
	if objs, _ := s.Objects(ctx, ""); len(objs) != 1 {
		t.Fatalf("Objects sees bookkeeping: %+v", objs)
	}

	id2, _ := s.StartMultipart(ctx, key)
	if err := s.AbortMultipart(ctx, key, id2); err != nil {
		t.Fatal(err)
	}
	if err := s.AbortMultipart(ctx, key, id2); err != nil {
		t.Fatalf("second abort: %v", err)
	}
}
