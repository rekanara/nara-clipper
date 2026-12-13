// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

package server_test

// M4 end-to-end tests: tenant isolation (RLS), resumable uploads, sources,
// the storage sweeper, the setup wizard, AI provider keys and Google OIDC.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/config"
	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/policy"
	setupinfra "github.com/rekanara/nara-clipper/be/internal/setup/infrastructure"
	"github.com/rekanara/nara-clipper/be/internal/source/domain"
)

var (
	sourcesView   = policy.Permission{Resource: "sources", Action: "view"}
	sourcesCreate = policy.Permission{Resource: "sources", Action: "create"}
)

func TestTenantIsolationRLS(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	uid, _ := e.seedUser("rls@x.io")
	other := kernel.NewID()
	_, err := e.pool.Exec(ctx, `INSERT INTO workspace (id, name) VALUES ($1, 'B')`, other)
	must(t, err)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM source WHERE tenant_id = $1`, other)
		_, _ = e.pool.Exec(ctx, `DELETE FROM workspace WHERE id = $1`, other)
	})
	for _, tenant := range []string{kernel.DefaultTenant, other} {
		_, err := e.pool.Exec(ctx, `INSERT INTO source (id, tenant_id, owner_id, kind, status, sha256) VALUES ($1, $2, $3, 'UPLOAD', 'READY', $4)`,
			kernel.NewID(), tenant, uid, strings.Repeat("a", 64))
		must(t, err)
	}

	// The server role without a tenant: the query fails, it does not leak.
	if _, err := e.app.Exec(ctx, `SELECT count(*) FROM source`); err == nil {
		t.Fatal("query without app.tenant_id must fail")
	}
	inTenant := func(tenant, sql string, args ...any) (int, error) {
		var n int
		err := pgx.BeginFunc(ctx, e.app, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant); err != nil {
				return err
			}
			if strings.HasPrefix(sql, "SELECT") {
				return tx.QueryRow(ctx, sql, args...).Scan(&n)
			}
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
		return n, err
	}
	for _, tenant := range []string{kernel.DefaultTenant, other} {
		n, err := inTenant(tenant, `SELECT count(*) FROM source`)
		if err != nil || n != 1 {
			t.Fatalf("tenant %s sees %d rows (%v), want only its own 1", tenant, n, err)
		}
	}
	// Writing into another workspace is refused by WITH CHECK.
	if _, err := inTenant(kernel.DefaultTenant, `INSERT INTO source (id, tenant_id, owner_id, kind, status) VALUES ($1, $2, $3, 'UPLOAD', 'READY')`, kernel.NewID(), other, uid); err == nil {
		t.Fatal("insert into another tenant must fail")
	}
	// ...and so is moving a row out of the workspace.
	if _, err := inTenant(kernel.DefaultTenant, `UPDATE source SET tenant_id = $1`, other); err == nil {
		t.Fatal("update into another tenant must fail")
	}
	// The pooled connection keeps no tenant after commit.
	if _, err := e.app.Exec(ctx, `SELECT count(*) FROM upload_session`); err == nil {
		t.Fatal("tenant must not survive the transaction")
	}
}

// file is test content split like the browser splits it.
type file struct {
	data  []byte
	parts [][]byte
	sha   string
}

func newFile(size int) file {
	f := file{data: make([]byte, size)}
	_, _ = rand.Read(f.data)
	var sums [][]byte
	for off := 0; off < size; off += domain.PartSize {
		p := f.data[off:min(off+domain.PartSize, size)]
		f.parts = append(f.parts, p)
		s := sha256.Sum256(p)
		sums = append(sums, s[:])
	}
	f.sha = domain.CompositeSHA256(sums)
	return f
}

func hexSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func needMinio(t *testing.T) {
	if os.Getenv("TEST_MINIO_ENDPOINT") == "" {
		t.Skip("TEST_MINIO_ENDPOINT not set")
	}
}

// putPart asks the API for a signed URL bound to declared, then PUTs body
// straight to storage (as the browser does). Returns storage's status.
func (e *env) putPart(tok, uploadID string, n int, declared string, body []byte) int {
	e.t.Helper()
	r := e.do("POST", fmt.Sprintf("/uploads/%s/parts/%d/url", uploadID, n), map[string]string{"sha256": declared}, bearer(tok))
	expect(e.t, r, 200)
	req, _ := http.NewRequest("PUT", r.data()["url"].(string), bytes.NewReader(body))
	for k, v := range r.data()["headers"].(map[string]any) {
		req.Header.Set(k, v.(string))
	}
	resp, err := http.DefaultClient.Do(req)
	must(e.t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (e *env) startUpload(tok string, f file) string {
	e.t.Helper()
	r := e.do("POST", "/uploads", map[string]any{"filename": "talk.mp4", "sizeBytes": len(f.data), "sha256": f.sha}, bearer(tok))
	expect(e.t, r, 201)
	return r.data()["upload"].(map[string]any)["id"].(string)
}

func TestUploadResumeDedupAndSource(t *testing.T) {
	needMinio(t)
	e := setup(t)
	e.seedUser("up@x.io", sourcesView, sourcesCreate)
	tok, _ := e.login("up@x.io")
	f := newFile(domain.PartSize + 1000) // two parts

	id := e.startUpload(tok, f)
	if got := e.putPart(tok, id, 1, hexSum(f.parts[0]), f.parts[0]); got != 200 {
		t.Fatalf("part 1: storage %d", got)
	}
	// The connection "drops": the client asks what storage already has.
	r := e.do("GET", "/uploads/"+id, nil, bearer(tok))
	expect(t, r, 200)
	if fmt.Sprint(r.data()["uploadedParts"]) != "[1]" || r.data()["partCount"].(float64) != 2 {
		t.Fatalf("resume status: %s", r.Raw)
	}
	expect(t, e.do("POST", "/uploads/"+id+"/complete", nil, bearer(tok)), 400, "UPLOAD_INCOMPLETE")
	// A corrupted part (body differs from the signed checksum) is refused by storage.
	if got := e.putPart(tok, id, 2, hexSum([]byte("something else")), f.parts[1]); got != 400 {
		t.Fatalf("corrupted part accepted by storage: %d", got)
	}
	expect(t, e.do("POST", "/uploads/"+id+"/parts/3/url", map[string]string{"sha256": hexSum(nil)}, bearer(tok)), 400, "UPLOAD_PART_INVALID")
	if got := e.putPart(tok, id, 2, hexSum(f.parts[1]), f.parts[1]); got != 200 {
		t.Fatalf("part 2: storage %d", got)
	}
	expect(t, e.do("POST", "/uploads/"+id+"/complete", nil, bearer(tok)), 200)
	expect(t, e.do("POST", "/uploads/"+id+"/complete", nil, bearer(tok)), 409, "UPLOAD_CLOSED")

	r = e.do("POST", "/sources", map[string]string{"uploadId": id}, bearer(tok))
	expect(t, r, 201)
	src := r.data()["source"].(map[string]any)
	if src["status"] != "READY" || src["sha256"] != f.sha || src["expiresAt"] == nil || src["storageKey"] != nil {
		t.Fatalf("source: %s", r.Raw)
	}
	r = e.do("POST", "/sources", map[string]string{"uploadId": id}, bearer(tok))
	expect(t, r, 200)
	if r.data()["duplicate"] != true || r.data()["source"].(map[string]any)["id"] != src["id"] {
		t.Fatalf("repeat create must return the same source: %s", r.Raw)
	}
	// The same file again: deduplicated before a single byte is uploaded.
	r = e.do("POST", "/uploads", map[string]any{"filename": "copy.mp4", "sizeBytes": len(f.data), "sha256": f.sha}, bearer(tok))
	expect(t, r, 200)
	if r.data()["upload"] != nil || r.data()["source"].(map[string]any)["id"] != src["id"] {
		t.Fatalf("dedup on start: %s", r.Raw)
	}
	r = e.do("GET", "/sources/"+src["id"].(string), nil, bearer(tok))
	expect(t, r, 200)
	expect(t, e.do("GET", "/sources?limit=10", nil, bearer(tok)), 200)

	// Declared checksum that the parts do not add up to.
	g := newFile(1000)
	lie := newFile(1000).sha
	r = e.do("POST", "/uploads", map[string]any{"filename": "lie.mp4", "sizeBytes": 1000, "sha256": lie}, bearer(tok))
	expect(t, r, 201)
	lieID := r.data()["upload"].(map[string]any)["id"].(string)
	if got := e.putPart(tok, lieID, 1, hexSum(g.parts[0]), g.parts[0]); got != 200 {
		t.Fatalf("part: %d", got)
	}
	expect(t, e.do("POST", "/uploads/"+lieID+"/complete", nil, bearer(tok)), 400, "UPLOAD_CHECKSUM_MISMATCH")
	expect(t, e.do("POST", "/sources", map[string]string{"uploadId": lieID}, bearer(tok)), 409, "UPLOAD_NOT_COMPLETED")
	// Abort drops the session.
	expect(t, e.do("DELETE", "/uploads/"+lieID, nil, bearer(tok)), 204)
	expect(t, e.do("POST", "/uploads/"+lieID+"/parts/1/url", map[string]string{"sha256": g.sha}, bearer(tok)), 409, "UPLOAD_CLOSED")

	// Another user cannot see or touch this session.
	e.seedUser("other@x.io", sourcesCreate)
	otok, _ := e.login("other@x.io")
	expect(t, e.do("GET", "/uploads/"+id, nil, bearer(otok)), 404, "UPLOAD_NOT_FOUND")
	// Limits: too large, and no route takes video bytes (body cap).
	expect(t, e.do("POST", "/uploads", map[string]any{"filename": "big.mp4", "sizeBytes": int64(11) << 30, "sha256": f.sha}, bearer(tok)), 413, "UPLOAD_TOO_LARGE")
	big := httptest.NewRequest("POST", "/api/v1/sources", bytes.NewReader(bytes.Repeat([]byte("v"), 13<<20)))
	big.Header.Set("Authorization", "Bearer "+tok)
	if resp, err := e.f.Test(big, 10_000); err == nil && resp.StatusCode != 413 {
		t.Fatalf("video-sized body must be refused, got %d", resp.StatusCode)
	}
}

func TestSourceFromURL(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.seedUser("yt@x.io", sourcesView, sourcesCreate)
	tok, _ := e.login("yt@x.io")
	count := func() int {
		var n int
		must(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM source`).Scan(&n))
		return n
	}

	expect(t, e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ"}, bearer(tok)), 400, "RIGHTS_NOT_CONFIRMED")
	for _, u := range []string{"http://169.254.169.254/latest/meta-data", "https://localhost/watch?v=dQw4w9WgXcQ", "https://vimeo.com/1", "file:///etc/passwd", "https://www.youtube.com/playlist?list=PL1"} {
		expect(t, e.do("POST", "/sources/from-url", map[string]any{"url": u, "rightsConfirmed": true}, bearer(tok)), 400, "SOURCE_URL_NOT_ALLOWED")
	}
	if count() != 0 {
		t.Fatal("refused links must not create anything")
	}

	r := e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ?si=x", "rightsConfirmed": true}, bearer(tok))
	expect(t, r, 201)
	src := r.data()["source"].(map[string]any)
	if src["status"] != "DOWNLOADING" || src["url"] != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" || src["rightsConfirmedAt"] == nil {
		t.Fatalf("link source: %s", r.Raw)
	}
	var after, tenant string
	must(t, e.pool.QueryRow(ctx, `SELECT after::text, tenant_id FROM audit_log WHERE action = 'source.rights_confirmed' AND entity_id = $1`, src["id"]).Scan(&after, &tenant))
	if tenant != kernel.DefaultTenant || !strings.Contains(after, `"ip"`) || !strings.Contains(after, "youtu.be/dQw4w9WgXcQ?si=x") {
		t.Fatalf("rights audit: tenant=%s after=%s", tenant, after)
	}
	// Same video in another URL form: the existing source.
	r = e.do("POST", "/sources/from-url", map[string]any{"url": "https://www.youtube.com/shorts/dQw4w9WgXcQ", "rightsConfirmed": true}, bearer(tok))
	expect(t, r, 200)
	if r.data()["duplicate"] != true {
		t.Fatalf("dedup by video id: %s", r.Raw)
	}
	// One download at a time per user.
	expect(t, e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/aaaaaaaaaaa", "rightsConfirmed": true}, bearer(tok)), 409, "DOWNLOAD_IN_PROGRESS")

	// Feature flag off.
	e.seedUser("adm@x.io", policy.Permission{Resource: "settings", Action: "manage"})
	atok, _ := e.login("adm@x.io")
	s := e.do("GET", "/settings", nil, bearer(atok)).data()
	s["features"] = map[string]bool{"urlDownload": false, "llmMoments": true}
	expect(t, e.do("PUT", "/settings", s, bearer(atok)), 200)
	expect(t, e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/bbbbbbbbbbb", "rightsConfirmed": true}, bearer(tok)), 403, "URL_DOWNLOAD_DISABLED")

	// Permission.
	e.seedUser("viewer@x.io", sourcesView)
	vtok, _ := e.login("viewer@x.io")
	expect(t, e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/ccccccccccc", "rightsConfirmed": true}, bearer(vtok)), 403)
	expect(t, e.do("GET", "/sources/"+src["id"].(string), nil, bearer(vtok)), 200)
}

func TestSweeper(t *testing.T) {
	needMinio(t)
	e := setup(t)
	ctx := context.Background()
	e.seedUser("sw@x.io", sourcesView, sourcesCreate)
	tok, _ := e.login("sw@x.io")
	store, err := storage.New(storage.Config{Endpoint: os.Getenv("TEST_MINIO_ENDPOINT"), AccessKey: "minio", SecretKey: "minio12345", Bucket: "app-test"})
	must(t, err)

	// An upload left half-way, past its 24 h.
	f := newFile(1000)
	stale := e.startUpload(tok, f)
	if got := e.putPart(tok, stale, 1, hexSum(f.parts[0]), f.parts[0]); got != 200 {
		t.Fatal(got)
	}
	_, err = e.pool.Exec(ctx, `UPDATE upload_session SET expires_at = now() - interval '1 minute' WHERE id = $1`, stale)
	must(t, err)
	var staleKey string
	must(t, e.pool.QueryRow(ctx, `SELECT storage_key FROM upload_session WHERE id = $1`, stale).Scan(&staleKey))

	// A source past retention, and one still kept.
	mkSource := func() (string, string) {
		g := newFile(500)
		id := e.startUpload(tok, g)
		if got := e.putPart(tok, id, 1, hexSum(g.parts[0]), g.parts[0]); got != 200 {
			t.Fatal(got)
		}
		expect(t, e.do("POST", "/uploads/"+id+"/complete", nil, bearer(tok)), 200)
		r := e.do("POST", "/sources", map[string]string{"uploadId": id}, bearer(tok))
		expect(t, r, 201)
		var key string
		must(t, e.pool.QueryRow(ctx, `SELECT storage_key FROM source WHERE id = $1`, r.data()["source"].(map[string]any)["id"]).Scan(&key))
		return r.data()["source"].(map[string]any)["id"].(string), key
	}
	oldID, oldKey := mkSource()
	keepID, keepKey := mkSource()
	_, err = e.pool.Exec(ctx, `UPDATE source SET expires_at = now() - interval '1 minute' WHERE id = $1`, oldID)
	must(t, err)
	// An object nothing references.
	orphan := domain.Prefix(kernel.DefaultTenant) + "2026/01/orphan.mp4"
	must(t, store.Put(ctx, orphan, []byte("x"), "video/mp4"))
	// Worker artifacts: an analysis that exists stays; a deleted analysis or
	// run, and a superseded ZIP, are orphans.
	tnt := kernel.DefaultTenant
	_, err = e.pool.Exec(ctx, `INSERT INTO analysis (id, tenant_id, source_id, engine_version) VALUES ('an-keep', $1, $2, 'x')`, tnt, keepID)
	must(t, err)
	artKeep := "analysis/private/" + tnt + "/an-keep/transcript.json"
	artGone := []string{"analysis/private/" + tnt + "/an-gone/transcript.json", "renders/private/" + tnt + "/run-gone/clip/clip.mp4"}
	for _, k := range append([]string{artKeep}, artGone...) {
		must(t, store.Put(ctx, k, []byte("x"), "application/octet-stream"))
	}

	// Another instance holds the lock: this one skips.
	conn, err := e.pool.Acquire(ctx)
	must(t, err)
	_, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, int64(0x6e617261_0001))
	must(t, err)
	res, err := e.bg.Sweeper.Sweep(ctx)
	must(t, err)
	if res.Ran {
		t.Fatal("sweep must skip while another instance holds the lock")
	}
	_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, int64(0x6e617261_0001))
	conn.Release()

	// Orphans count only after 24 h: pretend a day has passed.
	e.bg.Sweeper.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	defer func() { e.bg.Sweeper.Now = nil }()
	res, err = e.bg.Sweeper.Sweep(ctx)
	must(t, err)
	// Orphans may include objects earlier tests left behind (only the DB is reset).
	if !res.Ran || res.UploadsAborted != 1 || res.SourcesArchived != 1 || res.OrphansRemoved < 1 {
		t.Fatalf("sweep result %+v", res)
	}
	var status string
	must(t, e.pool.QueryRow(ctx, `SELECT status FROM upload_session WHERE id = $1`, stale).Scan(&status))
	var srcStatus string
	var srcKey *string
	must(t, e.pool.QueryRow(ctx, `SELECT status, storage_key FROM source WHERE id = $1`, oldID).Scan(&srcStatus, &srcKey))
	if status != "ABORTED" || srcStatus != "ARCHIVED" || srcKey != nil {
		t.Fatalf("after sweep: upload %s, source %s key %v", status, srcStatus, srcKey)
	}
	if _, err := store.Stat(ctx, oldKey); err == nil {
		t.Fatal("expired source object must be deleted")
	}
	if _, err := store.Stat(ctx, orphan); err == nil {
		t.Fatal("orphan object must be deleted")
	}
	if _, err := store.Stat(ctx, keepKey); err != nil {
		t.Fatalf("referenced object must stay: %v", err)
	}
	if _, err := store.Stat(ctx, artKeep); err != nil {
		t.Fatalf("artifact of a live analysis must stay: %v", err)
	}
	for _, k := range artGone {
		if _, err := store.Stat(ctx, k); err == nil {
			t.Fatalf("orphan artifact %s must be deleted", k)
		}
	}
	// MinIO lists multipart uploads only by exact key, so check the stale one.
	pending, err := store.PendingMultiparts(ctx, staleKey)
	must(t, err)
	if len(pending) != 0 {
		t.Fatalf("expired multipart upload left: %+v", pending)
	}
	// Usage is reported in system status.
	e.seedUser("sys@x.io", policy.Permission{Resource: "settings", Action: "manage"})
	stok, _ := e.login("sys@x.io")
	r := e.do("GET", "/system/status", nil, bearer(stok))
	expect(t, r, 200)
	if used := r.data()["storage"].(map[string]any)["usedBytes"].(float64); used != 500 {
		t.Fatalf("usedBytes = %v, want 500 (the kept source)", used)
	}
}

