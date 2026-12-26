// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// M13 (D60): autosaved drafts, rendering them, and watermarks.

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"maps"
	"strings"
	"testing"
)

func pngBytes(t *testing.T) []byte {
	var b bytes.Buffer
	must(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 4, 2))))
	return b.Bytes()
}

func overlays(rec any) []any {
	o, _ := rec.(map[string]any)["overlays"].([]any)
	return o
}

func cut(start, end int) func(r map[string]any) {
	return func(r map[string]any) { r["segments"] = []any{map[string]any{"start_ms": start, "end_ms": end}} }
}

func TestDraftsAndWatermarks(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate, recipesEdit)
	tok, _ := e.login("clipper@x.io")
	e.seedUser("other@x.io", runsView, runsCreate, recipesEdit)
	otok, _ := e.login("other@x.io")
	old := e.newWorker(admin, "old") // engine without watermarks
	src := e.readySource(uid)

	// Uploads: magic bytes decide, SVG and big files are refused, the same bytes are one image.
	expect(t, e.upload("/watermarks", "file", "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), tok), 400, "WATERMARK_INVALID")
	expect(t, e.upload("/watermarks", "file", "big.png", append(pngBytes(t), make([]byte, 5<<20)...), tok), 400, "WATERMARK_INVALID")
	r := e.upload("/watermarks", "file", "logo.png", pngBytes(t), tok)
	expect(t, r, 201)
	asset := r.data()["id"].(string)
	if again := e.upload("/watermarks", "file", "logo2.png", pngBytes(t), tok); again.data()["id"] != asset {
		t.Fatalf("same bytes: %s", again.Raw)
	}
	r = e.do("GET", "/watermarks", nil, bearer(tok))
	if l := r.Body["data"].([]any); len(l) != 1 || l[0].(map[string]any)["url"] == "" {
		t.Fatalf("list: %s", r.Raw)
	}
	wm := map[string]any{"asset": asset, "anchor": "top_right", "width": 0.25, "opacity": 0.85}

	// The install's default goes on new clips, unless no worker can draw it.
	st := e.do("GET", "/settings", nil, bearer(admin)).data()
	st["clipDefaults"].(map[string]any)["watermark"] = map[string]any{"asset": asset, "anchor": "middle", "width": 0.25, "opacity": 0.85}
	expect(t, e.do("PUT", "/settings", st, bearer(admin)), 400)
	st["clipDefaults"].(map[string]any)["watermark"] = wm
	expect(t, e.do("PUT", "/settings", st, bearer(admin)), 200)
	run := e.newRun(tok, src, "draft-0001")["id"].(string)
	for j := e.claim(old); j != nil; j = e.claim(old) {
		e.work(old, j)
	}
	v := e.runStatus(tok, run)
	clip := func() map[string]any { return e.runStatus(tok, run)["clips"].([]any)[0].(map[string]any) }
	if !strings.Contains(string(mustJSON(t, v["warnings"])), "W_WATERMARK_SKIPPED") || len(overlays(clip()["recipe"])) != 0 || clip()["status"] != "READY" {
		t.Fatalf("old worker: %v", v)
	}
	wk := e.newWorker(admin, "new")
	caps := maps.Clone(goodCaps)
	caps["engine_version"], caps["kinds"] = "1.5.0", append(append([]string{}, goodCaps["kinds"].([]string)...), "render.watermark")
	expect(t, e.wdo("/register", wk, caps), 200)

	// Autosave: nothing renders, the video and the version stay.
	base := "/runs/" + run + "/clips/" + clip()["id"].(string)
	rec := e.do("GET", base+"/editor", nil, bearer(tok)).data()["recipe"]
	expect(t, e.do("POST", base+"/render", map[string]any{"version": 1}, bearer(tok)), 409, "CLIP_NO_DRAFT")
	draft := func(rev int, recipe, over any) res {
		return e.do("PUT", base+"/draft", map[string]any{"version": clip()["version"], "rev": rev, "recipe": recipe, "base": over}, bearer(tok))
	}
	titled := edited(t, rec, func(r map[string]any) { r["meta"].(map[string]any)["title"] = "Draf" })
	r = draft(0, titled, titled)
	expect(t, r, 200)
	if c := clip(); r.data()["rev"].(float64) != 1 || c["hasDraft"] != true || c["status"] != "READY" || c["version"].(float64) != 1 || c["title"] != "Draf" || r.data()["hasDraft"] != true {
		t.Fatalf("draft: %s %v", r.Raw, c)
	}
	expect(t, draft(0, titled, titled), 409, "CLIP_VERSION_CONFLICT") // another tab
	expect(t, e.do("PUT", base+"/draft", map[string]any{"version": 1, "rev": 1, "recipe": titled}, bearer(tok)), 400)
	expect(t, e.do("PUT", base+"/draft", map[string]any{"version": 1, "rev": 1, "recipe": titled, "base": titled}, bearer(otok)), 404)
	ev := e.do("GET", base+"/editor", nil, bearer(tok)).data()
	if ev["draft"].(map[string]any)["recipe"].(map[string]any)["meta"].(map[string]any)["title"] != "Draf" || ev["draftRev"].(float64) != 1 || ev["watermarkWorkers"] != true {
		t.Fatalf("editor: %v", ev)
	}
	expect(t, draft(1, rec, rec), 200) // undone: no draft left
	if clip()["hasDraft"] != false {
		t.Fatal("a draft equal to the version must be cleared")
	}

	// A shorter cut inside the base needs no refit; the old video is replaced after the render.
	short := edited(t, titled, cut(2000, 20000))
	short["captions"].(map[string]any)["words"] = []any{}
	expect(t, draft(2, short, titled), 200)
	r = e.do("POST", base+"/render", map[string]any{"version": 1}, bearer(tok))
	expect(t, r, 200)
	if c := r.data(); c["version"].(float64) != 2 || c["status"] != "PENDING" || c["hasDraft"] != false {
		t.Fatalf("render: %s", r.Raw)
	}
	j := e.claim(old)
	if j["kind"] != "render.final" {
		t.Fatalf("no refit for a cut: %v", j)
	}
	e.work(old, j)

	// Restoring a part the base still covers: no refit. A part beyond it: refit from that base.
	expect(t, draft(0, edited(t, titled, cut(1000, 20000)), titled), 200)
	expect(t, e.do("POST", base+"/render", map[string]any{"version": 2}, bearer(tok)), 200)
	if j = e.claim(old); j["kind"] != "render.final" {
		t.Fatalf("restored part: %v", j)
	}
	e.work(old, j)
	over := segmentsOf(titled)
	wide := edited(t, titled, cut(500, 40000))
	expect(t, draft(0, wide, titled), 200)
	expect(t, e.do("POST", base+"/render", map[string]any{"version": 3}, bearer(tok)), 200)
	expect(t, draft(0, wide, wide), 409, "CLIP_BUSY") // the new parts are being filled
	j = e.claim(old)
	if j["kind"] != "recipe.refit" || string(mustJSON(t, segmentsOf(j["params"].(map[string]any)["base"]))) != string(mustJSON(t, over)) {
		t.Fatalf("refit base: %v", j)
	}
	e.work(old, j)
	e.work(old, e.claim(old))

	// Watermark on several clips at once: drafts, and only the new worker gets the render.
	cid := clip()["id"].(string)
	expect(t, e.do("POST", "/runs/"+run+"/watermark", map[string]any{"clipIds": []string{cid}, "watermark": wm}, bearer(otok)), 404)
	bad := maps.Clone(wm)
	bad["asset"] = uid
	expect(t, e.do("POST", "/runs/"+run+"/watermark", map[string]any{"clipIds": []string{cid}, "watermark": bad}, bearer(tok)), 404, "WATERMARK_NOT_FOUND")
	expect(t, e.do("POST", "/runs/"+run+"/watermark", map[string]any{"clipIds": []string{cid}, "watermark": wm}, bearer(tok)), 200)
	expect(t, e.do("POST", base+"/render", map[string]any{"version": 4}, bearer(tok)), 200)
	if j = e.claim(old); j != nil {
		t.Fatalf("an old worker got a watermark render: %v", j)
	}
	j = e.claim(wk)
	if j["kind"] != "render.final" || j["inputs"].(map[string]any)["watermark-"+asset] == nil {
		t.Fatalf("watermark render: %v", j)
	}
	expect(t, e.do("DELETE", base, nil, bearer(tok)), 409, "CLIP_BUSY")
	e.work(wk, j)
	if o := overlays(clip()["recipe"]); len(o) != 1 || o[0].(map[string]any)["anchor"] != "top_right" {
		t.Fatalf("overlay: %v", o)
	}
	expect(t, e.do("POST", "/runs/"+run+"/watermark", map[string]any{"clipIds": []string{cid}, "watermark": nil}, bearer(tok)), 200)
	if clip()["hasDraft"] != true {
		t.Fatal("taking it off is a draft")
	}

	// With a worker that draws it, new clips start with the default.
	run2 := e.newRun(tok, src, "draft-0002")["id"].(string)
	for j := e.claim(wk); j != nil; j = e.claim(wk) {
		e.work(wk, j)
	}
	if c := e.runStatus(tok, run2)["clips"].([]any)[0].(map[string]any); len(overlays(c["recipe"])) != 1 || c["status"] != "READY" {
		t.Fatalf("default watermark: %v", c)
	}

	// Delete a clip.
	expect(t, e.do("DELETE", base, nil, bearer(otok)), 404)
	expect(t, e.do("DELETE", base, nil, bearer(tok)), 204)
	if n := len(e.runStatus(tok, run)["clips"].([]any)); n != 1 {
		t.Fatalf("clips left: %d", n)
	}
}

func segmentsOf(rec any) any { return rec.(map[string]any)["segments"] }

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return b
}
