// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M6 end-to-end tests: live progress over SSE (also across instances via
// LISTEN/NOTIFY), ZIP bundles, per-clip retry, rerun without re-analysis,
// run deletion, history filters and clip defaults.

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	jobsinfra "github.com/rekanara/nara-clipper/be/internal/jobs/infrastructure"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
)

// drive works every queued job until the queue is empty.
func (e *env) drive(tok string) {
	e.t.Helper()
	for i := 0; i < 50; i++ {
		j := e.claim(tok)
		if j == nil {
			return
		}
		e.work(tok, j)
	}
	e.t.Fatal("queue never drained")
}

// serve runs the API and the event hub for real, for streaming responses.
func (e *env) serve() string {
	e.t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(e.t, err)
	go func() { _ = e.f.Listener(ln) }()
	ctx, cancel := context.WithCancel(context.Background())
	go e.bg.Events.Run(ctx)
	e.t.Cleanup(func() { cancel(); _ = e.f.Shutdown() })
	return "http://" + ln.Addr().String() + "/api/v1"
}

// stream collects the run events of one SSE connection.
func stream(t *testing.T, url, tok string) <-chan map[string]any {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("sse: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	out := make(chan map[string]any, 100)
	go func() {
		defer resp.Body.Close()
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var v map[string]any
				_ = json.Unmarshal([]byte(data), &v)
				out <- v
			}
		}
	}()
	t.Cleanup(func() { _ = resp.Body.Close() })
	return out
}

func waitStatus(t *testing.T, ch <-chan map[string]any, status string) map[string]any {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case v, ok := <-ch:
			if !ok {
				t.Fatalf("stream closed before %s", status)
			}
			if v["status"] == status {
				return v
			}
		case <-deadline:
			t.Fatalf("no %s event", status)
		}
	}
}