func TestSetupWizard(t *testing.T) {
	e := setup(t)
	r := e.do("GET", "/setup", nil)
	expect(t, r, 200)
	checks := r.data()["checks"].(map[string]any)
	if r.data()["needsAdmin"] != true || checks["database"].(map[string]any)["ok"] != true || checks["worker"] == nil {
		t.Fatalf("setup status: %s", r.Raw)
	}
	body := map[string]string{"token": "wrong", "email": "Owner@X.io", "fullName": "Owner", "password": password}
	expect(t, e.do("POST", "/setup", body), 403, "SETUP_TOKEN_INVALID")
	body["token"] = e.bg.Setup.Token
	expect(t, e.do("POST", "/setup", body), 201)
	expect(t, e.do("POST", "/setup", body), 409, "SETUP_ALREADY_DONE")

	r = e.do("GET", "/setup", nil)
	if r.data()["needsAdmin"] != false || r.data()["checks"] != nil {
		t.Fatalf("after setup the checks must not be public: %s", r.Raw)
	}
	tok, _ := e.login("owner@x.io")
	me := e.do("GET", "/auth/me", nil, bearer(tok))
	expect(t, me, 200)
	for _, p := range []string{"aiProviders.manage", "sources.create", "users.manage"} {
		if !strings.Contains(string(me.Raw), strings.Replace(p, ".", `","action":"`, 1)) && !strings.Contains(string(me.Raw), p) {
			t.Fatalf("super admin lacks %s: %s", p, me.Raw)
		}
	}
	// The token is derived from the pepper, so every instance agrees on it.
	want := crypto.NewKeys(e.cfg.JWTSecret, e.cfg.RefreshPepper).HMAC("nara-clipper-setup")[:24]
	if e.bg.Setup.Token != want {
		t.Fatal("setup token must be stable across instances")
	}
}

