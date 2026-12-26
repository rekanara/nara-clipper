// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M5 end-to-end tests: the worker contract, leases and retries, the stage
// pipeline, cancellation, the fair queue and worker isolation. The worker is
// faked over HTTP; outputs go to the real storage through signed URLs.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/policy"
)

var (
	runsView      = policy.Permission{Resource: "runs", Action: "view"}
	runsCreate    = policy.Permission{Resource: "runs", Action: "create"}
	workersManage = policy.Permission{Resource: "workers", Action: "manage"}
	jobsView      = policy.Permission{Resource: "jobs", Action: "view"}
	jobsManage    = policy.Permission{Resource: "jobs", Action: "manage"}
)

var goodCaps = map[string]any{
	"engine_version": "1.1.0", "schema_versions": []int{1}, "gpu": false, "vram_gb": 0, "encoders": []string{"libx264"}, "models": []string{},
	"kinds": []string{"source.download", "media.prepare", "analysis.transcribe", "analysis.vision", "analysis.align", "moments.suggest", "render.final", "bundle.zip", "llm.ping", "recipe.refit"},
}

// wdo calls the worker API with a worker token.
func (e *env) wdo(path, tok string, body any) res {
	e.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/worker/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	return e.send(req)
}

// newWorker creates a worker as an admin and registers it.
func (e *env) newWorker(admin, name string) string {
	e.t.Helper()
	r := e.do("POST", "/workers", map[string]any{"name": name}, bearer(admin))
	expect(e.t, r, 201)
	tok := r.data()["token"].(string)
	expect(e.t, e.wdo("/register", tok, goodCaps), 200)
	return tok
}

func (e *env) claim(tok string) map[string]any {
	e.t.Helper()
	r := e.wdo("/claim", tok, map[string]any{})
	expect(e.t, r, 200)
	return r.data()
}

// produce uploads tiny output files for a job through signed PUT URLs.
func (e *env) produce(tok, jobID string, names ...string) {
	e.t.Helper()
	r := e.wdo("/jobs/"+jobID+"/uploads", tok, map[string]any{"files": names})
	expect(e.t, r, 200)
	for _, n := range names {
		req, _ := http.NewRequest("PUT", r.data()["urls"].(map[string]any)[n].(string), strings.NewReader("x"))
		resp, err := http.DefaultClient.Do(req)
		must(e.t, err)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			e.t.Fatalf("PUT %s: %d", n, resp.StatusCode)
		}
	}
}

func recipe(t *testing.T) json.RawMessage {
	raw, err := os.ReadFile("../../../schema/recipe/examples/valid/minimal.json")
	must(t, err)
	return raw
}

// work does whatever job a fake worker claims, the way the engine would.
func (e *env) work(tok string, job map[string]any) {
	e.t.Helper()
	id := job["id"].(string)
	var result any = map[string]any{}
	switch job["kind"] {
	case "media.prepare":
		e.produce(tok, id, "work.mp4", "proxy.mp4", "media.json", "chunks.json", "signals.json", "audio-000.npy", "audio-001.npy", "audio-002.npy")
		result = map[string]any{"chunks": 3, "spans": [][]int{{0, 600000}, {595000, 1200000}, {1195000, 1500000}}, "duration_ms": 1500000, "warnings": []any{}}
	case "analysis.transcribe":
		e.produce(tok, id, fmt.Sprintf("segments-%03d.json", int(job["params"].(map[string]any)["index"].(float64))))
	case "analysis.vision":
		e.produce(tok, id, "scenes.json", "faces.json")
		result = map[string]any{"warnings": []any{map[string]string{"code": "E_FACE_NONE", "message": "no faces"}}}
	case "analysis.align":
		e.produce(tok, id, "transcript.json")
		result = map[string]any{"language": "id"}
	case "moments.suggest":
		clip := func(rank int, rec json.RawMessage) map[string]any {
			return map[string]any{"rank": rank, "start_ms": 1000, "end_ms": 31000, "score": 0.9, "title": "Klip", "reason": "lucu", "hashtags": []string{"#a"}, "method": "llm", "model": "claude:claude-opus-5-5", "recipe": rec}
		}
		result = map[string]any{"clips": []any{clip(1, recipe(e.t)), clip(2, json.RawMessage(`{"schema_version":1}`))}, "warnings": []any{}}
	case "render.final":
		e.produce(tok, id, "clip.mp4", "clip.srt")
		result = map[string]any{"duration_ms": 30000, "size_bytes": 1}
	case "recipe.refit": // the engine fills the new parts; the fake hands the recipe back
		result = map[string]any{"recipe": job["params"].(map[string]any)["recipe"], "warnings": []any{}}
	case "bundle.zip":
		e.produce(tok, id, "bundle.zip")
	case "llm.ping":
		result = map[string]any{"ok": true, "latency_ms": 120, "model": "claude-opus-5-5"}
	default:
		e.t.Fatalf("unexpected kind %v", job["kind"])
	}
	expect(e.t, e.wdo("/jobs/"+id+"/complete", tok, map[string]any{"result": result}), 200)
}

