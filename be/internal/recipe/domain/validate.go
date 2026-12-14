// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain holds the clip recipe contract. Types in generated.go and
// v1.schema.json are copies made by `make schema` from schema/recipe/; do not edit them.
package domain

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"sort"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed v1.schema.json
var schemaV1 []byte

const schemaURL = "https://github.com/rekanara/nara-clipper/schema/recipe/v1.schema.json"

var compiledV1 = mustCompile()

func mustCompile() *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaV1))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURL, doc); err != nil {
		panic(err)
	}
	return c.MustCompile(schemaURL)
}

// FieldError is one schema violation. Path is a JSON pointer ("" = root).
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Validate checks raw recipe JSON against the schema version it declares.
// A nil result means the recipe is valid.
func Validate(raw []byte) ([]FieldError, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("recipe is not JSON: %w", err)
	}
	if m, ok := doc.(map[string]any); !ok || fmt.Sprint(m["schema_version"]) != "1" {
		return []FieldError{{Path: "/schema_version", Message: "unsupported schema_version, supported: 1"}}, nil
	}
	var verr *jsonschema.ValidationError
	if err := compiledV1.Validate(doc); errors.As(err, &verr) {
		return flatten(verr), nil
	} else if err != nil {
		return nil, err
	}
	return nil, nil
}

var printer = message.NewPrinter(language.English)

// flatten keeps only leaf errors: the innermost, most specific failures.
func flatten(verr *jsonschema.ValidationError) []FieldError {
	var out []FieldError
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			path := ""
			for _, p := range e.InstanceLocation {
				path += "/" + p
			}
			out = append(out, FieldError{Path: path, Message: e.ErrorKind.LocalizedString(printer)})
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(verr)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