func TestAIProviderKeyEncrypted(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.seedUser("ai@x.io", policy.Permission{Resource: "aiProviders", Action: "manage"})
	tok, _ := e.login("ai@x.io")

	r := e.do("GET", "/ai-providers", nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["protocol"] != "claude" || r.data()["hasKey"] != false {
		t.Fatalf("default provider: %s", r.Raw)
	}
	secret := "sk-ant-test-0123456789abcd"
	r = e.do("PUT", "/ai-providers", map[string]any{"protocol": "openai", "baseUrl": "http://10.0.0.5:11434/v1/", "models": map[string]string{"moments": "qwen3"}, "apiKey": secret}, bearer(tok))
	expect(t, r, 200)
	if strings.Contains(string(r.Raw), secret) || r.data()["keyHint"] != "••••abcd" || r.data()["baseUrl"] != "http://10.0.0.5:11434/v1" {
		t.Fatalf("put: %s", r.Raw)
	}
	var enc string
	must(t, e.pool.QueryRow(ctx, `SELECT api_key_enc FROM ai_provider`).Scan(&enc))
	ring, _ := crypto.ParseKeyring(testEncryptionKeys)
	if plain, err := ring.Decrypt(enc); strings.Contains(enc, secret) || err != nil || plain != secret {
		t.Fatalf("stored key must be ciphertext that decrypts: %q %v", enc, err)
	}
	var audit string
	must(t, e.pool.QueryRow(ctx, `SELECT coalesce(string_agg(after::text, ''), '') FROM audit_log WHERE action = 'ai_provider.update'`).Scan(&audit))
	if audit == "" || strings.Contains(audit, secret) {
		t.Fatalf("audit must record the change without the key: %s", audit)
	}
	// No apiKey keeps it; "" clears it.
	r = e.do("PUT", "/ai-providers", map[string]any{"protocol": "claude"}, bearer(tok))
	if r.data()["hasKey"] != true {
		t.Fatalf("omitted key must be kept: %s", r.Raw)
	}
	r = e.do("PUT", "/ai-providers", map[string]any{"protocol": "claude", "apiKey": ""}, bearer(tok))
	if r.data()["hasKey"] != false {
		t.Fatalf("empty key must clear: %s", r.Raw)
	}
	expect(t, e.do("PUT", "/ai-providers", map[string]any{"protocol": "gemini"}, bearer(tok)), 400)
	expect(t, e.do("PUT", "/ai-providers", map[string]any{"protocol": "openai", "baseUrl": "ftp://x"}, bearer(tok)), 400, "AI_PROVIDER_INVALID")
	expect(t, e.do("PUT", "/ai-providers", map[string]any{"protocol": "openai", "models": map[string]string{"nope": "x"}}, bearer(tok)), 400, "AI_PROVIDER_INVALID")
	e.seedUser("noai@x.io")
	ntok, _ := e.login("noai@x.io")
	expect(t, e.do("GET", "/ai-providers", nil, bearer(ntok)), 403)
}

// fakeGoogle is a minimal OIDC provider: discovery, JWKS and a token
// endpoint that returns an ID token with the claims the test sets.
type fakeGoogle struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	g := &fakeGoogle{key: key}
	mux := http.NewServeMux()
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": g.srv.URL, "authorization_endpoint": g.srv.URL + "/auth", "token_endpoint": g.srv.URL + "/token",
			"jwks_uri": g.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code_verifier") == "" {
			http.Error(w, "pkce required", 400)
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		claims := map[string]any{"iss": g.srv.URL, "aud": "client-1", "sub": "g-1", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
		for k, v := range g.claims {
			claims[k] = v
		}
		raw, _ := json.Marshal(claims)
		sig, _ := signer.Sign(raw)
		tok, _ := sig.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "id_token": tok})
	})
	return g
}

