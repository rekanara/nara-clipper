// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// Texts to post clips with (M14, decision D62): one llm.write job for the new
// clips of a run, and one per clip when the user asks for another version.
// They never hold up or fail the run.

type textParams struct {
	Clips []string `json:"clips"`
}

func textClips(j domain.Job) []string {
	var p textParams
	_ = json.Unmarshal(j.Params, &p)
	return p.Clips
}

// speech is what is said in a clip, corrections from the editor included.
func speech(recipe json.RawMessage) (words, language string) {
	var r struct {
		Captions struct {
			Words []struct {
				Text string `json:"text"`
			} `json:"words"`
		} `json:"captions"`
		Meta struct {
			Language string `json:"language"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(recipe, &r)
	parts := make([]string, len(r.Captions.Words))
	for i, w := range r.Captions.Words {
		parts[i] = w.Text
	}
	return strings.TrimSpace(strings.Join(parts, " ")), r.Meta.Language
}

// current is the recipe the user sees: the draft, else the active version.
func current(c domain.Clip) (json.RawMessage, error) {
	d, err := draftOf(c)
	if err != nil || d == nil {
		return c.Recipe, err
	}
	return d.Recipe, nil
}

// autoAI is true when runs use the workspace's AI model without being asked.
func (s *Service) autoAI(ctx context.Context) (bool, error) {
	if s.HasLLM == nil || !s.Limits(ctx).LLMMoments {
		return false, nil
	}
	return s.HasLLM(ctx)
}

func (s *Service) enqueueTexts(ctx context.Context, runID string, ids []string, priority int32) error {
	if err := s.Repo.PendClipTexts(ctx, runID, ids); err != nil {
		return err
	}
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindWrite, RunID: &runID, Params: textParams{Clips: ids}, Priority: priority})
	return err
}

// writeNewTexts queues the texts of a run's new clips when a model is connected.
func (s *Service) writeNewTexts(ctx context.Context, runID string, clips []domain.Clip) error {
	var ids []string
	for _, c := range clips {
		if words, _ := speech(c.Recipe); words != "" {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if ai, err := s.autoAI(ctx); err != nil || !ai {
		return err
	}
	return s.enqueueTexts(ctx, runID, ids, 1) // seconds of work, so before the renders
}

// WriteText asks for a new version of one clip's text.
func (s *Service) WriteText(ctx context.Context, runID, clipID string) (ClipView, error) {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return ClipView{}, err
	}
	var out domain.Clip
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		clip, err := s.Repo.LockClip(ctx, clipID)
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrClipNotFound
		} else if err != nil {
			return err
		}
		if clip.TextStatus == domain.TextPending {
			return domain.ErrClipTextPending
		}
		recipe, err := current(clip)
		if err != nil {
			return err
		}
		if words, _ := speech(recipe); words == "" {
			return domain.ErrClipNoSpeech
		}
		if ok, err := s.HasLLM(ctx); err != nil {
			return err
		} else if !ok {
			return domain.ErrAINotConnected
		}
		if err := s.enqueueTexts(ctx, runID, []string{clipID}, 10); err != nil { // someone is waiting for it
			return err
		}
		out, err = s.Repo.Clip(ctx, clipID)
		return err
	})
	if err != nil {
		return ClipView{}, err
	}
	s.Audit.Record(ctx, "run_clip.text", "run_clip", clipID, nil, map[string]any{"runId": runID})
	views, err := s.clipViews(ctx, []domain.Clip{out})
	if err != nil {
		return ClipView{}, err
	}
	return views[0], nil
}

// textPayload hands the worker what is said in the clips and the model chain.
func (s *Service) textPayload(ctx context.Context, j domain.Job, c *Claimed) error {
	ids := textClips(j)
	run, err := s.Repo.Run(ctx, *j.RunID)
	if err != nil {
		return err
	}
	src, err := s.Repo.Source(ctx, run.SourceID)
	if err != nil {
		return err
	}
	clips, err := s.Repo.Clips(ctx, run.ID)
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, cl := range clips {
		recipe, err := current(cl)
		if err != nil {
			return err
		}
		words, lang := speech(recipe)
		if words == "" || !slices.Contains(ids, cl.ID) {
			continue
		}
		avoid := []string{}
		if cl.Text != nil {
			avoid = cl.Text.Titles
		}
		out = append(out, map[string]any{"id": cl.ID, "words": words, "language": lang, "avoid": avoid})
	}
	if len(out) == 0 {
		return errors.New("no clip left to write for")
	}
	llms, err := s.LLM(ctx)
	if err != nil {
		return err
	}
	c.Params = map[string]any{"clips": out, "video": src.Filename, "llms": llms}
	return nil
}

type textResult struct {
	Clips []struct {
		ID string `json:"id"`
		domain.ClipText
	} `json:"clips"`
}

// texted stores the texts; a clip deleted meanwhile matches no row, one the
// model left out is failed so it can be asked for again.
func (s *Service) texted(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	var r textResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	ids := textClips(j)
	for _, c := range r.Clips {
		if !slices.Contains(ids, c.ID) {
			return domain.ErrJobOutput.WithDetail("clip " + c.ID + " was not asked for")
		}
		if err := c.Check(); err != nil {
			return err
		}
		if c.Hashtags == nil {
			c.Hashtags = []string{}
		}
		if err := s.Repo.SetClipText(ctx, *j.RunID, c.ID, c.ClipText); err != nil {
			return err
		}
	}
	return s.Repo.FailClipTexts(ctx, *j.RunID, ids, "E_LLM_INVALID: the model wrote nothing for this clip")
}
