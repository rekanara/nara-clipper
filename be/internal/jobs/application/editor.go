// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// Clip editor (M11, decision D56): every save is a new recipe version of the
// clip and renders that clip again. A save whose segments changed first goes
// through recipe.refit, which computes camera, layout and words for the parts
// the previous version did not cover.

// EditorView is what the editor loads: the active recipe and signed URLs of
// the analysis files it previews from (720p proxy, word transcript, faces).
type EditorView struct {
	Clip          ClipView        `json:"clip"`
	RunID         string          `json:"runId"`
	Layout        string          `json:"layout"`
	Refit         bool            `json:"refit"`        // the active version still waits for recipe.refit
	RefitWorkers  bool            `json:"refitWorkers"` // an online worker can run recipe.refit (engine >= 1.3)
	ProxyURL      string          `json:"proxyUrl"`
	TranscriptURL string          `json:"transcriptUrl"`
	FacesURL      string          `json:"facesUrl"`
	SignalsURL    string          `json:"signalsUrl"` // sound level, to find pauses (D63)
	Recipe        json.RawMessage `json:"recipe"`
	// Draft is the autosaved edit on top of the active version; nil: none (D60).
	Draft            *domain.Draft `json:"draft"`
	DraftRev         int32         `json:"draftRev"`
	WatermarkWorkers bool          `json:"watermarkWorkers"` // an online worker draws watermarks (engine >= 1.5)
	HookWorkers      bool          `json:"hookWorkers"`      // an online worker plays opening hooks (engine >= 1.7)
}

// jobVersion is the recipe version a render or refit job works on; 1 for jobs
// queued before versions existed.
func jobVersion(j domain.Job) int32 {
	var p struct {
		Version int32 `json:"version"`
	}
	_ = json.Unmarshal(j.Params, &p)
	return max(p.Version, 1)
}

// renderDedup keeps version 1 on the key it always had.
func renderDedup(clipID string, v int32) string {
	if v <= 1 {
		return "c:" + clipID + ":render"
	}
	return fmt.Sprintf("c:%s:render:v%d", clipID, v)
}

// renderName versions output files so a newer render never overwrites the
// video the dashboard still shows; version 1 keeps the old names.
func renderName(name string, v int32) string {
	if v <= 1 {
		return name
	}
	return fmt.Sprintf("v%d-%s", v, name)
}

// needs is the engine ability a job waits for; empty: any worker will do.
func needs(j domain.Job) string {
	var p struct {
		Needs string `json:"needs"`
	}
	_ = json.Unmarshal(j.Params, &p)
	return p.Needs
}

// hookOf is the recipe's opening hook, nil without one.
func hookOf(recipe json.RawMessage) *segment {
	var r struct {
		Hook *segment `json:"hook"`
	}
	_ = json.Unmarshal(recipe, &r)
	return r.Hook
}

// clipParams are the params of a render or refit job; a recipe with a
// watermark or a hook waits for a worker that knows them.
func clipParams(c domain.Clip) map[string]any {
	p := map[string]any{"version": c.Version}
	if len(watermarkAssets(c.Recipe)) > 0 {
		p["needs"] = domain.CapWatermark
	}
	if hookOf(c.Recipe) != nil {
		p["needs"] = domain.CapHook
	}
	return p
}

func (s *Service) enqueueRender(ctx context.Context, c domain.Clip) error {
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindRender, RunID: &c.RunID, ClipID: &c.ID,
		Params: clipParams(c), DedupKey: renderDedup(c.ID, c.Version)})
	return err
}

func (s *Service) enqueueRefit(ctx context.Context, c domain.Clip) error {
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindRefit, RunID: &c.RunID, ClipID: &c.ID,
		Params: clipParams(c), DedupKey: fmt.Sprintf("c:%s:refit:v%d", c.ID, c.Version)})
	return err
}

// ownClip loads a clip of a run the caller owns.
func (s *Service) ownClip(ctx context.Context, runID, clipID string) (domain.Clip, domain.Run, error) {
	run, err := s.ownRun(ctx, runID)
	if err != nil {
		return domain.Clip{}, run, err
	}
	clip, err := s.Repo.Clip(ctx, clipID)
	if errors.Is(err, kernel.ErrNotFound) || (err == nil && clip.RunID != run.ID) {
		return clip, run, domain.ErrClipNotFound
	}
	return clip, run, err
}

