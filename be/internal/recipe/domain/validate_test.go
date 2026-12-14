// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func examples(t *testing.T, kind string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "schema", "recipe", "examples", kind, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no %s examples: %v", kind, err)
	}
	return files
}

func TestValidExamplesPass(t *testing.T) {
	for _, f := range examples(t, "valid") {
		raw, _ := os.ReadFile(f)
		errs, err := Validate(raw)
		if err != nil || errs != nil {
			t.Errorf("%s: want valid, got %v %v", f, errs, err)
		}
		var r ClipRecipe
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Errorf("%s: unmarshal into ClipRecipe: %v", f, err)
		}
	}
}

func TestInvalidExamplesFail(t *testing.T) {
	for _, f := range examples(t, "invalid") {
		raw, _ := os.ReadFile(f)
		errs, err := Validate(raw)
		if err != nil || len(errs) == 0 {
			t.Errorf("%s: want field errors, got %v %v", f, errs, err)
		}
	}
}

func TestErrorPointsAtField(t *testing.T) {
	raw, _ := os.ReadFile(filepath.Join("..", "..", "..", "..", "schema", "recipe", "examples", "invalid", "negative-ms.json"))
	errs, _ := Validate(raw)
	if len(errs) != 1 || errs[0].Path != "/segments/0/start_ms" {
		t.Fatalf("got %+v", errs)
	}
}