// signIn runs the browser side of the flow and returns where it lands.
func (e *env) googleSignIn(g *fakeGoogle, claims map[string]any, tamperState bool) (*url.URL, []*http.Cookie) {
	e.t.Helper()
	r := e.do("GET", "/auth/google", nil)
	if r.Code != 302 {
		e.t.Fatalf("start: %d %s", r.Code, r.Raw)
	}
	to, _ := url.Parse(r.Header.Get("Location"))
	q := to.Query()
	if !strings.HasPrefix(to.String(), g.srv.URL+"/auth") || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" {
		e.t.Fatalf("auth redirect: %s", to)
	}
	var state *http.Cookie
	for _, c := range r.Cookies {
		if c.Name == "oidc_state" {
			state = c
		}
	}
	g.claims = map[string]any{"nonce": q.Get("nonce")}
	for k, v := range claims {
		g.claims[k] = v
	}
	st := q.Get("state")
	if tamperState {
		st = "forged"
	}
	r = e.do("GET", "/auth/google/callback?code=c1&state="+url.QueryEscape(st), nil, cookie(state))
	if r.Code != 302 {
		e.t.Fatalf("callback: %d %s", r.Code, r.Raw)
	}
	back, _ := url.Parse(r.Header.Get("Location"))
	return back, r.Cookies
}