func (s *Service) Editor(ctx context.Context, runID, clipID string) (EditorView, error) {
	clip, run, err := s.ownClip(ctx, runID, clipID)
	if err != nil {
		return EditorView{}, err
	}
	if run.AnalysisID == nil || s.Store == nil {
		return EditorView{}, domain.ErrClipNotEditable
	}
	v, err := s.Repo.ClipVersion(ctx, clip.ID, clip.Version)
	if err != nil {
		return EditorView{}, err
	}
	views, err := s.clipViews(ctx, []domain.Clip{clip})
	if err != nil {
		return EditorView{}, err
	}
	t := kernel.TenantFrom(ctx)
	out := EditorView{Clip: views[0], RunID: run.ID, Layout: run.Settings.Layout, Refit: v.Refit, Recipe: clip.Recipe, DraftRev: clip.DraftRev}
	if out.Draft, err = draftOf(clip); err != nil {
		return EditorView{}, err
	}
	for kind, dst := range map[string]*bool{domain.KindRefit: &out.RefitWorkers, domain.CapWatermark: &out.WatermarkWorkers, domain.CapHook: &out.HookWorkers} {
		n, err := s.Repo.WorkersWith(ctx, kind)
		if err != nil {
			return EditorView{}, err
		}
		*dst = n > 0
	}
	for name, dst := range map[string]*string{"proxy.mp4": &out.ProxyURL, "transcript.json": &out.TranscriptURL, "faces.json": &out.FacesURL, "signals.json": &out.SignalsURL} {
		if *dst, err = s.Store.GetURL(ctx, analysisKey(t, *run.AnalysisID, name), "", downloadTTL); err != nil {
			return out, err
		}
	}
	return out, nil
}

func editable(run domain.Run) bool {
	switch run.Status {
	case domain.RunRendering, domain.RunDone, domain.RunDoneWarnings, domain.RunFailed:
		return run.AnalysisID != nil
	}
	return false
}

// editedRecipe checks a recipe from the editor and marks it as the user's.
// The source and the outputs cannot change: a new aspect is a rerun.
func (s *Service) editedRecipe(ctx context.Context, raw, current json.RawMessage) (json.RawMessage, bool, error) {
	if err := s.ValidateRecipe(raw); err != nil {
		return nil, false, domain.ErrRecipeInvalid.WithDetail(err.Error())
	}
	var r, cur map[string]json.RawMessage
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, false, domain.ErrRecipeInvalid.WithDetail(err.Error())
	}
	_ = json.Unmarshal(current, &cur)
	for _, k := range []string{"source", "outputs"} {
		if !sameJSON(r[k], cur[k]) {
			return nil, false, domain.ErrRecipeInvalid.WithDetail("/" + k + ": cannot change in the editor")
		}
	}
	var overlays []struct {
		Type  string `json:"type"`
		Asset string `json:"asset"`
	}
	_ = json.Unmarshal(r["overlays"], &overlays)
	for i, o := range overlays {
		switch o.Type { // what the engine draws (plan M11 A2b, D60)
		case "title":
		case "watermark":
			if _, err := s.Repo.Watermark(ctx, o.Asset); errors.Is(err, kernel.ErrNotFound) {
				return nil, false, domain.ErrWatermarkNotFound
			} else if err != nil {
				return nil, false, err
			}
		default:
			return nil, false, domain.ErrRecipeInvalid.WithDetail(fmt.Sprintf("/overlays/%d/type: only title and watermark are supported", i))
		}
	}
	var prov map[string]any
	_ = json.Unmarshal(r["provenance"], &prov)
	prov["created_by"] = "user"
	r["provenance"], _ = json.Marshal(prov)
	out, err := json.Marshal(r)
	return out, !sameJSON(r["segments"], cur["segments"]), err
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return bytes.Equal(ja, jb)
}

// recipeMeta is what the clip row repeats of a recipe; dur is the clip length
// (the hook and the segments without the gaps), shown until the render reports its own.
func recipeMeta(raw json.RawMessage) (title string, start, end int64, dur *int64) {
	var r struct {
		Meta struct {
			Title string `json:"title"`
		} `json:"meta"`
		Segments []segment `json:"segments"`
	}
	_ = json.Unmarshal(raw, &r)
	if n := len(r.Segments); n > 0 {
		start, end = r.Segments[0].Start, r.Segments[n-1].End
		var d int64
		hook := hookOf(raw)
		for _, g := range r.Segments {
			d += g.End - g.Start
			if hook != nil { // plays once more at the start
				d += max(min(g.End, hook.End)-max(g.Start, hook.Start), 0)
			}
		}
		dur = &d
	}
	return r.Meta.Title, start, end, dur
}

