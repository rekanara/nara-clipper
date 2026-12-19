// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

// Decision D50: AI connections, the model chain a worker gets (priority,
// round robin) and the connection test that runs on a worker.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
	"github.com/rekanara/nara-clipper/be/internal/policy"
)

func TestAIConnectionKeyEncrypted(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.seedUser("ai@x.io", policy.Permission{Resource: "aiProviders", Action: "manage"})
	tok, _ := e.login("ai@x.io")

	r := e.do("GET", "/ai-connections", nil, bearer(tok))
	expect(t, r, 200)
	if len(r.Body["data"].([]any)) != 0 {
		t.Fatalf("no connection by default: %s", r.Raw)
	}
	secret := "sk-ant-test-0123456789abcd"
	r = e.do("POST", "/ai-connections", map[string]any{"name": "Lab", "protocol": "openai", "baseUrl": "http://10.0.0.5:11434/v1/", "apiKey": secret}, bearer(tok))
	expect(t, r, 201)
	id := r.data()["id"].(string)
	if strings.Contains(string(r.Raw), secret) || r.data()["keyHint"] != "••••abcd" || r.data()["baseUrl"] != "http://10.0.0.5:11434/v1" {
		t.Fatalf("create: %s", r.Raw)
	}
	var enc string
	must(t, e.pool.QueryRow(ctx, `SELECT api_key_enc FROM ai_connection`).Scan(&enc))
	ring, _ := crypto.ParseKeyring(testEncryptionKeys)
	if plain, err := ring.Decrypt(enc); strings.Contains(enc, secret) || err != nil || plain != secret {
		t.Fatalf("stored key must be ciphertext that decrypts: %q %v", enc, err)
	}
	// No apiKey keeps it; "" clears it.
	r = e.do("PUT", "/ai-connections/"+id, map[string]any{"name": "Lab", "protocol": "claude"}, bearer(tok))
	if r.data()["hasKey"] != true {
		t.Fatalf("omitted key must be kept: %s", r.Raw)
	}
	r = e.do("PUT", "/ai-connections/"+id, map[string]any{"name": "Lab", "protocol": "claude", "apiKey": ""}, bearer(tok))
	if r.data()["hasKey"] != false {
		t.Fatalf("empty key must clear: %s", r.Raw)
	}
	var audit string
	must(t, e.pool.QueryRow(ctx, `SELECT coalesce(string_agg(coalesce(before::text, '') || after::text, ''), '') FROM audit_log WHERE action LIKE 'ai_connection.%'`).Scan(&audit))
	if audit == "" || strings.Contains(audit, secret) {
		t.Fatalf("audit must record the change without the key: %s", audit)
	}
	expect(t, e.do("POST", "/ai-connections", map[string]any{"name": "lab", "protocol": "claude"}, bearer(tok)), 409, "AI_CONNECTION_NAME_TAKEN")
	expect(t, e.do("POST", "/ai-connections", map[string]any{"name": "G", "protocol": "gemini"}, bearer(tok)), 400)
	expect(t, e.do("POST", "/ai-connections", map[string]any{"name": "F", "protocol": "openai", "baseUrl": "ftp://x"}, bearer(tok)), 400, "AI_PROVIDER_INVALID")

	// An OpenAI-compatible connection needs a model name; an unknown connection is refused.
	r = e.do("POST", "/ai-connections", map[string]any{"name": "Ollama", "protocol": "openai"}, bearer(tok))
	expect(t, r, 201)
	ollama := r.data()["id"].(string)
	expect(t, e.do("POST", "/ai-models", map[string]any{"connectionId": ollama, "priority": 1}, bearer(tok)), 400, "AI_PROVIDER_INVALID")
	expect(t, e.do("POST", "/ai-models", map[string]any{"connectionId": "01a27373-8262-77b0-b595-2ab1cf6e48f0", "model": "x", "priority": 1}, bearer(tok)), 400, "AI_PROVIDER_INVALID")
	expect(t, e.do("POST", "/ai-models", map[string]any{"connectionId": ollama, "model": "x", "priority": 0}, bearer(tok)), 400)
	r = e.do("POST", "/ai-models", map[string]any{"connectionId": ollama, "model": " qwen3 ", "priority": 2}, bearer(tok))
	expect(t, r, 201)
	if r.data()["model"] != "qwen3" || r.data()["task"] != "moments" || r.data()["enabled"] != true {
		t.Fatalf("model: %s", r.Raw)
	}
	// Deleting a connection removes its chain entries.
	expect(t, e.do("DELETE", "/ai-connections/"+ollama, nil, bearer(tok)), 204)
	if n := e.count(`SELECT count(*) FROM ai_model`); n != 0 {
		t.Fatalf("models left: %d", n)
	}
	expect(t, e.do("DELETE", "/ai-connections/"+ollama, nil, bearer(tok)), 404)

	e.seedUser("noai@x.io")
	ntok, _ := e.login("noai@x.io")
	expect(t, e.do("GET", "/ai-connections", nil, bearer(ntok)), 403)
	expect(t, e.do("GET", "/ai-models", nil, bearer(ntok)), 403)
}

// claimMoments works every job until a moments.suggest is claimed.
func (e *env) claimMoments(wk string) map[string]any {
	e.t.Helper()
	for i := 0; i < 50; i++ {
		j := e.claim(wk)
		if j == nil {
			e.t.Fatal("no moments job")
		}
		if j["kind"] == "moments.suggest" {
			return j
		}
		e.work(wk, j)
	}
	e.t.Fatal("no moments job")
	return nil
}

