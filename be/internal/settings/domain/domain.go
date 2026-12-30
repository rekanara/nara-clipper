// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain is the single app settings document.
package domain

import (
	"context"
	"strings"
)

// Settings mirrors AppSettingsSchema in fe/packages/contracts.
type Settings struct {
	AppName                  string   `json:"appName" validate:"required,min=1,max=100"`
	Tagline                  *string  `json:"tagline" validate:"omitempty,max=150"`
	Description              *string  `json:"description" validate:"omitempty,max=1000"`
	SupportEmail             *string  `json:"supportEmail" validate:"omitempty,email"`
	SupportPhone             *string  `json:"supportPhone" validate:"omitempty,max=30"`
	LogoURL                  *string  `json:"logoUrl" validate:"omitempty,url"`
	BannerURL                *string  `json:"bannerUrl" validate:"omitempty,url"`
	LoginNotice              *string  `json:"loginNotice" validate:"omitempty,max=500"`
	EmailFooter              *string  `json:"emailFooter" validate:"omitempty,max=1000"`
	Timezone                 string   `json:"timezone" validate:"required,min=1,max=64"`
	Currency                 string   `json:"currency" validate:"required,len=3"`
	Address                  *string  `json:"address" validate:"omitempty,max=200"`
	District                 *string  `json:"district" validate:"omitempty,max=100"`
	City                     *string  `json:"city" validate:"omitempty,max=100"`
	Province                 *string  `json:"province" validate:"omitempty,max=100"`
	Country                  *string  `json:"country" validate:"omitempty,max=100"`
	PostalCode               *string  `json:"postalCode" validate:"omitempty,max=20"`
	Latitude                 *float64 `json:"latitude" validate:"omitempty,min=-90,max=90"`
	Longitude                *float64 `json:"longitude" validate:"omitempty,min=-180,max=180"`
	MaintenanceRetentionDays int      `json:"maintenanceRetentionDays" validate:"min=7,max=3650"`
	PushNotificationsEnabled bool     `json:"pushNotificationsEnabled"`

	// Nara Clipper (PRD 4.18). Install-wide in Phase 1; per workspace in Phase 2.
	Features            Features     `json:"features"`
	SourceRetentionDays int          `json:"sourceRetentionDays" validate:"min=1,max=3650"`
	ResultRetentionDays int          `json:"resultRetentionDays" validate:"min=1,max=3650"`
	UploadMaxBytes      int64        `json:"uploadMaxBytes" validate:"min=1048576,max=1099511627776"`
	URLMaxDurationMin   int          `json:"urlMaxDurationMin" validate:"min=1,max=1440"`
	URLMaxBytes         int64        `json:"urlMaxBytes" validate:"min=1048576,max=107374182400"`
	Queue               Queue        `json:"queue"`
	ClipDefaults        ClipDefaults `json:"clipDefaults"`
}

// ClipDefaults prefill "Buat klip" and apply when a run omits a field (PRD 4.0).
type ClipDefaults struct {
	Clips    int     `json:"clips" validate:"min=1,max=30"`
	MinMs    int     `json:"minMs" validate:"min=5000,max=180000"`
	MaxMs    int     `json:"maxMs" validate:"min=5000,max=180000,gtefield=MinMs"`
	Aspect   string  `json:"aspect" validate:"oneof=9:16 1:1 16:9 4:5"`
	Style    string  `json:"style" validate:"min=1,max=60"`
	Layout   string  `json:"layout" validate:"omitempty,oneof=auto speaker stack full"` // plan M8 A3; empty = auto (older runs)
	Language *string `json:"language" validate:"omitempty,min=2,max=10"`
	// Watermark goes on every new clip; nil = none (D60).
	Watermark *Watermark `json:"watermark"`
	// Tighten cuts silent pauses and "um", Hook opens with the suggested
	// sentence; both on every new clip, off by default (D63).
	Tighten bool `json:"tighten"`
	Hook    bool `json:"hook"`
}

// Watermark is an uploaded watermark image (jobs module) and its place.
type Watermark struct {
	Asset   string  `json:"asset" validate:"required,uuid"`
	Anchor  string  `json:"anchor" validate:"oneof=top_left top_center top_right center_left center center_right bottom_left bottom_center bottom_right"`
	Width   float64 `json:"width" validate:"min=0.05,max=0.6"`
	Opacity float64 `json:"opacity" validate:"min=0.1,max=1"`
}

// Queue is the fair-queue limits (PRD 6.5 "Antrean adil").
type Queue struct {
	RunsPerUser    int `json:"runsPerUser" validate:"min=1,max=50"`
	RunsPerInstall int `json:"runsPerInstall" validate:"min=1,max=1000"`
}

// Features are the PRD 4.18 feature flags.
type Features struct {
	URLDownload bool `json:"urlDownload"`
	LLMMoments  bool `json:"llmMoments"`
}

func Defaults() Settings {
	return Settings{AppName: "Nara Clipper", Timezone: "Asia/Jakarta", Currency: "IDR", MaintenanceRetentionDays: 90, PushNotificationsEnabled: true,
		Features: Features{URLDownload: true, LLMMoments: true}, SourceRetentionDays: 30, ResultRetentionDays: 90, UploadMaxBytes: 10 << 30,
		URLMaxDurationMin: 180, URLMaxBytes: 4 << 30, Queue: Queue{RunsPerUser: 2, RunsPerInstall: 20},
		ClipDefaults: ClipDefaults{Clips: 10, MinMs: 30_000, MaxMs: 60_000, Aspect: "9:16", Style: "karaoke-tebal", Layout: "auto"}}
}

// Normalize trims strings and turns empty optionals into null.
func (s *Settings) Normalize() {
	s.AppName, s.Timezone = strings.TrimSpace(s.AppName), strings.TrimSpace(s.Timezone)
	s.Currency = strings.ToUpper(strings.TrimSpace(s.Currency))
	for _, p := range []**string{&s.Tagline, &s.Description, &s.SupportEmail, &s.SupportPhone, &s.LogoURL, &s.BannerURL, &s.LoginNotice, &s.EmailFooter, &s.Address, &s.District, &s.City, &s.Province, &s.Country, &s.PostalCode} {
		if *p != nil {
			if t := strings.TrimSpace(**p); t == "" {
				*p = nil
			} else {
				*p = &t
			}
		}
	}
}

// FullAddress joins the address parts that are set.
func (s Settings) FullAddress() string {
	var parts []string
	for _, p := range []*string{s.Address, s.District, s.City, s.Province, s.Country, s.PostalCode} {
		if p != nil {
			parts = append(parts, *p)
		}
	}
	return strings.Join(parts, ", ")
}

// Replaced reports whether an image URL changed and the old one is orphaned.
func Replaced(prev, next *string) bool { return prev != nil && (next == nil || *prev != *next) }

type Repository interface {
	// Get returns the stored JSON, or kernel.ErrNotFound.
	Get(ctx context.Context) ([]byte, error)
	Put(ctx context.Context, raw []byte) error
}

// Images stores and removes branding images.
type Images interface {
	PutImage(ctx context.Context, body []byte, feature, scope string) (key, url string, err error)
	RemoveOwned(ctx context.Context, urlOrKey, feature string)
}