func TestGoogleOIDC(t *testing.T) {
	g := newFakeGoogle(t)
	testCfg = func(c *config.Config) {
		c.GoogleClientID, c.GoogleClientSecret, c.GoogleIssuer = "client-1", "secret-1", g.srv.URL
		c.GoogleRedirectURL, c.GoogleAllowedDomains = "http://web.test/api/v1/auth/google/callback", []string{"clip.test"}
	}
	defer func() { testCfg = nil }()
	e := setup(t)
	ctx := context.Background()
	must(t, setupinfra.SeedRoles(ctx, e.q))
	expect(t, e.do("GET", "/setup", nil), 200)
	if e.do("GET", "/setup", nil).data()["google"] != true {
		t.Fatal("setup status must advertise Google sign-in")
	}

	hasRefresh := func(cs []*http.Cookie) bool {
		for _, c := range cs {
			if c.Name == "refresh_token" && c.Value != "" {
				return true
			}
		}
		return false
	}
	// New account in an allowed domain: Clipper role, signed in.
	back, cs := e.googleSignIn(g, map[string]any{"email": "New@Clip.test", "email_verified": true, "name": "New Clipper"}, false)
	if back.String() != "http://web.test/admin/dashboard" || !hasRefresh(cs) {
		t.Fatalf("new user: %s", back)
	}
	var role string
	must(t, e.pool.QueryRow(ctx, `SELECT r.name FROM "user" u JOIN role r ON r.id = u.role_id WHERE u.email = 'new@clip.test'`).Scan(&role))
	if role != "Clipper" {
		t.Fatalf("role %q", role)
	}
	// Existing password user (any domain) is linked, not duplicated.
	e.seedUser("pw@other.io")
	back, cs = e.googleSignIn(g, map[string]any{"email": "pw@other.io", "email_verified": true}, false)
	if back.Path != "/admin/dashboard" || !hasRefresh(cs) {
		t.Fatalf("link: %s", back)
	}
	var n int
	must(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM "user" WHERE email = 'pw@other.io'`).Scan(&n))
	if n != 1 {
		t.Fatal("linking must not create a second user")
	}
	// Refused cases land on /login with a code and no session.
	for name, c := range map[string]struct {
		claims map[string]any
		tamper bool
		code   string
	}{
		"other domain": {map[string]any{"email": "x@gmail.com", "email_verified": true}, false, "GOOGLE_NO_ACCOUNT"},
		"unverified":   {map[string]any{"email": "y@clip.test", "email_verified": false}, false, "GOOGLE_EMAIL_UNVERIFIED"},
		"forged state": {map[string]any{"email": "new@clip.test", "email_verified": true}, true, "GOOGLE_STATE_INVALID"},
		"wrong nonce":  {map[string]any{"email": "new@clip.test", "email_verified": true, "nonce": "replayed"}, false, "GOOGLE_SIGN_IN_FAILED"},
	} {
		back, cs := e.googleSignIn(g, c.claims, c.tamper)
		if back.Path != "/login" || back.Query().Get("error") != c.code || hasRefresh(cs) {
			t.Errorf("%s: landed on %s", name, back)
		}
	}
}