func chainModels(j map[string]any) string {
	var out []string
	for _, l := range j["params"].(map[string]any)["llms"].([]any) {
		out = append(out, l.(map[string]any)["model"].(string))
	}
	return strings.Join(out, ",")
}

func TestAIChainRoundRobinAndPing(t *testing.T) {
	needStorage(t)
	e := setup(t)
	e.seedUser("admin@x.io", all...)
	admin, _ := e.login("admin@x.io")
	uid, _ := e.seedUser("clipper@x.io", runsView, runsCreate)
	tok, _ := e.login("clipper@x.io")
	wk := e.newWorker(admin, "w1")
	src := e.readySource(uid)

	add := func(path string, body map[string]any) string {
		r := e.do("POST", path, body, bearer(admin))
		expect(t, r, 201)
		return r.data()["id"].(string)
	}
	claude := add("/ai-connections", map[string]any{"name": "Claude", "protocol": "claude", "apiKey": "sk-ant-key-1"})
	local := add("/ai-connections", map[string]any{"name": "Ollama", "protocol": "openai", "baseUrl": "http://gpu:11434/v1"})
	add("/ai-models", map[string]any{"connectionId": local, "model": "qwen3", "priority": 2})
	add("/ai-models", map[string]any{"connectionId": claude, "model": "opus", "priority": 1})
	add("/ai-models", map[string]any{"connectionId": claude, "model": "sonnet", "priority": 1})
	add("/ai-models", map[string]any{"connectionId": local, "model": "off", "priority": 1, "enabled": false})

	// Priority 1 first, its least recently used model leading; priority 2 last; disabled never.
	run1 := e.newRun(tok, src, "chain-0001")["id"].(string)
	mj := e.claimMoments(wk)
	if got := chainModels(mj); got != "opus,sonnet,qwen3" {
		t.Fatalf("first chain: %s", got)
	}
	if l := mj["params"].(map[string]any)["llms"].([]any)[0].(map[string]any); l["api_key"] != "sk-ant-key-1" || l["protocol"] != "claude" {
		t.Fatalf("chain entry: %v", l)
	}
	e.work(wk, mj)
	e.drive(wk)
	// The next run starts with the other priority-1 model (round robin).
	e.newRun(tok, src, "chain-0002")
	mj = e.claimMoments(wk)
	if got := chainModels(mj); got != "sonnet,opus,qwen3" {
		t.Fatalf("second chain: %s", got)
	}
	e.work(wk, mj)
	// The model that picked a moment is kept on the clip.
	if m := e.runStatus(tok, run1)["clips"].([]any)[0].(map[string]any)["model"]; m != "claude:claude-opus-5-5" {
		t.Fatalf("clip model: %v", m)
	}

	// A connection test runs on a worker and lands on the connection.
	e.drive(wk)
	r := e.do("POST", "/ai-connections/"+claude+"/test", nil, bearer(admin))
	expect(t, r, 200)
	if r.data()["test"].(map[string]any)["status"] != "PENDING" {
		t.Fatalf("test queued: %s", r.Raw)
	}
	pj := e.claim(wk)
	if pj["kind"] != "llm.ping" {
		t.Fatalf("ping job: %v", pj)
	}
	if l := pj["params"].(map[string]any)["llm"].(map[string]any); l["api_key"] != "sk-ant-key-1" || l["model"] != "opus" {
		t.Fatalf("ping params: %v", l)
	}
	e.work(wk, pj)
	r = e.do("GET", "/ai-connections", nil, bearer(admin))
	ts := r.Body["data"].([]any)[0].(map[string]any)["test"].(map[string]any)
	if ts["status"] != "OK" || ts["ms"] != float64(120) || ts["model"] != "claude-opus-5-5" {
		t.Fatalf("test result: %v", ts)
	}
	// A ping that fails for good marks the test failed.
	expect(t, e.do("POST", "/ai-connections/"+local+"/test", nil, bearer(admin)), 200)
	pj = e.claim(wk)
	expect(t, e.wdo("/jobs/"+pj["id"].(string)+"/fail", wk, map[string]any{"code": "E_INTERNAL", "message": "boom", "retryable": false}), 200)
	r = e.do("GET", "/ai-connections", nil, bearer(admin))
	if ts := r.Body["data"].([]any)[1].(map[string]any)["test"].(map[string]any); ts["status"] != "FAILED" || !strings.Contains(ts["error"].(string), "boom") {
		t.Fatalf("failed test: %v", ts)
	}

	// A rerun that keeps the moments gets no chain and does not move the rotation.
	before := e.count(`SELECT count(*) FROM ai_model WHERE last_used_at IS NOT NULL`)
	r = e.do("POST", "/runs/"+run1+"/rerun", map[string]any{"aspect": "1:1"}, bearer(tok),
		func(r *http.Request) { r.Header.Set("Idempotency-Key", "chain-rerun-1") })
	expect(t, r, 201)
	if mj := e.claim(wk); mj["kind"] != "moments.suggest" || mj["params"].(map[string]any)["llms"] != nil {
		t.Fatalf("rerun params: %v", mj["params"])
	}
	if e.count(`SELECT count(*) FROM ai_model WHERE last_used_at IS NOT NULL`) != before {
		t.Fatal("rerun moved the rotation")
	}
	// Only the two models that led a chain are marked used.
	if n := e.count(`SELECT count(*) FROM ai_model WHERE last_used_at IS NOT NULL`); n != 2 {
		t.Fatalf("used models: %d", n)
	}
}