// edit runs fn on a clip the caller may edit, both rows locked. version is the
// version the editor started from; anything newer is a conflict.
func (s *Service) edit(ctx context.Context, runID, clipID string, version int32, fn func(ctx context.Context, run domain.Run, clip domain.Clip, active domain.ClipVersion) error) error {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return err
	}
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		run, err := s.Repo.LockRun(ctx, runID)
		if err != nil {
			return err
		}
		if !editable(run) {
			return domain.ErrClipNotEditable
		}
		clip, err := s.Repo.LockClip(ctx, clipID)
		if err != nil {
			return err
		}
		if clip.Version != version {
			return domain.ErrClipVersion.WithDetail(fmt.Sprintf("latest version is %d", clip.Version))
		}
		active, err := s.Repo.ClipVersion(ctx, clip.ID, clip.Version)
		if err != nil {
			return err
		}
		return fn(ctx, run, clip, active)
	})
}

// saveVersion stores a recipe as the clip's next version and renders it, after
// recipe.refit when it has parts its base did not cover. The draft is spent.
func (s *Service) saveVersion(ctx context.Context, run domain.Run, clip domain.Clip, active domain.ClipVersion, recipe json.RawMessage, refit bool, base json.RawMessage) (domain.Clip, error) {
	if active.Refit { // the active recipe never got its new parts, so this one lacks them too
		refit, base = true, active.Base
	}
	by := kernel.PrincipalFrom(ctx).ID
	clip.Version++
	if err := s.Repo.InsertClipVersion(ctx, clip.ID, domain.ClipVersion{Version: clip.Version, Recipe: recipe, Refit: refit, CreatedBy: &by, Base: base}); err != nil {
		return clip, err
	}
	if err := s.Repo.CancelClipJobs(ctx, clip.ID); err != nil { // the older version's render is not wanted any more
		return clip, err
	}
	clip.Recipe, clip.Status, clip.Warnings, clip.Error = recipe, domain.ClipPending, []domain.Warning{}, nil
	clip.Title, clip.StartMs, clip.EndMs, clip.DurationMs = recipeMeta(recipe)
	if err := s.Repo.SetClipRecipe(ctx, clip); err != nil {
		return clip, err
	}
	clip.Draft, clip.DraftRev = nil, 0
	if err := s.Repo.SetClipDraft(ctx, clip.ID, nil, 0); err != nil {
		return clip, err
	}
	enqueue := s.enqueueRender
	if refit {
		enqueue = s.enqueueRefit
	}
	if err := enqueue(ctx, clip); err != nil {
		return clip, err
	}
	if run.Status != domain.RunRendering {
		run.Status, run.Error, run.FinishedAt = domain.RunRendering, nil, nil
		if err := s.Repo.UpdateRun(ctx, run); err != nil {
			return clip, err
		}
	}
	return clip, nil
}

// SaveRecipe stores an edited recipe as the clip's next version and renders it
// (after recipe.refit when the segments changed).
func (s *Service) SaveRecipe(ctx context.Context, runID, clipID string, version int32, raw json.RawMessage) (ClipView, error) {
	var out domain.Clip
	err := s.edit(ctx, runID, clipID, version, func(ctx context.Context, run domain.Run, clip domain.Clip, active domain.ClipVersion) error {
		recipe, moved, err := s.editedRecipe(ctx, raw, clip.Recipe)
		if err != nil {
			return err
		}
		out, err = s.saveVersion(ctx, run, clip, active, recipe, moved, nil)
		return err
	})
	if err != nil {
		return ClipView{}, err
	}
	s.auditEdit(ctx, runID, out)
	return ClipView{Clip: out}, nil
}

func (s *Service) auditEdit(ctx context.Context, runID string, c domain.Clip) {
	s.Audit.Record(ctx, "run_clip.edit", "run_clip", c.ID, map[string]any{"version": c.Version - 1}, map[string]any{"version": c.Version, "runId": runID})
}