// readySource stores a tiny uploaded source and returns its id.
func (e *env) readySource(owner string) string {
	e.t.Helper()
	ctx := context.Background()
	st := testStore(e.t)
	id := kernel.NewID()
	key := "sources/private/" + kernel.DefaultTenant + "/" + id + ".mp4"
	must(e.t, st.Put(ctx, key, []byte("video"), "video/mp4"))
	_, err := e.pool.Exec(ctx, `INSERT INTO source (id, tenant_id, owner_id, kind, status, filename, sha256, size_bytes, storage_key)
		VALUES ($1, $2, $3, 'UPLOAD', 'READY', 'talk.mp4', $4, 5, $5)`, id, kernel.DefaultTenant, owner, hexSum([]byte(id)), key)
	must(e.t, err)
	return id
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	must(e.t, e.pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

func (e *env) runStatus(tok, id string) map[string]any {
	e.t.Helper()
	r := e.do("GET", "/runs/"+id, nil, bearer(tok))
	expect(e.t, r, 200)
	return r.data()
}

func (e *env) newRun(tok, source, key string) map[string]any {
	e.t.Helper()
	r := e.do("POST", "/runs", map[string]any{"sourceId": source, "clips": 2}, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", key) })
	if r.Code != 201 && r.Code != 200 {
		e.t.Fatalf("run: %d %s", r.Code, r.Raw)
	}
	return r.data()
}

func TestWorkerAuthAndVersion(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")

	r := e.do("POST", "/workers", map[string]any{"name": "gpu-1"}, bearer(admin))
	expect(t, r, 201)
	tok := r.data()["token"].(string)
	if !strings.HasPrefix(tok, "ncw_") || r.data()["worker"].(map[string]any)["shared"] != false {
		t.Fatalf("worker: %s", r.Raw)
	}
	// Invariant 7: a user JWT is no worker token and a worker token is no session.
	expect(t, e.wdo("/claim", admin, map[string]any{}), 401, "WORKER_UNAUTHORIZED")
	expect(t, e.do("GET", "/runs", nil, bearer(tok)), 401)
	expect(t, e.wdo("/claim", "ncw_nope", map[string]any{}), 401, "WORKER_UNAUTHORIZED")

	old := map[string]any{}
	for k, v := range goodCaps {
		old[k] = v
	}
	old["schema_versions"] = []int{0}
	r = e.wdo("/register", tok, old)
	expect(t, r, 426, "WORKER_VERSION_UNSUPPORTED")
	if !strings.Contains(r.Raw2(), "minimum engine 1.1.0") {
		t.Fatalf("minimum version message: %s", r.Raw)
	}
	old["schema_versions"], old["engine_version"] = []int{1}, "0.2.0"
	expect(t, e.wdo("/register", tok, old), 426, "WORKER_VERSION_UNSUPPORTED")
	// A 1.0 worker would ignore layouts and the active speaker (D52).
	old["engine_version"] = "1.0.3"
	expect(t, e.wdo("/register", tok, old), 426, "WORKER_VERSION_UNSUPPORTED")
	// 1.2 kept the worker contract and 1.3 only added recipe.refit: workers from 1.1 to 1.4 all register (D54, M11 A11).
	old["engine_version"] = "1.5.0"
	expect(t, e.wdo("/register", tok, old), 426, "WORKER_VERSION_UNSUPPORTED")
	old["engine_version"] = "1.2.0"
	expect(t, e.wdo("/register", tok, old), 200)
	old["engine_version"] = "1.4.0"
	expect(t, e.wdo("/register", tok, old), 200)
	old["engine_version"] = "1.3.0"
	expect(t, e.wdo("/register", tok, old), 200)
	expect(t, e.wdo("/register", tok, goodCaps), 200)
	if d := e.claim(tok); d != nil {
		t.Fatalf("empty queue: %v", d)
	}
	r = e.do("GET", "/workers", nil, bearer(admin))
	expect(t, r, 200)
	if !strings.Contains(string(r.Raw), `"status":"ONLINE"`) || !strings.Contains(string(r.Raw), `"engineVersion":"1.1.0"`) {
		t.Fatalf("workers: %s", r.Raw)
	}
	// Only a Super Admin makes a shared worker.
	expect(t, e.do("POST", "/workers", map[string]any{"name": "shared", "shared": true}, bearer(admin)), 403, "SHARED_WORKER_FORBIDDEN")
	// Revoked token stops working.
	id := e.do("GET", "/workers", nil, bearer(admin)).Body["data"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, e.do("DELETE", "/workers/"+id, nil, bearer(admin)), 204)
	expect(t, e.wdo("/claim", tok, map[string]any{}), 401, "WORKER_UNAUTHORIZED")
}

func (r res) Raw2() string { return string(r.Raw) }

func TestRunPipelineEndToEnd(t *testing.T) {
	needStorage(t)
	e := setup(t)
	ctx := context.Background()
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate)
	tok, _ := e.login("clipper@x.io")
	wk := e.newWorker(admin, "w1")
	src := e.readySource(uid)

	expect(t, e.do("POST", "/runs", map[string]any{"sourceId": src}, bearer(tok)), 400, "IDEMPOTENCY_KEY_REQUIRED")
	run := e.newRun(tok, src, "click-0001")
	again := e.newRun(tok, src, "click-0001") // double click / resend: the same run
	if again["id"] != run["id"] || e.count(`SELECT count(*) FROM clip_run`) != 1 || run["status"] != "PREPARING" {
		t.Fatalf("idempotency: %v %v", run, again)
	}
	id := run["id"].(string)
	prepare := func() map[string]any { return e.runStatus(tok, id)["stages"].([]any)[0].(map[string]any) }
	if st := prepare(); st["key"] != "prepare" || st["status"] != "queued" { // no worker has it yet
		t.Fatalf("stage before a claim: %v", st)
	}

	prep := e.claim(wk)
	if prep["kind"] != "media.prepare" || prep["inputs"].(map[string]any)["source"] == nil || prep["lease_until"] == nil {
		t.Fatalf("prepare payload: %v", prep)
	}
	// Holding a job, the worker cannot claim another.
	expect(t, e.wdo("/claim", wk, map[string]any{}), 409, "WORKER_BUSY")
	r := e.wdo("/jobs/"+prep["id"].(string)+"/heartbeat", wk, map[string]any{"progress": 0.5})
	expect(t, r, 200)
	if r.data()["cancel"] != false {
		t.Fatalf("heartbeat: %s", r.Raw)
	}
	if st := prepare(); st["status"] != "running" || st["progress"] != 0.5 {
		t.Fatalf("stage while preparing: %v", st)
	}
	// An output outside the job's place is refused.
	expect(t, e.wdo("/jobs/"+prep["id"].(string)+"/uploads", wk, map[string]any{"files": []string{"../x"}}), 400, "JOB_OUTPUT_INVALID")
	// Complete without the outputs: refused, job still held.
	expect(t, e.wdo("/jobs/"+prep["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{"chunks": 3}}), 400, "JOB_OUTPUT_INVALID")
	e.work(wk, prep)
	if st := e.runStatus(tok, id)["status"]; st != "TRANSCRIBING" {
		t.Fatalf("after prepare: %v", st)
	}

	// Chunk transcription: one fails and retries with backoff, one loses its
	// lease, the rest succeed; nothing finished runs twice.
	seen := map[string]int{}
	var mj map[string]any
	for i := 0; i < 20 && mj == nil; i++ {
		j := e.claim(wk)
		if j == nil {
			_, err := e.pool.Exec(ctx, `UPDATE jobs SET run_after = now() WHERE status = 'QUEUED'`) // skip the backoff wait
			must(t, err)
			continue
		}
		key := fmt.Sprint(j["kind"], j["params"].(map[string]any)["index"])
		seen[key]++
		switch {
		case j["kind"] == "moments.suggest":
			mj = j
		case key == "analysis.transcribe1" && seen[key] == 1:
			expect(t, e.wdo("/jobs/"+j["id"].(string)+"/fail", wk, map[string]any{"code": "E_RESOURCE_LIMIT", "message": "oom"}), 200)
			if n := e.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'QUEUED' AND run_after > now() AND attempts = 1`, j["id"]); n != 1 {
				t.Fatal("retry must wait with backoff")
			}
		case key == "analysis.transcribe2" && seen[key] == 1: // the worker dies mid-chunk
			_, err := e.pool.Exec(ctx, `UPDATE jobs SET lease_until = now() - interval '1 second' WHERE id = $1`, j["id"])
			must(t, err)
			must(t, e.bg.Jobs.Tick(ctx))
			if n := e.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'QUEUED' AND worker_id IS NULL`, j["id"]); n != 1 {
				t.Fatal("expired lease must requeue")
			}
			expect(t, e.wdo("/jobs/"+j["id"].(string)+"/complete", wk, map[string]any{}), 409, "JOB_LEASE_LOST")
		default:
			e.work(wk, j)
		}
	}
	if mj == nil {
		t.Fatalf("pipeline did not reach moments: %v", seen)
	}
	if seen["analysis.transcribe0"] != 1 || seen["analysis.transcribe1"] != 2 || seen["analysis.transcribe2"] != 2 || seen["analysis.vision<nil>"] != 1 || seen["analysis.align<nil>"] != 1 {
		t.Fatalf("each finished stage runs once: %v", seen)
	}
	p := mj["params"].(map[string]any)
	if e.runStatus(tok, id)["status"] != "SELECTING" || p["clips"].(float64) != 2 || p["aspect"] != "9:16" || p["layout"] != "auto" || len(mj["inputs"].(map[string]any)) != 6 || mj["inputs"].(map[string]any)["work.mp4"] == nil {
		t.Fatalf("moments payload: %v", mj)
	}
	e.work(wk, mj)
	v := e.runStatus(tok, id)
	if v["status"] != "RENDERING" {
		t.Fatalf("rendering: %v", v)
	}
	rj := e.claim(wk)
	if rj["kind"] != "render.final" || rj["params"].(map[string]any)["recipe"] == nil || rj["inputs"].(map[string]any)["work.mp4"] == nil {
		t.Fatalf("render payload: %v", rj)
	}
	e.work(wk, rj)
	v = e.runStatus(tok, id)
	clips := v["clips"].([]any)
	if v["status"] != "DONE_WITH_WARNINGS" || v["progress"].(float64) != 1 || len(clips) != 2 {
		t.Fatalf("done: %v", v)
	}
	c0, c1 := clips[0].(map[string]any), clips[1].(map[string]any)
	if c0["status"] != "READY" || c0["videoUrl"] == nil || c1["status"] != "FAILED" || !strings.HasPrefix(c1["error"].(string), "RECIPE_INVALID") {
		t.Fatalf("clips: %v", clips)
	}
	// Storage is another origin, so only a file name in the link makes Download save it.
	if u := c0["videoUrl"].(string); !strings.Contains(u, "clip-01.mp4") {
		t.Fatalf("clip link does not download: %s", u)
	}
	for _, ev := range []string{"analysis.completed", "recipe.rendered", "run.completed"} {
		if e.count(`SELECT count(*) FROM outbox_event WHERE type = $1`, ev) == 0 {
			t.Fatalf("outbox %s missing", ev)
		}
	}

	// Another run on the same source reuses the analysis: straight to selecting.
	run2 := e.newRun(tok, src, "click-0002")
	if run2["status"] != "SELECTING" || e.count(`SELECT count(*) FROM jobs WHERE kind = 'media.prepare'`) != 1 {
		t.Fatalf("analysis reuse: %v", run2)
	}
	// Someone else's run is invisible.
	e.seedUser("other@x.io", runsView)
	otok, _ := e.login("other@x.io")
	expect(t, e.do("GET", "/runs/"+id, nil, bearer(otok)), 404, "RUN_NOT_FOUND")
	// Monitoring.
	r = e.do("GET", "/jobs?kind=analysis.transcribe", nil, bearer(admin))
	expect(t, r, 200)
	if r.Body["meta"].(map[string]any)["total"].(float64) != 3 {
		t.Fatalf("jobs list: %s", r.Raw)
	}
	r = e.do("GET", "/system/status", nil, bearer(admin))
	if !strings.Contains(string(r.Raw), `"onlineWorkers":1`) {
		t.Fatalf("status queue: %s", r.Raw)
	}
	r = e.doAbsolute("GET", "/api/v1/metrics", nil)
	if !strings.Contains(string(r.Raw), `nara_jobs{kind="moments.suggest",status="QUEUED"} 1`) {
		t.Fatalf("metrics: %s", r.Raw)
	}
}

func (e *env) jobOf(ctx context.Context, kind string) (string, string) {
	e.t.Helper()
	var id, status string
	must(e.t, e.pool.QueryRow(ctx, `SELECT id, status FROM jobs WHERE kind = $1 ORDER BY created_at DESC LIMIT 1`, kind).Scan(&id, &status))
	return id, status
}

// toTranscribing runs a fresh run up to chunk transcription.
func (e *env) toTranscribing(wk, tok, src, key string) string {
	e.t.Helper()
	id := e.newRun(tok, src, key)["id"].(string)
	e.work(wk, e.claim(wk))
	if st := e.runStatus(tok, id)["status"]; st != "TRANSCRIBING" {
		e.t.Fatalf("want TRANSCRIBING got %v", st)
	}
	return id
}

func TestRunCancel(t *testing.T) {
	needStorage(t)
	e := setup(t)
	ctx := context.Background()
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate)
	tok, _ := e.login("clipper@x.io")
	wk := e.newWorker(admin, "w1")
	src := e.readySource(uid)
	id := e.toTranscribing(wk, tok, src, "cancel-001")

	held := e.claim(wk) // a chunk in progress; the others are still queued
	r := e.do("POST", "/runs/"+id+"/cancel", nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["status"] != "CANCELING" {
		t.Fatalf("cancel: %s", r.Raw)
	}
	if e.count(`SELECT count(*) FROM jobs WHERE status = 'QUEUED'`) != 0 {
		t.Fatal("queued jobs must be canceled at once")
	}
	r = e.wdo("/jobs/"+held["id"].(string)+"/heartbeat", wk, map[string]any{"progress": 0.3})
	expect(t, r, 200)
	if r.data()["cancel"] != true {
		t.Fatalf("heartbeat must carry the stop order: %s", r.Raw)
	}
	// A result that arrives anyway is discarded.
	e.produce(wk, held["id"].(string), fmt.Sprintf("segments-%03d.json", int(held["params"].(map[string]any)["index"].(float64))))
	expect(t, e.wdo("/jobs/"+held["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{}}), 409, "JOB_LEASE_LOST")
	if st := e.runStatus(tok, id)["status"]; st != "CANCELED" {
		t.Fatalf("run: %v", st)
	}
	if e.count(`SELECT count(*) FROM jobs WHERE kind = 'analysis.transcribe' AND status = 'SUCCEEDED'`) != 0 || e.count(`SELECT count(*) FROM outbox_event WHERE type = 'run.canceled'`) != 1 {
		t.Fatal("no new result is stored and run.canceled is emitted")
	}
	expect(t, e.do("POST", "/runs/"+id+"/cancel", nil, bearer(tok)), 409, "RUN_FINISHED")

	// A new run continues the canceled analysis: prepare is not redone.
	id2 := e.newRun(tok, src, "cancel-002")["id"].(string)
	if e.count(`SELECT count(*) FROM jobs WHERE kind = 'media.prepare'`) != 1 || e.count(`SELECT count(*) FROM jobs WHERE kind = 'analysis.transcribe' AND status = 'QUEUED'`) != 3 {
		t.Fatal("restart must only queue the missing stages")
	}
	// Cancel while everything is still queued: CANCELED at once.
	r = e.do("POST", "/runs/"+id2+"/cancel", nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["status"] != "CANCELED" {
		t.Fatalf("all queued: %s", r.Raw)
	}
	var status string
	must(t, e.pool.QueryRow(ctx, `SELECT status FROM analysis`).Scan(&status))
	if status != "CANCELED" {
		t.Fatalf("analysis: %s", status)
	}
}

func TestFairQueue(t *testing.T) {
	needStorage(t)
	e := setup(t)
	a, _ := e.seedUser("a@x.io", runsView, runsCreate)
	b, _ := e.seedUser("b@x.io", runsView, runsCreate)
	atok, _ := e.login("a@x.io")
	btok, _ := e.login("b@x.io")
	srcA, srcB := e.readySource(a), e.readySource(b)
	for i := range 10 {
		e.newRun(atok, srcA, fmt.Sprintf("a-run-%03d", i))
	}
	if e.count(`SELECT count(*) FROM clip_run WHERE owner_id = $1 AND status = 'QUEUED'`, a) != 8 {
		t.Fatal("two runs per user at a time")
	}
	r := e.newRun(btok, srcB, "b-run-001")
	if r["status"] != "PREPARING" {
		t.Fatalf("the second user's run starts before the first user's queue drains: %v", r)
	}
	// Finishing one of A's runs admits the next one of A's.
	var first string
	must(t, e.pool.QueryRow(context.Background(), `SELECT id FROM clip_run WHERE owner_id = $1 AND status <> 'QUEUED' ORDER BY created_at LIMIT 1`, a).Scan(&first))
	expect(t, e.do("POST", "/runs/"+first+"/cancel", nil, bearer(atok)), 200)
	if e.count(`SELECT count(*) FROM clip_run WHERE owner_id = $1 AND status = 'QUEUED'`, a) != 7 {
		t.Fatal("a finished run makes room for the next")
	}
}

func TestWorkerIsolationReleaseAndFailures(t *testing.T) {
	needStorage(t)
	e := setup(t)
	ctx := context.Background()
	uid, roleID := e.seedUser("admin@x.io", all...)
	_ = roleID
	admin, _ := e.login("admin@x.io")
	tok, _ := e.login("admin@x.io")
	src := e.readySource(uid)

	// A worker of another workspace never sees this workspace's jobs (invariant 7).
	other := "019a0000-0000-7000-8000-0000000000b2"
	_, err := e.pool.Exec(ctx, `INSERT INTO workspace (id, name) VALUES ($1, 'Other') ON CONFLICT DO NOTHING`, other)
	must(t, err)
	foreign := "ncw_foreign-token"
	_, err = e.pool.Exec(ctx, `INSERT INTO worker (id, tenant_id, name, token_hash) VALUES ($1, $2, 'foreign', encode(sha256($3::bytea), 'hex'))`, kernel.NewID(), other, foreign)
	must(t, err)
	expect(t, e.wdo("/register", foreign, goodCaps), 200)
	run := e.newRun(tok, src, "iso-0001")["id"].(string)
	if j := e.claim(foreign); j != nil {
		t.Fatalf("foreign worker claimed %v", j)
	}
	// A shared worker serves every workspace.
	shared := "ncw_shared-token"
	_, err = e.pool.Exec(ctx, `INSERT INTO worker (id, name, token_hash) VALUES ($1, 'shared', encode(sha256($2::bytea), 'hex'))`, kernel.NewID(), shared)
	must(t, err)
	expect(t, e.wdo("/register", shared, goodCaps), 200)
	j := e.claim(shared)
	if j == nil || j["kind"] != "media.prepare" {
		t.Fatalf("shared worker: %v", j)
	}
	// SIGTERM: the lease is released and the attempt does not count.
	expect(t, e.wdo("/jobs/"+j["id"].(string)+"/fail", shared, map[string]any{"code": "INTERNAL", "message": "shutting down", "released": true}), 200)
	if e.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'QUEUED' AND attempts = 0 AND run_after <= now()`, j["id"]) != 1 {
		t.Fatal("released job goes straight back with the attempt refunded")
	}
	// A restarted worker (a fresh /register) gets its job back at once, not after the lease;
	// the crashed attempt still counts, so a job that keeps killing its worker ends up failed.
	j = e.claim(shared)
	expect(t, e.wdo("/register", shared, goodCaps), 200)
	if again := e.claim(shared); again == nil || again["id"] != j["id"] {
		t.Fatalf("restarted worker: %v", again)
	}
	if e.count(`SELECT count(*) FROM jobs WHERE id = $1 AND attempts = 2 AND error_code = 'E_LEASE_EXPIRED'`, j["id"]) != 1 {
		t.Fatal("restart counts the crashed attempt")
	}
	expect(t, e.wdo("/jobs/"+j["id"].(string)+"/fail", shared, map[string]any{"code": "INTERNAL", "message": "shutting down", "released": true}), 200)
	// Revoking a worker that holds a job puts the job back.
	wk := e.newWorker(admin, "w1")
	j = e.claim(wk)
	wid := e.do("GET", "/workers", nil, bearer(admin)).Body["data"].([]any)
	for _, w := range wid {
		if w.(map[string]any)["name"] == "w1" {
			expect(t, e.do("DELETE", "/workers/"+w.(map[string]any)["id"].(string), nil, bearer(admin)), 204)
		}
	}
	if e.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'QUEUED'`, j["id"]) != 1 {
		t.Fatal("deleted worker's job requeued")
	}
	// A fatal engine error is not retried and fails the run.
	j = e.claim(shared)
	expect(t, e.wdo("/jobs/"+j["id"].(string)+"/fail", shared, map[string]any{"code": "E_MEDIA_UNSUPPORTED", "message": "no streams", "retryable": false}), 200)
	v := e.runStatus(tok, run)
	if v["status"] != "FAILED" || !strings.HasPrefix(v["error"].(string), "E_MEDIA_UNSUPPORTED") {
		t.Fatalf("fatal: %v", v)
	}
	if e.count(`SELECT count(*) FROM outbox_event WHERE type IN ('job.failed', 'run.failed')`) != 2 {
		t.Fatal("job.failed and run.failed events")
	}
	// Admin retry reopens the analysis; a new run then picks it up.
	expect(t, e.do("POST", "/jobs/"+j["id"].(string)+"/retry", nil, bearer(admin)), 200)
	expect(t, e.do("POST", "/jobs/"+j["id"].(string)+"/retry", nil, bearer(admin)), 409, "JOB_STATE")
	e.newRun(tok, src, "iso-0002")
	if e.count(`SELECT count(*) FROM jobs WHERE kind = 'media.prepare' AND status = 'QUEUED'`) != 1 {
		t.Fatal("one prepare job after retry + new run")
	}
	// Admin cancel of a queued job fails what needed it.
	expect(t, e.do("POST", "/jobs/"+j["id"].(string)+"/cancel", nil, bearer(admin)), 200)
	var st string
	must(t, e.pool.QueryRow(ctx, `SELECT status FROM analysis`).Scan(&st))
	if st != "FAILED" {
		t.Fatalf("analysis after admin cancel: %s", st)
	}

	// Two server instances: the queue tick runs on one at a time.
	held := make(chan struct{})
	done := make(chan bool)
	go func() {
		_, _ = e.bg.Lock(ctx, 0x6e617261_0003, func(context.Context) error { held <- struct{}{}; <-held; return nil })
	}()
	<-held
	go func() {
		ran, err := e.bg.Lock(ctx, 0x6e617261_0003, func(context.Context) error { return nil })
		must(t, err)
		done <- ran
	}()
	if <-done {
		t.Fatal("second instance must skip while the first holds the lock")
	}
	held <- struct{}{}
}
