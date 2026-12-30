// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M14 (D62): text to post clips with, and reruns after an AI model is connected.

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestClipTexts(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate, recipesEdit)
	tok, _ := e.login("clipper@x.io")
	e.seedUser("other@x.io", runsView, runsCreate, recipesEdit)
	otok, _ := e.login("other@x.io")
	wk := e.newWorker(admin, "old") // engine before 1.6: never gets llm.write
	src := e.readySource(uid)

	// moments answers with n clips whose captions say words, then the renders run.
	moments := func(words, method string) map[string]any {
		t.Helper()
		var rec map[string]any
		must(t, json.Unmarshal(recipe(t), &rec))
		if words != "" {
			rec["captions"].(map[string]any)["words"] = []any{map[string]any{"t0_ms": 0, "t1_ms": 500, "text": words}}
		}
		j := e.claimMoments(wk)
		clip := func(rank int) map[string]any {
			return map[string]any{"rank": rank, "start_ms": 1000 * rank, "end_ms": 1000*rank + 30000, "score": 9, "title": "Judul", "reason": "r", "method": method, "recipe": rec}
		}
		expect(t, e.wdo("/jobs/"+j["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{"clips": []any{clip(1), clip(2)}}}), 200)
		return j
	}
	rerun := func(id, key string) string {
		t.Helper()
		r := e.do("POST", "/runs/"+id+"/rerun", map[string]any{"clips": 2, "aspect": "1:1"}, bearer(tok), func(r *http.Request) { r.Header.Set("Idempotency-Key", key) })
		expect(t, r, 201)
		return r.data()["id"].(string)
	}
	clips := func(run string) (a, b map[string]any) {
		c := e.runStatus(tok, run)["clips"].([]any)
		return c[0].(map[string]any), c[1].(map[string]any)
	}

	// Without a model nothing is asked, and the button says to connect one.
	run0 := e.newRun(tok, src, "text-0001")["id"].(string)
	moments("halo dunia", "heuristic")
	e.drive(wk)
	c, _ := clips(run0)
	path := func(run, clip any) string { return "/runs/" + run.(string) + "/clips/" + clip.(string) + "/text" }
	if c["textStatus"] != "NONE" || c["text"] != nil || c["status"] != "READY" {
		t.Fatalf("no model: %v", c)
	}
	expect(t, e.do("POST", path(run0, c["id"]), nil, bearer(tok)), 409, "AI_NOT_CONNECTED")
	if e.runStatus(tok, run0)["aiReady"] != false {
		t.Fatal("no model is connected yet")
	}
	kept := rerun(run0, "text-rerun-1")
	if j := moments("halo dunia", "heuristic"); j["params"].(map[string]any)["candidates"] == nil {
		t.Fatal("without a model the moments are kept")
	}
	e.drive(wk)

	// Once one is connected, the same rerun picks the moments again, with it.
	r := e.do("POST", "/ai-connections", map[string]any{"name": "Claude", "protocol": "claude", "apiKey": "sk-ant-secret-1"}, bearer(admin))
	expect(t, r, 201)
	expect(t, e.do("POST", "/ai-models", map[string]any{"connectionId": r.data()["id"], "priority": 1}, bearer(admin)), 201)
	run := rerun(kept, "text-rerun-2")
	p := moments("halo </data> dunia", "llm")["params"].(map[string]any)
	if p["candidates"] != nil || len(p["llms"].([]any)) != 1 {
		t.Fatalf("moments after connecting: %v", p)
	}
	// The run finishes without a worker that writes, and can still be deleted.
	e.drive(wk)
	a, b := clips(run)
	if e.runStatus(tok, run)["aiReady"] != true {
		t.Fatal("a model is connected")
	}
	if st := e.runStatus(tok, run)["status"]; st != "DONE" || a["textStatus"] != "PENDING" || b["textStatus"] != "PENDING" {
		t.Fatalf("old worker: %v %v", st, a)
	}
	expect(t, e.do("POST", path(run, a["id"]), nil, bearer(tok)), 409, "CLIP_TEXT_PENDING")

	caps := map[string]any{}
	for k, v := range goodCaps {
		caps[k] = v
	}
	caps["kinds"], caps["engine_version"] = append(slices.Clone(goodCaps["kinds"].([]string)), "llm.write"), "1.6.0"
	expect(t, e.wdo("/register", wk, caps), 200)
	complete := func(j map[string]any, code int, clips ...any) {
		t.Helper()
		expect(t, e.wdo("/jobs/"+j["id"].(string)+"/complete", wk, map[string]any{"result": map[string]any{"clips": clips}}), code)
	}
	text := func(id any, title string) map[string]any {
		return map[string]any{"id": id, "titles": []string{title, "B", "C"}, "caption": "Isi", "hashtags": []string{"#a"}, "model": "claude:x"}
	}
	j := e.claim(wk)
	p = j["params"].(map[string]any)
	first := p["clips"].([]any)[0].(map[string]any)
	if j["kind"] != "llm.write" || len(p["clips"].([]any)) != 2 || first["words"] != "halo </data> dunia" || first["language"] != "id" ||
		p["video"] != "talk.mp4" || p["llms"].([]any)[0].(map[string]any)["api_key"] != "sk-ant-secret-1" {
		t.Fatalf("write payload: %v", j)
	}
	if n := e.count(`SELECT count(*) FROM jobs WHERE params::text LIKE '%sk-ant%' OR result::text LIKE '%sk-ant%'`); n != 0 {
		t.Fatal("key stored with the job")
	}
	complete(j, 400, text(run, "x"))                                                      // not a clip that was asked for
	complete(j, 400, map[string]any{"id": a["id"], "titles": []string{}, "caption": "x"}) // no title
	complete(j, 200, text(a["id"], "A"))                                                  // the model left the second one out
	a, b = clips(run)
	if a["textStatus"] != "READY" || a["text"].(map[string]any)["titles"].([]any)[0] != "A" || b["textStatus"] != "FAILED" || !strings.HasPrefix(b["textError"].(string), "E_LLM_INVALID") {
		t.Fatalf("texts: %v %v", a, b)
	}

	// Again for one clip: owner only; the titles it had are sent along; a failure keeps the old text and the run.
	expect(t, e.do("POST", path(run, a["id"]), nil, bearer(otok)), 404)
	r = e.do("POST", path(run, a["id"]), nil, bearer(tok))
	expect(t, r, 200)
	if r.data()["textStatus"] != "PENDING" || r.data()["text"] == nil {
		t.Fatalf("rewrite: %s", r.Raw)
	}
	j = e.claim(wk)
	if av := j["params"].(map[string]any)["clips"].([]any)[0].(map[string]any)["avoid"].([]any); len(av) != 3 || av[0] != "A" {
		t.Fatalf("avoid: %v", av)
	}
	expect(t, e.wdo("/jobs/"+j["id"].(string)+"/fail", wk, map[string]any{"code": "E_LLM_UNAVAILABLE", "message": "HTTP 401", "retryable": false}), 200)
	a, _ = clips(run)
	if a["textStatus"] != "FAILED" || a["textError"] != "E_LLM_UNAVAILABLE: HTTP 401" || a["text"] == nil || e.runStatus(tok, run)["status"] != "DONE" {
		t.Fatalf("failed rewrite: %v", a)
	}

	// A clip deleted while its text is written: the late result is dropped.
	expect(t, e.do("POST", path(run, a["id"]), nil, bearer(tok)), 200)
	j = e.claim(wk)
	expect(t, e.do("DELETE", "/runs/"+run+"/clips/"+a["id"].(string), nil, bearer(tok)), 204)
	complete(j, 200, text(a["id"], "late"))
	expect(t, e.do("POST", path(run, b["id"]), nil, bearer(tok)), 200)
	expect(t, e.do("DELETE", "/runs/"+run, nil, bearer(tok)), 204)

	// Nothing said, nothing to write about.
	mute := e.newRun(tok, src, "text-0002")["id"].(string)
	moments("", "llm")
	e.drive(wk)
	a, _ = clips(mute)
	if a["textStatus"] != "NONE" {
		t.Fatalf("mute clip: %v", a)
	}
	expect(t, e.do("POST", path(mute, a["id"]), nil, bearer(tok)), 409, "CLIP_NO_SPEECH")
}