// RestoreVersion saves an older version's recipe again as the newest version.
func (s *Service) RestoreVersion(ctx context.Context, runID, clipID string, current, version int32) (ClipView, error) {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return ClipView{}, err
	}
	v, err := s.Repo.ClipVersion(ctx, clipID, version)
	if errors.Is(err, kernel.ErrNotFound) {
		return ClipView{}, domain.ErrClipVersionMissing
	} else if err != nil {
		return ClipView{}, err
	}
	if v.Refit {
		return ClipView{}, domain.ErrClipVersionMissing.WithDetail("that version was never finished")
	}
	return s.SaveRecipe(ctx, runID, clipID, current, v.Recipe)
}

func (s *Service) ClipVersions(ctx context.Context, runID, clipID string) ([]domain.ClipVersion, error) {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return nil, err
	}
	return s.Repo.ClipVersions(ctx, clipID)
}

func (s *Service) ClipVersion(ctx context.Context, runID, clipID string, version int32) (domain.ClipVersion, error) {
	if _, _, err := s.ownClip(ctx, runID, clipID); err != nil {
		return domain.ClipVersion{}, err
	}
	v, err := s.Repo.ClipVersion(ctx, clipID, version)
	if errors.Is(err, kernel.ErrNotFound) {
		return v, domain.ErrClipVersionMissing
	}
	return v, err
}

// refitPayload hands the worker the saved recipe, the newest finished version
// before it (what the editor's kept parts came from) and the analysis files
// build() reads.
func (s *Service) refitPayload(ctx context.Context, j domain.Job, c *Claimed, analysis func(names ...string) (domain.Analysis, error)) error {
	clip, err := s.Repo.Clip(ctx, *j.ClipID)
	if err != nil {
		return err
	}
	if jobVersion(j) != clip.Version {
		return errStale
	}
	v, err := s.Repo.ClipVersion(ctx, clip.ID, clip.Version)
	if err != nil {
		return err
	}
	base := json.RawMessage(nil)
	if v.Base != nil { // the engine reads only the segments of base
		base, _ = json.Marshal(map[string]json.RawMessage{"segments": v.Base})
	} else {
		b, err := s.Repo.BaseVersion(ctx, clip.ID, clip.Version)
		if err != nil {
			return err
		}
		base = b.Recipe
	}
	run, err := s.Repo.Run(ctx, clip.RunID)
	if err != nil {
		return err
	}
	if _, err := analysis("media.json", "transcript.json", "faces.json", "scenes.json", "work.mp4"); err != nil {
		return err
	}
	c.Params = map[string]any{"version": clip.Version, "recipe": v.Recipe, "base": base, "layout": run.Settings.Layout}
	return nil
}

var errStale = errors.New("stale: the clip was saved again")

type refitResult struct {
	Recipe   json.RawMessage  `json:"recipe"`
	Warnings []domain.Warning `json:"warnings"`
}

// refitted stores the finished recipe on its version and renders it; a result
// for a version that is no longer the clip's is dropped.
func (s *Service) refitted(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	var r refitResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	clip, err := s.Repo.LockClip(ctx, *j.ClipID)
	if err != nil || jobVersion(j) != clip.Version {
		return err
	}
	if err := s.ValidateRecipe(r.Recipe); err != nil {
		msg := "RECIPE_INVALID: " + err.Error()
		clip.Status, clip.Error = domain.ClipFailed, &msg
		if err := s.Repo.UpdateClip(ctx, clip); err != nil {
			return err
		}
		return s.finishIfDone(ctx, clip.RunID)
	}
	if err := s.Repo.SetClipVersionRecipe(ctx, clip.ID, clip.Version, r.Recipe); err != nil {
		return err
	}
	clip.Recipe, clip.Warnings = r.Recipe, append(clip.Warnings, r.Warnings...)
	clip.Title, clip.StartMs, clip.EndMs, clip.DurationMs = recipeMeta(r.Recipe)
	if err := s.Repo.SetClipRecipe(ctx, clip); err != nil {
		return err
	}
	return s.enqueueRender(ctx, clip)
}

// removeKeys deletes files nothing points at any more; a failure leaves an
// orphan for the M7 orphan sweep.
func (s *Service) removeKeys(ctx context.Context, keys ...string) {
	for _, k := range keys {
		if s.Store != nil {
			if err := s.Store.Remove(ctx, k); err != nil {
				slog.WarnContext(ctx, "render file removal failed", "key", k, "err", err)
			}
		}
	}
}
