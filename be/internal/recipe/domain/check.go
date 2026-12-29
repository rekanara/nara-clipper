// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// PresetMaxMs is the longest clip each output preset allows. It mirrors
// engine/src/naraclipper/core/recipe/presets.py; keep the two in step.
var PresetMaxMs = map[string]int{
	"tiktok": 10 * 60_000, "shorts": 3 * 60_000, "reels": 3 * 60_000,
	"square": 10 * 60_000, "portrait": 10 * 60_000, "landscape": 60 * 60_000,
}

// Check applies the cross-field rules JSON Schema cannot express, the Go twin
// of engine invariants.py (PRD 5.5 invariants 1-2). Run it after Validate.
func Check(raw []byte) ([]FieldError, error) {
	var r ClipRecipe
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("recipe is not a recipe: %w", err)
	}
	var errs []FieldError
	add := func(path, msg string) { errs = append(errs, FieldError{Path: path, Message: msg}) }
	prev := -1
	for i, s := range r.Segments {
		if s.EndMs <= s.StartMs {
			add(fmt.Sprintf("/segments/%d", i), "end_ms must be greater than start_ms")
		}
		if int(s.EndMs) > r.Source.DurationMs {
			add(fmt.Sprintf("/segments/%d/end_ms", i), fmt.Sprintf("beyond the source duration (%d ms)", r.Source.DurationMs))
		}
		if int(s.StartMs) < prev {
			add(fmt.Sprintf("/segments/%d/start_ms", i), "segments must be in order and must not overlap")
		}
		prev = int(s.EndMs)
	}
	dur := DurationMs(r)
	total := dur + hookMs(r)
	if r.Hook != nil && total == dur {
		add("/hook", "the hook is not part of the clip")
	}
	span := func(path string, a int, b *int) {
		if b != nil && *b < a {
			add(path, "range ends before it starts")
		}
		if a > dur || (b != nil && *b > dur) {
			add(path, fmt.Sprintf("outside the clip (%d ms)", dur))
		}
	}
	at := 0
	for i, l := range r.Layout {
		to := int(l.ToMs)
		span(fmt.Sprintf("/layout/%d", i), int(l.FromMs), &to)
		if int(l.FromMs) < at {
			add(fmt.Sprintf("/layout/%d/from_ms", i), "layout spans must be in order and must not overlap")
		}
		at = to
		if l.Type == "screen_facecam" && l.Facecam == nil {
			add(fmt.Sprintf("/layout/%d", i), "screen_facecam needs a facecam box")
		}
		if l.Type == "stack" && (l.Top == nil || l.Bottom == nil) {
			add(fmt.Sprintf("/layout/%d", i), "stack needs a top and a bottom box")
		}
	}
	at = 0
	for i, w := range r.Captions.Words {
		t1 := int(w.T1Ms)
		span(fmt.Sprintf("/captions/words/%d", i), int(w.T0Ms), &t1)
		if int(w.T0Ms) < at {
			add(fmt.Sprintf("/captions/words/%d/t0_ms", i), "words must be in time order")
		}
		at = int(w.T0Ms)
	}
	for i, o := range r.Overlays {
		span(fmt.Sprintf("/overlays/%d", i), int(o.FromMs), o.ToMs)
	}
	if r.Audio != nil {
		for i, b := range r.Audio.Bleep {
			end := int(b.EndMs)
			span(fmt.Sprintf("/audio/bleep/%d", i), int(b.StartMs), &end)
		}
	}
	aspects := map[string]bool{}
	for i, o := range r.Outputs {
		if aspects[string(o.Aspect)] {
			add("/outputs", "each aspect may appear only once")
		}
		aspects[string(o.Aspect)] = true
		aw, ah := ratio(string(o.Aspect))
		if o.Width*ah != o.Height*aw {
			add(fmt.Sprintf("/outputs/%d", i), fmt.Sprintf("%dx%d is not %s", o.Width, o.Height, o.Aspect))
		}
		if limit, ok := PresetMaxMs[o.Preset]; !ok {
			add(fmt.Sprintf("/outputs/%d/preset", i), "unknown preset")
		} else if total > limit {
			add(fmt.Sprintf("/outputs/%d/preset", i), fmt.Sprintf("clip is %d ms, %s allows %d ms", total, o.Preset, limit))
		}
	}
	for aspect, cam := range r.Camera {
		if !aspects[aspect] {
			add("/camera/"+aspect, "camera path for an aspect that is not in outputs")
		}
		last := -1
		for i, k := range cam.Keyframes {
			if int(k.TMs) > dur || int(k.TMs) <= last {
				add(fmt.Sprintf("/camera/%s/keyframes/%d/t_ms", aspect, i), "keyframes must increase and stay inside the clip")
			}
			last = int(k.TMs)
		}
	}
	return errs, nil
}

// DurationMs is the clip length: the sum of its segments.
func DurationMs(r ClipRecipe) int {
	d := 0
	for _, s := range r.Segments {
		d += int(s.EndMs - s.StartMs)
	}
	return d
}

// hookMs is how long the hook plays before the clip: its range without what
// was cut from the clip (the Go twin of invariants.hook_parts).
func hookMs(r ClipRecipe) int {
	d := 0
	if r.Hook != nil {
		for _, s := range r.Segments {
			d += max(0, int(min(s.EndMs, r.Hook.EndMs)-max(s.StartMs, r.Hook.StartMs)))
		}
	}
	return d
}

func ratio(aspect string) (int, int) {
	a, b, _ := strings.Cut(aspect, ":")
	x, _ := strconv.Atoi(a)
	y, _ := strconv.Atoi(b)
	return x, y
}
