// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

import (
	"strings"
	"testing"

	"github.com/rekanara/nara-clipper/be/internal/policy"
)

// A run on a YouTube link shows the download as its own step, not as a
// "Preparing video" that never moves.
func TestRunShowsTheLinkDownload(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", workersManage)
	admin, _ := e.login("admin@x.io")
	e.seedUser("clipper@x.io", runsView, runsCreate, policy.Permission{Resource: "sources", Action: "create"})
	tok, _ := e.login("clipper@x.io")
	wk := e.newWorker(admin, "w1")
	r := e.do("POST", "/sources/from-url", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ", "rightsConfirmed": true}, bearer(tok))
	expect(t, r, 201)
	id := e.newRun(tok, r.data()["source"].(map[string]any)["id"].(string), "link-0001")["id"].(string)

	stages := func() string {
		var out []string
		for _, s := range e.runStatus(tok, id)["stages"].([]any)[:3] {
			s := s.(map[string]any)
			out = append(out, s["key"].(string)+":"+s["status"].(string))
		}
		return strings.Join(out, " ")
	}
	if got := stages(); got != "download:queued prepare:waiting transcribe:waiting" {
		t.Fatalf("before a worker: %s", got)
	}
	job := e.claim(wk)
	if job["kind"] != "source.download" {
		t.Fatalf("claimed %v", job["kind"])
	}
	expect(t, e.wdo("/jobs/"+job["id"].(string)+"/heartbeat", wk, map[string]any{"progress": 0.5}), 200)
	if got := stages(); got != "download:running prepare:waiting transcribe:waiting" {
		t.Fatalf("while downloading: %s", got)
	}
	if p := e.runStatus(tok, id)["progress"].(float64); p < 0.049 || p > 0.051 {
		t.Fatalf("progress at half of the download: %v", p)
	}
}