func TestRunResults(t *testing.T) {
	needMinio(t)
	e := setup(t)
	ctx := context.Background()
	base := e.serve()
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate)
	tok, _ := e.login("clipper@x.io")
	wk := e.newWorker(admin, "w1")
	src := e.readySource(uid)

	// Settings defaults apply when the form sends nothing (decision M6 A9).
	r := e.do("POST", "/runs", map[string]any{"sourceId": src}, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", "defaults-1") })
	expect(t, r, 201)
	if st := r.data()["settings"].(map[string]any); st["clips"].(float64) != 10 || st["aspect"] != "9:16" || st["layout"] != "auto" || st["maxMs"].(float64) != 60000 {
		t.Fatalf("defaults: %v", st)
	}
	id := r.data()["id"].(string)
	pub := e.do("GET", "/settings/public", nil)
	if cd, _ := pub.data()["clipDefaults"].(map[string]any); cd["clips"] != float64(10) || pub.data()["urlDownload"] != true {
		t.Fatalf("public settings: %s", pub.Raw)
	}

	// Live progress: the stream starts with the run, then follows every change.
	events := stream(t, base+"/runs/"+id+"/events", tok)
	first := <-events
	if first["id"] != id || len(first["stages"].([]any)) != 5 {
		t.Fatalf("first event: %v", first)
	}
	// A second API instance hears the same change (LISTEN/NOTIFY, PRD 6.5).
	other := jobsinfra.NewHub(e.app)
	octx, cancel := context.WithCancel(ctx)
	defer cancel()
	go other.Run(octx)
	sub := other.Subscribe(id)
	time.Sleep(300 * time.Millisecond) // let it LISTEN
	e.drive(wk)
	done := waitStatus(t, events, "DONE_WITH_WARNINGS")
	select {
	case <-sub.C:
	case <-time.After(5 * time.Second):
		t.Fatal("second instance got no notification")
	}
	for _, s := range done["stages"].([]any) {
		if s.(map[string]any)["status"] != "done" {
			t.Fatalf("stages: %v", done["stages"])
		}
	}
	if b := done["bundle"].(map[string]any); b["status"] != "NONE" {
		t.Fatalf("bundle before ask: %v", b)
	}
	clips := e.do("GET", "/runs/"+id+"/clips", nil, bearer(tok))
	expect(t, clips, 200)
	if n := len(clips.Body["data"].([]any)); n != 2 {
		t.Fatalf("clips: %d", n)
	}

	// ZIP: built by a worker once, reused while the clips stay the same.
	expect(t, e.do("POST", "/runs/"+id+"/bundle", nil, bearer(tok)), 202)
	expect(t, e.do("POST", "/runs/"+id+"/bundle", nil, bearer(tok)), 202)
	if n := e.count(`SELECT count(*) FROM jobs WHERE kind = 'bundle.zip'`); n != 1 {
		t.Fatalf("bundle jobs: %d", n)
	}
	bj := e.claim(wk)
	in := bj["inputs"].(map[string]any)
	recipes := bj["params"].(map[string]any)["recipes"].(map[string]any)
	if bj["kind"] != "bundle.zip" || in["clip-01.mp4"] == nil || in["clip-01.srt"] == nil || len(in) != 2 || recipes["clip-01.recipe.json"] == nil {
		t.Fatalf("bundle payload: %v", bj)
	}
	e.work(wk, bj)
	r = e.do("POST", "/runs/"+id+"/bundle", nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["status"] != "READY" || !strings.Contains(r.data()["url"].(string), "bundle-") {
		t.Fatalf("bundle ready: %s", r.Raw)
	}
	if e.runStatus(tok, id)["bundle"].(map[string]any)["status"] != "READY" {
		t.Fatal("run view must show the ZIP")
	}

	// History lists runs with their source and clip counts, by status group.
	r = e.do("GET", "/runs?status=done", nil, bearer(tok))
	expect(t, r, 200)
	items := r.Body["data"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["clipsReady"].(float64) != 1 || items[0].(map[string]any)["clipsTotal"].(float64) != 2 ||
		items[0].(map[string]any)["sourceName"] != "talk.mp4" {
		t.Fatalf("history: %s", r.Raw)
	}
	// An upload has no duration on its source row; the list falls back to the analysis.
	if items[0].(map[string]any)["sourceDurationMs"] != float64(1500000) {
		t.Fatalf("history duration: %s", r.Raw)
	}
	expect(t, e.do("GET", "/runs?status=nope", nil, bearer(tok)), 400)

	// A clip whose recipe is invalid cannot be retried.
	failed := e.runStatus(tok, id)["clips"].([]any)[1].(map[string]any)["id"].(string)
	expect(t, e.do("POST", "/run-clips/"+failed+"/retry", nil, bearer(tok)), 409, "CLIP_NOT_RETRYABLE")

	// Rerun with only another aspect: the parent's moments are kept, no model
	// call, and nothing of the analysis runs again (decision M6 A7).
	prepared := e.count(`SELECT count(*) FROM jobs WHERE kind IN ('media.prepare', 'analysis.transcribe', 'analysis.align', 'analysis.vision')`)
	rerun := func(key string, body map[string]any) string {
		r := e.do("POST", "/runs/"+id+"/rerun", body, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", key) })
		expect(t, r, 201)
		if r.data()["parentRunId"] != id || r.data()["status"] != "SELECTING" {
			t.Fatalf("rerun: %s", r.Raw)
		}
		return r.data()["id"].(string)
	}
	// A layout outside the four choices is rejected (plan M8 A3).
	bad := e.do("POST", "/runs/"+id+"/rerun", map[string]any{"layout": "grid"}, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", "rerun-bad") })
	expect(t, bad, 400)
	// A new aspect or layout keeps the moments (no model call).
	id2 := rerun("rerun-0001", map[string]any{"aspect": "1:1", "layout": "stack"})
	mj := e.claim(wk)
	p := mj["params"].(map[string]any)
	if mj["kind"] != "moments.suggest" || len(p["candidates"].([]any)) != 2 || p["llms"] != nil || p["aspect"] != "1:1" || p["layout"] != "stack" || p["clips"].(float64) != 10 {
		t.Fatalf("rerun moments: %v", p)
	}
	e.work(wk, mj)
	// The render fails for good; with the other clip's recipe invalid, the run fails...
	rj := e.claim(wk)
	expect(t, e.wdo("/jobs/"+rj["id"].(string)+"/fail", wk, map[string]any{"code": "E_RENDER_FAILED", "message": "x", "retryable": false}), 200)
	if st := e.runStatus(tok, id2)["status"]; st != "FAILED" {
		t.Fatalf("all clips failed: %v", st)
	}
	expect(t, e.do("POST", "/runs/"+id2+"/bundle", nil, bearer(tok)), 409, "BUNDLE_NOT_READY")
	// ...and retrying that one clip brings it back (PRD 8.3 "Hasil sebagian").
	clip := e.runStatus(tok, id2)["clips"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, e.do("POST", "/run-clips/"+clip+"/retry", nil, bearer(tok)), 200)
	if st := e.runStatus(tok, id2)["status"]; st != "RENDERING" {
		t.Fatalf("after retry: %v", st)
	}
	e.drive(wk)
	if v := e.runStatus(tok, id2); v["status"] != "DONE_WITH_WARNINGS" || v["clips"].([]any)[0].(map[string]any)["status"] != "READY" {
		t.Fatalf("retried: %v", v)
	}
	// Another duration needs new moments, still on the same analysis.
	id3 := rerun("rerun-0002", map[string]any{"minMs": 15000, "maxMs": 30000})
	mj = e.claim(wk)
	if mj["params"].(map[string]any)["candidates"] != nil {
		t.Fatalf("new duration must pick again: %v", mj["params"])
	}
	e.work(wk, mj)
	e.drive(wk)
	if n := e.count(`SELECT count(*) FROM jobs WHERE kind IN ('media.prepare', 'analysis.transcribe', 'analysis.align', 'analysis.vision')`); n != prepared {
		t.Fatalf("analysis ran again: %d -> %d", prepared, n)
	}

	// Deleting a run removes its clips and files; a running one must be canceled first.
	var video, zip string
	must(t, e.pool.QueryRow(ctx, `SELECT c.video_key, r.bundle_key FROM run_clip c JOIN clip_run r ON r.id = c.run_id WHERE r.id = $1 AND c.status = 'READY'`, id).Scan(&video, &zip))
	expect(t, e.do("DELETE", "/runs/"+id, nil, bearer(tok)), 204)
	expect(t, e.do("GET", "/runs/"+id, nil, bearer(tok)), 404, "RUN_NOT_FOUND")
	st, err := storage.New(storage.Config{Endpoint: os.Getenv("TEST_MINIO_ENDPOINT"), AccessKey: "minio", SecretKey: "minio12345", Bucket: "app-test"})
	must(t, err)
	for _, k := range []string{video, zip} {
		if _, err := st.Stat(ctx, k); err == nil {
			t.Fatalf("%s still stored", k)
		}
	}
	if e.count(`SELECT count(*) FROM clip_run WHERE id = $1 AND parent_run_id IS NULL`, id2) != 1 {
		t.Fatal("children keep living without their parent")
	}
	id4 := e.newRun(tok, src, "active-01")["id"].(string)
	expect(t, e.do("DELETE", "/runs/"+id4, nil, bearer(tok)), 409, "RUN_ACTIVE")
	_ = id3
}
