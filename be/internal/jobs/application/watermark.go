// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// Watermarks (M13, decision D60): an uploaded image drawn on the whole clip,
// a recipe overlay whose asset is the image's id. The install's default goes
// on every new clip; the editor and the run page change it per clip.

func watermarkKey(tenant, id, ext string) string {
	return "watermarks/private/" + tenant + "/" + id + "." + ext
}

// UploadWatermark stores an image; the same bytes give the stored one back.
func (s *Service) UploadWatermark(ctx context.Context, name string, body []byte, mime, ext string) (domain.WatermarkImage, error) {
	if s.Store == nil {
		return domain.WatermarkImage{}, kernel.ErrStorageUnavailable
	}
	sum := sha256.Sum256(body)
	id := kernel.NewID()
	w := domain.WatermarkImage{ID: id, Name: name, SHA256: hex.EncodeToString(sum[:]), Key: watermarkKey(kernel.TenantFrom(ctx), id, ext), SizeBytes: int64(len(body))}
	if err := s.Store.Put(ctx, w.Key, body, mime); err != nil {
		return w, err
	}
	out, err := s.Repo.InsertWatermark(ctx, w, kernel.PrincipalFrom(ctx).ID)
	if err != nil || out.Key != w.Key {
		s.removeKeys(ctx, w.Key)
	}
	if err != nil {
		return w, err
	}
	s.Audit.Record(ctx, "watermark.upload", "watermark", out.ID, nil, map[string]any{"name": out.Name})
	out.URL, err = s.Store.GetURL(ctx, out.Key, "", downloadTTL)
	return out, err
}

func (s *Service) Watermarks(ctx context.Context) ([]domain.WatermarkImage, error) {
	rows, err := s.Repo.Watermarks(ctx)
	if err != nil || s.Store == nil {
		return rows, err
	}
	for i := range rows {
		if rows[i].URL, err = s.Store.GetURL(ctx, rows[i].Key, "", downloadTTL); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// watermarkAssets lists the images a recipe draws.
func watermarkAssets(recipe json.RawMessage) []string {
	var r struct {
		Overlays []struct {
			Type  string `json:"type"`
			Asset string `json:"asset"`
		} `json:"overlays"`
	}
	_ = json.Unmarshal(recipe, &r)
	var out []string
	for _, o := range r.Overlays {
		if o.Type == "watermark" {
			out = append(out, o.Asset)
		}
	}
	return out
}

// withWatermark puts w on a recipe in place of any watermark it has; nil
// takes it off.
func withWatermark(recipe json.RawMessage, w *domain.Watermark) (json.RawMessage, error) {
	var r map[string]json.RawMessage
	if err := json.Unmarshal(recipe, &r); err != nil {
		return nil, err
	}
	var overlays []map[string]any
	_ = json.Unmarshal(r["overlays"], &overlays)
	kept := []map[string]any{}
	for _, o := range overlays {
		if o["type"] != "watermark" {
			kept = append(kept, o)
		}
	}
	if w != nil {
		kept = append(kept, map[string]any{"type": "watermark", "asset": w.Asset, "anchor": w.Anchor, "width": w.Width, "opacity": w.Opacity,
			"from_ms": 0, "to_ms": nil})
	}
	var err error
	if r["overlays"], err = json.Marshal(kept); err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

// defaultWatermark is the one a run's new clips get. Without a worker that
// draws it the clips would wait forever, so they are made without it.
func (s *Service) defaultWatermark(ctx context.Context, run *domain.Run) (*domain.Watermark, error) {
	w := run.Settings.Watermark
	if w == nil {
		return nil, nil
	}
	why := ""
	if _, err := s.Repo.Watermark(ctx, w.Asset); errors.Is(err, kernel.ErrNotFound) {
		why = "the watermark image no longer exists"
	} else if err != nil {
		return nil, err
	} else if n, err := s.Repo.WorkersWith(ctx, domain.CapWatermark); err != nil {
		return nil, err
	} else if n == 0 {
		why = "no online worker draws watermarks; update the worker to engine 1.5"
	}
	if why != "" {
		run.Warnings = append(run.Warnings, domain.Warning{Code: "W_WATERMARK_SKIPPED", Message: why})
		return nil, nil
	}
	return w, nil
}

// SetWatermark puts one watermark on (nil: off) several clips of a run, as
// drafts to render.
func (s *Service) SetWatermark(ctx context.Context, runID string, clipIDs []string, w *domain.Watermark) error {
	for _, id := range clipIDs {
		if _, _, err := s.ownClip(ctx, runID, id); err != nil {
			return err
		}
	}
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		run, err := s.Repo.LockRun(ctx, runID)
		if err != nil {
			return err
		}
		if !editable(run) {
			return domain.ErrClipNotEditable
		}
		for _, id := range clipIDs {
			clip, err := s.Repo.LockClip(ctx, id)
			if err != nil {
				return err
			}
			active, err := s.Repo.ClipVersion(ctx, clip.ID, clip.Version)
			if err != nil {
				return err
			}
			if err := draftable(clip, active); err != nil {
				return err
			}
			d, err := draftOf(clip)
			if err != nil {
				return err
			}
			if d == nil {
				d = &domain.Draft{Recipe: clip.Recipe, Base: clip.Recipe}
			}
			for _, raw := range []*json.RawMessage{&d.Recipe, &d.Base} {
				if *raw, err = withWatermark(*raw, w); err != nil {
					return err
				}
				if *raw, _, err = s.editedRecipe(ctx, *raw, clip.Recipe); err != nil {
					return err
				}
			}
			if _, err := s.storeDraft(ctx, clip, *d); err != nil {
				return err
			}
		}
		return nil
	})
}
