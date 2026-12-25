// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func prd(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "schema", "recipe", "examples", "valid", "prd-5.2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func TestCheckPassesValidExamples(t *testing.T) {
	for _, f := range examples(t, "valid") {
		raw, _ := os.ReadFile(f)
		if errs, err := Check(raw); err != nil || len(errs) > 0 {
			t.Errorf("%s: %v %v", f, errs, err)
		}
	}
}

// The same rules as engine invariants.py, pointing at the field.
func TestCheckPointsAtField(t *testing.T) {
	cases := []struct {
		path   string
		mutate func(m map[string]any)
	}{
		{"/segments/1/start_ms", func(m map[string]any) {
			m["segments"] = []any{map[string]any{"start_ms": 754200, "end_ms": 768900}, map[string]any{"start_ms": 760000, "end_ms": 789000}}
		}},
		{"/segments/0/end_ms", func(m map[string]any) {
			m["segments"] = []any{map[string]any{"start_ms": 0, "end_ms": 9_999_999}}
		}},
		{"/captions/words/1/t0_ms", func(m map[string]any) {
			w := m["captions"].(map[string]any)["words"].([]any)
			w[1].(map[string]any)["t0_ms"] = 0
			w[0].(map[string]any)["t0_ms"] = 100
		}},
		{"/overlays/1", func(m map[string]any) {
			m["overlays"].([]any)[1].(map[string]any)["to_ms"] = 99_000_000
		}},
		{"/outputs/0/preset", func(m map[string]any) {
			m["segments"] = []any{map[string]any{"start_ms": 0, "end_ms": 4 * 60_000}}
			m["outputs"].([]any)[0].(map[string]any)["preset"] = "shorts"
			m["layout"], m["captions"].(map[string]any)["words"], m["overlays"], m["camera"] = []any{}, []any{}, []any{}, map[string]any{}
		}},
	}
	for _, c := range cases {
		m := prd(t)
		c.mutate(m)
		raw, _ := json.Marshal(m)
		errs, err := Check(raw)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range errs {
			found = found || strings.HasPrefix(e.Path, c.path)
		}
		if !found {
			t.Errorf("%s: got %v", c.path, errs)
		}
	}
}
