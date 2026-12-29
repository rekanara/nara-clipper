// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M15 (D63): tightened clips and the opening hook.

import (
	"maps"
	"net/http"
	"strings"
	"testing"
)

func TestHookAndTighten(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate, recipesEdit)
	tok, _ := e.login("clipper@x.io")
	src := e.readySource(uid)
	old := e.newWorker(admin, "old") // an engine before 1.7
	clip := func(run string) map[string]any { return e.runStatus(tok, run)["clips"].([]any)[0].(map[string]any) }
	hook := func(start, end int) map[string]any { return map[string]any{"start_ms": start, "end_ms": end} }

	// Off by default: any worker makes the clips and is not asked for either.
	run := e.newRun(tok, src, "hook-0001")["id"].(string)
	j := e.claimMoments(old)
	if p := j["params"].(map[string]any); p["hook"] != nil || p["tighten"] != nil {
		t.Fatalf("off: %v", p)
	}
	e.work(old, j)
	e.drive(old)
	if clip(run)["hook"] != nil {
		t.Fatal("no suggestion from an old engine")
	}

	// On, with only an old worker online: plain clips and a warning, no endless wait.
	st := e.do("GET", "/settings", nil, bearer(admin)).data()
	cd := st["clipDefaults"].(map[string]any)
	if cd["tighten"] != false || cd["hook"] != false {
		t.Fatalf("defaults: %v", cd)
	}
	cd["tighten"], cd["hook"] = true, true
	expect(t, e.do("PUT", "/settings", st, bearer(admin)), 200)
	run = e.newRun(tok, src, "hook-0002")["id"].(string)
	e.drive(old)
	if v := e.runStatus(tok, run); !strings.Contains(string(mustJSON(t, v["warnings"])), "W_TIGHTEN_SKIPPED") || clip(run)["status"] != "READY" {
		t.Fatalf("old worker: %v", v)
	}

	// With a 1.7 worker online, moments and hook renders go to it only.
	wk := e.newWorker(admin, "new")
	caps := maps.Clone(goodCaps)
	caps["engine_version"], caps["kinds"] = "1.7.0", append(append([]string{}, goodCaps["kinds"].([]string)...), "render.watermark", "render.hook")
	expect(t, e.wdo("/register", wk, caps), 200)
	run = e.newRun(tok, src, "hook-0003")["id"].(string)
	if j := e.claim(old); j != nil {
		t.Fatalf("an old worker must not get it: %v", j)
	}
	j = e.claim(wk)
	if p := j["params"].(map[string]any); j["kind"] != "moments.suggest" || p["hook"] != true || p["tighten"] != true {
		t.Fatalf("moments: %v", j)
	}
	withHook := edited(t, recipe(t), func(r map[string]any) { r["hook"] = hook(12000, 15000) })
	done := func(h map[string]any) res {
		return e.wdo("/jobs/"+j["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{"clips": []any{map[string]any{
			"rank": 1, "start_ms": 1000, "end_ms": 31000, "score": 9, "title": "Klip", "reason": "r", "method": "llm", "recipe": withHook, "hook": h}}}})
	}
	bad := hook(500, 3000)
	bad["text"] = "di luar klip"
	expect(t, done(bad), 400, "JOB_OUTPUT_INVALID")
	good := hook(12000, 15000)
	good["text"] = "Ini kalimatnya."
	expect(t, done(good), 200)
	if c := clip(run); c["hook"].(map[string]any)["text"] != "Ini kalimatnya." {
		t.Fatalf("suggestion: %v", c)
	}
	if j := e.claim(old); j != nil {
		t.Fatalf("an old worker cannot play a hook: %v", j)
	}
	e.drive(wk)

	// The editor: a hook must be part of the clip, and taking it off frees the render.
	base := "/runs/" + run + "/clips/" + clip(run)["id"].(string)
	ev := e.do("GET", base+"/editor", nil, bearer(tok)).data()
	if ev["hookWorkers"] != true || ev["signalsUrl"] == "" {
		t.Fatalf("editor: %v", ev)
	}
	save := func(h any) res {
		return e.do("PUT", base+"/recipe", map[string]any{"version": clip(run)["version"], "recipe": edited(t, ev["recipe"], func(r map[string]any) { r["hook"] = h })}, bearer(tok))
	}
	expect(t, save(hook(900_000, 903_000)), 400, "RECIPE_INVALID")
	r := save(hook(12000, 14000))
	expect(t, r, 200)
	segs := segmentsOf(ev["recipe"])
	want := 2000.0
	for _, s := range segs.([]any) {
		want += s.(map[string]any)["end_ms"].(float64) - s.(map[string]any)["start_ms"].(float64)
	}
	if r.data()["durationMs"].(float64) != want {
		t.Fatalf("length with the hook: %v, want %v", r.data()["durationMs"], want)
	}
	e.drive(wk)
	expect(t, save(nil), 200)
	if j = e.claim(old); j["kind"] != "render.final" {
		t.Fatalf("without a hook any worker renders: %v", j)
	}
	e.work(old, j)

	// A rerun with another look keeps the suggestion.
	r = e.do("POST", "/runs/"+run+"/rerun", map[string]any{"clips": 2, "aspect": "1:1"}, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", "hook-rerun-1") })
	expect(t, r, 201)
	j = e.claimMoments(wk)
	if c := j["params"].(map[string]any)["candidates"].([]any)[0].(map[string]any); c["hook"].(map[string]any)["text"] != "Ini kalimatnya." {
		t.Fatalf("rerun: %v", c)
	}
}
