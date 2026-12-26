// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"encoding/json"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
)

// Drafts (M13, decision D60): the editor autosaves here. A draft changes
// nothing about the active version or its video until it is rendered.

func draftOf(c domain.Clip) (*domain.Draft, error) {
	if len(c.Draft) == 0 {
		return nil, nil
	}
	var d domain.Draft
	return &d, json.Unmarshal(c.Draft, &d)
}

type segment struct {
	Start int64 `json:"start_ms"`
	End   int64 `json:"end_ms"`
}

func segments(recipe json.RawMessage) (raw json.RawMessage, segs []segment) {
	var r struct {
		Segments json.RawMessage `json:"segments"`
	}
	_ = json.Unmarshal(recipe, &r)
	_ = json.Unmarshal(r.Segments, &segs)
	return r.Segments, segs
}

// covered is true when every part of segs lies in base (both in time order).
func covered(segs, base []segment) bool {
	for _, g := range segs {
		at := g.Start
		for _, b := range base {
			if b.Start <= at && at < b.End {
				at = b.End
			}
		}
		if at < g.End {
			return false
		}
	}
	return true
}

// sameRecipe compares two recipes, whoever made them.
func sameRecipe(a, b json.RawMessage) bool {
	var x, y map[string]json.RawMessage
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	delete(x, "provenance")
	delete(y, "provenance")
	x1, _ := json.Marshal(x)
	y1, _ := json.Marshal(y)
	return sameJSON(x1, y1)
}

// draftable refuses a draft while recipe.refit is filling the active recipe:
// a draft made of the unfinished one would lack the new parts.
func draftable(c domain.Clip, active domain.ClipVersion) error {
	if active.Refit && c.Status != domain.ClipFailed {
		return domain.ErrClipBusy
	}
	return nil
}

// storeDraft keeps the draft, or clears it when it changes nothing.
func (s *Service) storeDraft(ctx context.Context, clip domain.Clip, d domain.Draft) (DraftSaved, error) {
	out := DraftSaved{Rev: clip.DraftRev + 1, HasDraft: !sameRecipe(d.Recipe, clip.Recipe)}
	var raw json.RawMessage
	if out.HasDraft {
		var err error
		if raw, err = json.Marshal(d); err != nil {
			return out, err
		}
	}
	return out, s.Repo.SetClipDraft(ctx, clip.ID, raw, out.Rev)
}

// DraftSaved answers an autosave.
type DraftSaved struct {
	Rev      int32 `json:"rev"`      // to send with the next one
	HasDraft bool  `json:"hasDraft"` // false: the edits were undone, nothing to render
}

// SaveDraft stores the editor's state. rev is the draft the editor last saw:
// another tab's autosave is a conflict, like a newer version.
func (s *Service) SaveDraft(ctx context.Context, runID, clipID string, version, rev int32, d domain.Draft) (DraftSaved, error) {
	var out DraftSaved
	err := s.edit(ctx, runID, clipID, version, func(ctx context.Context, _ domain.Run, clip domain.Clip, active domain.ClipVersion) error {
		if clip.DraftRev != rev {
			return domain.ErrClipVersion.WithDetail("changed in another window")
		}
		if err := draftable(clip, active); err != nil {
			return err
		}
		for _, raw := range []*json.RawMessage{&d.Recipe, &d.Base} {
			r, _, err := s.editedRecipe(ctx, *raw, clip.Recipe)
			if err != nil {
				return err
			}
			*raw = r
		}
		var err error
		out, err = s.storeDraft(ctx, clip, d)
		return err
	})
	return out, err
}

// RenderDraft turns the clip's draft into its next version and renders it.
func (s *Service) RenderDraft(ctx context.Context, runID, clipID string, version int32) (ClipView, error) {
	var out domain.Clip
	err := s.edit(ctx, runID, clipID, version, func(ctx context.Context, run domain.Run, clip domain.Clip, active domain.ClipVersion) error {
		d, err := draftOf(clip)
		if err != nil {
			return err
		}
		if d == nil {
			return domain.ErrClipNoDraft
		}
		if err := draftable(clip, active); err != nil {
			return err
		}
		recipe, _, err := s.editedRecipe(ctx, d.Recipe, clip.Recipe)
		if err != nil {
			return err
		}
		base, had := segments(d.Base)
		_, segs := segments(recipe)
		out, err = s.saveVersion(ctx, run, clip, active, recipe, !covered(segs, had), base)
		return err
	})
	if err != nil {
		return ClipView{}, err
	}
	s.auditEdit(ctx, runID, out)
	return ClipView{Clip: out}, nil
}

// DeleteClip removes one clip of a run with its video.
func (s *Service) DeleteClip(ctx context.Context, runID, clipID string) error {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return err
	}
	var clip domain.Clip
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.Repo.LockRun(ctx, runID); err != nil {
			return err
		}
		var err error
		if clip, err = s.Repo.LockClip(ctx, clipID); err != nil {
			return err
		}
		n, err := s.Repo.ActiveJobs(ctx, &runID, nil) // renders, or a ZIP reading this file
		if err != nil {
			return err
		}
		if n > 0 || clip.Status == domain.ClipPending || clip.Status == domain.ClipRendering {
			return domain.ErrClipBusy
		}
		return s.Repo.DeleteClip(ctx, clipID)
	})
	if err != nil {
		return err
	}
	for _, k := range []*string{clip.VideoKey, clip.SrtKey} {
		if k != nil {
			s.removeKeys(ctx, *k)
		}
	}
	s.Audit.Record(ctx, "run_clip.delete", "run_clip", clipID, map[string]any{"runId": runID, "title": clip.Title}, nil)
	return nil
}
