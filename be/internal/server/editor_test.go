// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M11a: the clip editor saves recipe versions and renders them again.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/policy"
)

var recipesEdit = policy.Permission{Resource: "recipes", Action: "edit"}

// edited returns the recipe with changes applied to its top-level keys.
func edited(t *testing.T, raw any, change func(r map[string]any)) map[string]any {
	t.Helper()
	b, _ := json.Marshal(raw)
	var r map[string]any
	must(t, json.Unmarshal(b, &r))
	change(r)
	return r
}

func TestClipEditor(t *testing.T) {
	needStorage(t)
	e := setup(t)
	ctx := context.Background()
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate, recipesEdit)
	tok, _ := e.login("clipper@x.io")
	e.seedUser("viewer@x.io", runsView)
	vtok, _ := e.login("viewer@x.io")
	wk := e.newWorker(admin, "w1")
	src := e.readySource(uid)

	run := e.newRun(tok, src, "edit-0001")["id"].(string)
	for j := e.claim(wk); j != nil; j = e.claim(wk) {
		e.work(wk, j)
	}
	v := e.runStatus(tok, run)
	if v["status"] != "DONE_WITH_WARNINGS" {
		t.Fatalf("run: %v", v["status"])
	}
	clip := v["clips"].([]any)[0].(map[string]any)
	cid := clip["id"].(string)
	base := "/runs/" + run + "/clips/" + cid

	// The editor view: active recipe, version 1, signed analysis URLs.
	expect(t, e.do("GET", base+"/editor", nil, bearer(vtok)), 403)
	r := e.do("GET", base+"/editor", nil, bearer(tok))
	expect(t, r, 200)
	ev := r.data()
	if ev["clip"].(map[string]any)["version"].(float64) != 1 || ev["proxyUrl"] == "" || ev["transcriptUrl"] == "" || ev["refit"] != false || ev["refitWorkers"] != true {
		t.Fatalf("editor view: %s", r.Raw)
	}
	rec := ev["recipe"]

	// A caption-only edit: version 2, render again without refit.
	v2 := edited(t, rec, func(r map[string]any) { r["meta"].(map[string]any)["title"] = "Judul baru" })
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 1, "recipe": v2}, bearer(vtok)), 403)
	r = e.do("PUT", base+"/recipe", map[string]any{"version": 1, "recipe": v2}, bearer(tok))
	expect(t, r, 200)
	if c := r.data(); c["version"].(float64) != 2 || c["status"] != "PENDING" || c["title"] != "Judul baru" {
		t.Fatalf("save: %s", r.Raw)
	}
	if st := e.runStatus(tok, run)["status"]; st != "RENDERING" {
		t.Fatalf("run reopened: %v", st)
	}
	if e.count(`SELECT count(*) FROM jobs WHERE kind = 'render.final' AND status = 'QUEUED' AND dedup_key = $1`, "c:"+cid+":render:v2") != 1 {
		t.Fatal("render v2 must be queued")
	}
	var by string
	must(t, e.pool.QueryRow(ctx, `SELECT recipe->'provenance'->>'created_by' FROM run_clip_version WHERE clip_id = $1 AND version = 2`, cid).Scan(&by))
	if by != "user" {
		t.Fatalf("provenance: %s", by)
	}

	// Saving from a stale version, or changing the source, is refused.
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 1, "recipe": v2}, bearer(tok)), 409, "CLIP_VERSION_CONFLICT")
	bad := edited(t, v2, func(r map[string]any) { r["source"].(map[string]any)["id"] = "other" })
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 2, "recipe": bad}, bearer(tok)), 400, "RECIPE_INVALID")
	bad = edited(t, v2, func(r map[string]any) { r["segments"] = []any{map[string]any{"start_ms": 5000, "end_ms": 1000}} })
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 2, "recipe": bad}, bearer(tok)), 400, "RECIPE_INVALID")

	// Moving the cut before v2 rendered: v2's render is canceled, v3 refits first.
	v3 := edited(t, v2, func(r map[string]any) { r["segments"] = []any{map[string]any{"start_ms": 2000, "end_ms": 32000}} })
	r = e.do("PUT", base+"/recipe", map[string]any{"version": 2, "recipe": v3}, bearer(tok))
	expect(t, r, 200)
	if c := r.data(); c["startMs"].(float64) != 2000 || c["durationMs"].(float64) != 30000 {
		t.Fatalf("v3: %s", r.Raw)
	}
	if e.count(`SELECT count(*) FROM jobs WHERE dedup_key = $1 AND status = 'CANCELED'`, "c:"+cid+":render:v2") != 1 {
		t.Fatal("v2 render must be canceled")
	}
	ev = e.do("GET", base+"/editor", nil, bearer(tok)).data()
	if ev["refit"] != true {
		t.Fatal("v3 waits for refit")
	}
	j := e.claim(wk)
	p := j["params"].(map[string]any)
	if j["kind"] != "recipe.refit" || p["version"].(float64) != 3 || p["base"].(map[string]any)["meta"].(map[string]any)["title"] != "Judul baru" || p["layout"] != "auto" || j["inputs"].(map[string]any)["work.mp4"] == nil {
		t.Fatalf("refit payload: %v", j)
	}
	e.work(wk, j)
	j = e.claim(wk)
	if j["kind"] != "render.final" || j["params"].(map[string]any)["version"].(float64) != 3 {
		t.Fatalf("render v3: %v", j)
	}
	e.work(wk, j)
	v = e.runStatus(tok, run)
	clip = v["clips"].([]any)[0].(map[string]any)
	if v["status"] != "DONE_WITH_WARNINGS" || clip["status"] != "READY" || clip["version"].(float64) != 3 || !strings.Contains(clip["videoUrl"].(string), "v3-clip.mp4") {
		t.Fatalf("after v3: %v", v)
	}
	st := testStore(t)
	key := func(name string) string {
		return "renders/private/" + kernel.DefaultTenant + "/" + run + "/" + cid + "/" + name
	}
	if _, err := st.Stat(ctx, key("clip.mp4")); err == nil {
		t.Fatal("the version 1 video must be removed")
	}
	if _, err := st.Stat(ctx, key("v3-clip.mp4")); err != nil {
		t.Fatalf("v3 video: %v", err)
	}

	// A save while v4 renders: the v4 result is dropped, v5 wins.
	v4 := edited(t, v3, func(r map[string]any) { r["meta"].(map[string]any)["title"] = "Empat" })
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 3, "recipe": v4}, bearer(tok)), 200)
	held := e.claim(wk)
	v5 := edited(t, v3, func(r map[string]any) { r["meta"].(map[string]any)["title"] = "Lima" })
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 4, "recipe": v5}, bearer(tok)), 200)
	e.produce(wk, held["id"].(string), "clip.mp4", "clip.srt")
	expect(t, e.wdo("/jobs/"+held["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{"duration_ms": 30000, "size_bytes": 1}}), 409, "JOB_LEASE_LOST")
	clip = e.runStatus(tok, run)["clips"].([]any)[0].(map[string]any)
	if clip["status"] != "PENDING" || clip["version"].(float64) != 5 {
		t.Fatalf("stale v4 must not land: %v", clip)
	}
	e.work(wk, e.claim(wk))
	clip = e.runStatus(tok, run)["clips"].([]any)[0].(map[string]any)
	if clip["status"] != "READY" || clip["title"] != "Lima" || !strings.Contains(clip["videoUrl"].(string), "v5-clip.mp4") {
		t.Fatalf("v5: %v", clip)
	}

	// History, one version, restore.
	r = e.do("GET", base+"/versions", nil, bearer(tok))
	expect(t, r, 200)
	hist := r.Body["data"].([]any)
	if h := hist[0].(map[string]any); len(hist) != 5 || h["version"].(float64) != 5 || h["recipe"] != nil || h["createdByName"] == nil {
		t.Fatalf("versions: %s", r.Raw)
	}
	r = e.do("GET", base+"/versions/1", nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["recipe"].(map[string]any)["meta"].(map[string]any)["title"] != rec.(map[string]any)["meta"].(map[string]any)["title"] {
		t.Fatalf("version 1: %s", r.Raw)
	}
	expect(t, e.do("GET", base+"/versions/99", nil, bearer(tok)), 404, "CLIP_VERSION_NOT_FOUND")
	expect(t, e.do("POST", base+"/versions/1/restore", map[string]any{"version": 4}, bearer(tok)), 409, "CLIP_VERSION_CONFLICT")
	r = e.do("POST", base+"/versions/1/restore", map[string]any{"version": 5}, bearer(tok))
	expect(t, r, 200)
	if r.data()["version"].(float64) != 6 || e.count(`SELECT count(*) FROM jobs WHERE dedup_key = $1`, fmt.Sprintf("c:%s:refit:v6", cid)) != 1 {
		t.Fatalf("restore: %s", r.Raw)
	}

	// Someone else's clip is invisible.
	e.seedUser("other@x.io", runsView, recipesEdit)
	otok, _ := e.login("other@x.io")
	expect(t, e.do("GET", base+"/versions", nil, bearer(otok)), 404)
	expect(t, e.do("PUT", base+"/recipe", map[string]any{"version": 6, "recipe": v5}, bearer(otok)), 404)
}
