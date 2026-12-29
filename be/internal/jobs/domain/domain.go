// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain is the worker queue and the clip-run pipeline (PRD 3, 6.1,
// 6.2, 6.5): workers, jobs with leases, analyses reused across runs, runs and
// their clips. This module is the only writer of job status.
package domain

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// EngineLines are the engine version families (major.minor) this server
// accepts. 1.1 added layouts and the active speaker, which a 1.0 worker would
// silently ignore (D52); 1.2 changed nothing in the worker contract, so 1.1
// workers keep working with a 1.2 server (D54). 1.3 adds recipe.refit, which
// only workers that list it in capabilities.kinds are given; 1.1 and 1.2
// workers keep rendering (plan M11 A11). 1.4 changed nothing in the contract.
// 1.5 draws watermarks; recipes with one go only to workers that list
// CapWatermark in capabilities.kinds (D60). 1.7 plays an opening hook and
// tightens pauses, announced the same way with CapHook (D63).
var EngineLines = []string{"1.1", "1.2", "1.3", "1.4", "1.5", "1.6", "1.7"}

// AnalysisLine keys stored analyses. It moves only when stage artifacts
// change shape; 1.1 reads 1.0 analyses as they are, so no re-transcription
// after an upgrade (D52).
const AnalysisLine = "1.0"

// SchemaVersions are the recipe schema versions the server stores.
var SchemaVersions = []int{1}

// Job kinds (PRD 6.2, decision M5 A1).
const (
	KindDownload   = "source.download"
	KindPrepare    = "media.prepare"
	KindTranscribe = "analysis.transcribe"
	KindVision     = "analysis.vision"
	KindAlign      = "analysis.align"
	KindMoments    = "moments.suggest"
	KindRender     = "render.final"
	KindBundle     = "bundle.zip"
	KindPing       = "llm.ping" // connection test, no run (decision D50)
	// KindRefit finishes an edited recipe whose segments changed (D56). Only
	// workers that list it claim it (engine 1.3+).
	KindRefit = "recipe.refit"
	// KindWrite writes the text to post clips with (D62, engine 1.6+).
	KindWrite = "llm.write"
)

// CapWatermark is not a job kind: engines that draw watermarks (1.5+) list it
// with their kinds, and jobs whose params.needs names it wait for one of them.
const CapWatermark = "render.watermark"

// CapHook is the same for engines that play an opening hook and tighten
// pauses (1.7+). They draw watermarks too, so it covers CapWatermark.
const CapHook = "render.hook"

var Kinds = []string{KindDownload, KindPrepare, KindTranscribe, KindVision, KindAlign, KindMoments, KindRender, KindBundle, KindPing, KindRefit, KindWrite}

// BundleTTL is how long a run's ZIP is kept (PRD 6.5 "Siklus penyimpanan").
const BundleTTL = 7 * 24 * time.Hour

// Job statuses (PRD 3).
const (
	JobQueued    = "QUEUED"
	JobClaimed   = "CLAIMED"
	JobRunning   = "RUNNING"
	JobSucceeded = "SUCCEEDED"
	JobFailed    = "FAILED"
	JobCanceled  = "CANCELED"
)

// Run statuses (PRD 3).
const (
	RunQueued       = "QUEUED"
	RunPreparing    = "PREPARING"
	RunTranscribing = "TRANSCRIBING"
	RunAnalyzing    = "ANALYZING"
	RunSelecting    = "SELECTING"
	RunRendering    = "RENDERING"
	RunDone         = "DONE"
	RunDoneWarnings = "DONE_WITH_WARNINGS"
	RunFailed       = "FAILED"
	RunCanceling    = "CANCELING"
	RunCanceled     = "CANCELED"
)

// Analysis and clip statuses.
const (
	AnalysisRunning  = "RUNNING"
	AnalysisReady    = "READY"
	AnalysisFailed   = "FAILED"
	AnalysisCanceled = "CANCELED"

	ClipPending   = "PENDING"
	ClipRendering = "RENDERING"
	ClipReady     = "READY"
	ClipFailed    = "FAILED"
)

// TextPending is the clip text status while a llm.write job is queued or runs.
const TextPending = "PENDING"

// Queue timing (decision M5 A6).
const (
	LeaseSeconds     = 60
	HeartbeatSeconds = 10
	OfflineAfter     = 60 * time.Second
	RetryBase        = 30 * time.Second
)

// Retry backs off 30s, 60s, 120s, … after the n-th failed attempt.
func Retry(attempts int32) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	return RetryBase << min(attempts-1, 10)
}

// Fatal engine codes are not retried: the input is the problem.
func Fatal(code string) bool {
	switch code {
	case "E_MEDIA_UNSUPPORTED", "E_TOO_SHORT", "RECIPE_INVALID":
		return true
	}
	return false
}

func Active(runStatus string) bool {
	switch runStatus {
	case RunPreparing, RunTranscribing, RunAnalyzing, RunSelecting, RunRendering, RunCanceling:
		return true
	}
	return false
}

func Terminal(runStatus string) bool {
	switch runStatus {
	case RunDone, RunDoneWarnings, RunFailed, RunCanceled:
		return true
	}
	return false
}

// Errors.
var (
	ErrWorkerUnauthorized = kernel.E(kernel.Unauthenticated, "WORKER_UNAUTHORIZED", "Worker token is missing or invalid")
	ErrWorkerVersion      = kernel.E(kernel.Outdated, "WORKER_VERSION_UNSUPPORTED", "Worker engine or recipe schema version is not supported")
	ErrWorkerBusy         = kernel.E(kernel.Conflict, "WORKER_BUSY", "Worker already holds a job")
	ErrLeaseLost          = kernel.E(kernel.Conflict, "JOB_LEASE_LOST", "Job lease is no longer held by this worker")
	ErrWorkerNotFound     = kernel.E(kernel.NotFound, "WORKER_NOT_FOUND", "Worker not found")
	ErrJobNotFound        = kernel.E(kernel.NotFound, "JOB_NOT_FOUND", "Job not found")
	ErrJobState           = kernel.E(kernel.Conflict, "JOB_STATE", "Job cannot do that in its current status")
	ErrJobOutput          = kernel.E(kernel.Invalid, "JOB_OUTPUT_INVALID", "Job result or output files are invalid")
	ErrRunNotFound        = kernel.E(kernel.NotFound, "RUN_NOT_FOUND", "Clip run not found")
	ErrRunSource          = kernel.E(kernel.Conflict, "RUN_SOURCE_UNAVAILABLE", "Source is archived or failed")
	ErrRunFinished        = kernel.E(kernel.Conflict, "RUN_FINISHED", "Clip run has already finished")
	ErrIdempotencyKey     = kernel.E(kernel.Invalid, "IDEMPOTENCY_KEY_REQUIRED", "Idempotency-Key header (8-100 characters) is required")
	ErrSharedWorker       = kernel.E(kernel.Forbidden, "SHARED_WORKER_FORBIDDEN", "Only a Super Admin can create a shared worker")
	ErrRunActive          = kernel.E(kernel.Conflict, "RUN_ACTIVE", "Cancel the clip run before deleting it")
	ErrBundleNotReady     = kernel.E(kernel.Conflict, "BUNDLE_NOT_READY", "The run has no finished clips to put in a ZIP yet")
	ErrClipNotFound       = kernel.E(kernel.NotFound, "CLIP_NOT_FOUND", "Clip not found")
	ErrClipNotRetryable   = kernel.E(kernel.Conflict, "CLIP_NOT_RETRYABLE", "Only a failed clip with a valid recipe can be retried")
	ErrClipVersion        = kernel.E(kernel.Conflict, "CLIP_VERSION_CONFLICT", "The clip was saved again since you opened it")
	ErrClipNotEditable    = kernel.E(kernel.Conflict, "CLIP_NOT_EDITABLE", "This clip cannot be edited while its run is in this state")
	ErrClipVersionMissing = kernel.E(kernel.NotFound, "CLIP_VERSION_NOT_FOUND", "Clip version not found")
	ErrClipNoDraft        = kernel.E(kernel.Conflict, "CLIP_NO_DRAFT", "The clip has no changes to render")
	ErrClipTextPending    = kernel.E(kernel.Conflict, "CLIP_TEXT_PENDING", "The text of this clip is already being written")
	ErrClipNoSpeech       = kernel.E(kernel.Conflict, "CLIP_NO_SPEECH", "This clip has no speech to write about")
	ErrAINotConnected     = kernel.E(kernel.Conflict, "AI_NOT_CONNECTED", "Connect an AI model first")
	ErrClipBusy           = kernel.E(kernel.Conflict, "CLIP_BUSY", "Wait for the clip to finish rendering")
	ErrWatermarkInvalid   = kernel.E(kernel.Invalid, "WATERMARK_INVALID", "The watermark must be a PNG, JPG or WebP image of at most 5 MB")
	ErrWatermarkNotFound  = kernel.E(kernel.NotFound, "WATERMARK_NOT_FOUND", "Watermark not found")
	ErrRecipeInvalid      = kernel.E(kernel.Invalid, "RECIPE_INVALID", "The recipe is not valid")
)

// SupportedEngine accepts any engine on EngineLines (1.1.x, 1.2.x, 1.3.x).
func SupportedEngine(v string) bool {
	parts := strings.SplitN(strings.TrimPrefix(v, "v"), ".", 3)
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts[:2] {
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return slices.Contains(EngineLines, parts[0]+"."+parts[1])
}

// Capabilities is what a worker reports at registration (PRD 6.2).
type Capabilities struct {
	EngineVersion  string   `json:"engine_version" validate:"required,max=40"`
	SchemaVersions []int    `json:"schema_versions" validate:"required,min=1,max=10"`
	Kinds          []string `json:"kinds" validate:"required,min=1,max=20,dive,max=40"`
	GPU            bool     `json:"gpu"`
	VRAMGB         float64  `json:"vram_gb"`
	Encoders       []string `json:"encoders" validate:"max=20,dive,max=40"`
	Models         []string `json:"models" validate:"max=50,dive,max=200"`
}

// Check rejects an engine or schema this server does not speak (PRD 6.5).
func (c Capabilities) Check() error {
	ok := false
	for _, v := range c.SchemaVersions {
		for _, s := range SchemaVersions {
			ok = ok || v == s
		}
	}
	if !SupportedEngine(c.EngineVersion) || !ok {
		return ErrWorkerVersion.WithDetail("minimum engine " + EngineLines[0] + ".0 with recipe schema v1; got engine " + c.EngineVersion)
	}
	return nil
}

type Worker struct {
	ID            string          `json:"id"`
	TenantID      *string         `json:"-"`
	Shared        bool            `json:"shared"`
	Name          string          `json:"name"`
	TokenHash     string          `json:"-"`
	Capabilities  json.RawMessage `json:"capabilities"`
	EngineVersion *string         `json:"engineVersion"`
	Status        string          `json:"status"`
	LastSeenAt    *time.Time      `json:"lastSeenAt"`
	JobID         *string         `json:"jobId"`
	JobTenantID   *string         `json:"-"`
	CreatedAt     time.Time       `json:"createdAt"`
}

type Job struct {
	ID              string          `json:"id"`
	TenantID        string          `json:"-"`
	Kind            string          `json:"kind"`
	Params          json.RawMessage `json:"-"`
	Priority        int32           `json:"priority"`
	Status          string          `json:"status"`
	WorkerID        *string         `json:"workerId"`
	LeaseUntil      *time.Time      `json:"leaseUntil"`
	RunAfter        time.Time       `json:"runAfter"`
	Attempts        int32           `json:"attempts"`
	MaxAttempts     int32           `json:"maxAttempts"`
	CancelRequested bool            `json:"cancelRequested"`
	RunID           *string         `json:"runId"`
	AnalysisID      *string         `json:"analysisId"`
	SourceID        *string         `json:"sourceId"`
	ClipID          *string         `json:"clipId"`
	ChunkIndex      *int32          `json:"chunkIndex"`
	DedupKey        *string         `json:"-"`
	Progress        float32         `json:"progress"`
	ErrorCode       *string         `json:"errorCode"`
	Error           *string         `json:"error"`
	Result          json.RawMessage `json:"-"`
	CreatedAt       time.Time       `json:"createdAt"`
	StartedAt       *time.Time      `json:"startedAt"`
	FinishedAt      *time.Time      `json:"finishedAt"`
}

func (j Job) Live() bool { return j.Status == JobClaimed || j.Status == JobRunning }

// NewJob is a job to enqueue; DedupKey makes enqueueing idempotent.
type NewJob struct {
	Kind       string
	Params     any
	Priority   int32
	RunID      *string
	AnalysisID *string
	SourceID   *string
	ClipID     *string
	ChunkIndex *int32
	DedupKey   string
}

type Analysis struct {
	ID         string
	SourceID   string
	Status     string
	Chunks     *int32
	Spans      json.RawMessage
	DurationMs *int64
	Language   *string
	Warnings   []Warning
	Error      *string
}

// Warning is an engine warning (PRD 6.4 codes).
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Settings are frozen on the run when it is created (PRD 6.5).
type Settings struct {
	Clips    int     `json:"clips" validate:"min=1,max=30"`
	MinMs    int     `json:"minMs" validate:"min=5000,max=180000"`
	MaxMs    int     `json:"maxMs" validate:"min=5000,max=180000,gtefield=MinMs"`
	Aspect   string  `json:"aspect" validate:"oneof=9:16 1:1 16:9 4:5"`
	Style    string  `json:"style" validate:"min=1,max=60"`
	Layout   string  `json:"layout" validate:"omitempty,oneof=auto speaker stack full"` // plan M8 A3; empty = auto (older runs)
	Language *string `json:"language" validate:"omitempty,min=2,max=10"`
	// Watermark is the install's default when the run was made; nil = none.
	Watermark *Watermark `json:"watermark"`
	// Tighten and Hook are the install's too: cut silent pauses and open with
	// the suggested sentence (D63).
	Tighten bool `json:"tighten"`
	Hook    bool `json:"hook"`
}

func DefaultSettings() Settings {
	return Settings{Clips: 10, MinMs: 30_000, MaxMs: 60_000, Aspect: "9:16", Style: "karaoke-tebal", Layout: "auto"}
}

// Watermark is an uploaded image and where it sits on the video (D60).
// Width is a share of the frame width.
type Watermark struct {
	Asset   string  `json:"asset" validate:"required,uuid"`
	Anchor  string  `json:"anchor" validate:"oneof=top_left top_center top_right center_left center center_right bottom_left bottom_center bottom_right"`
	Width   float64 `json:"width" validate:"min=0.05,max=0.6"`
	Opacity float64 `json:"opacity" validate:"min=0.1,max=1"`
}

// WatermarkImage is a stored watermark file.
type WatermarkImage struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	SHA256    string    `json:"-"`
	Key       string    `json:"-"`
	SizeBytes int64     `json:"sizeBytes"`
	CreatedAt time.Time `json:"createdAt"`
	URL       string    `json:"url"`
}

// MaxWatermark is the largest watermark file.
const MaxWatermark = 5 << 20

type Run struct {
	ID             string     `json:"id"`
	OwnerID        string     `json:"ownerId"`
	SourceID       string     `json:"sourceId"`
	AnalysisID     *string    `json:"analysisId"`
	IdempotencyKey string     `json:"-"`
	Settings       Settings   `json:"settings"`
	Status         string     `json:"status"`
	Warnings       []Warning  `json:"warnings"`
	Error          *string    `json:"error"`
	CreatedAt      time.Time  `json:"createdAt"`
	StartedAt      *time.Time `json:"startedAt"`
	FinishedAt     *time.Time `json:"finishedAt"`
	ParentRunID    *string    `json:"parentRunId"`
	BundleHash     *string    `json:"-"`
	BundleKey      *string    `json:"-"`
	BundleAt       *time.Time `json:"-"`
}

// RunSummary is a run as listed in the history (PRD 4.6 "Riwayat proses").
type RunSummary struct {
	Run
	SourceName       *string `json:"sourceName"`
	SourceKind       string  `json:"sourceKind"`
	SourceDurationMs *int64  `json:"sourceDurationMs"`
	ClipsReady       int32   `json:"clipsReady"`
	ClipsTotal       int32   `json:"clipsTotal"`
}

// ExpiredBundle is a run ZIP past BundleTTL.
type ExpiredBundle struct {
	RunID string
	Key   string
}

type Clip struct {
	ID         string          `json:"id"`
	RunID      string          `json:"-"`
	Rank       int32           `json:"rank"`
	StartMs    int64           `json:"startMs"`
	EndMs      int64           `json:"endMs"`
	Score      float64         `json:"score"`
	Title      string          `json:"title"`
	Reason     string          `json:"reason"`
	Hashtags   []string        `json:"hashtags"`
	Method     string          `json:"method"`
	Model      *string         `json:"model"` // the LLM that picked the moment; nil: heuristics
	Recipe     json.RawMessage `json:"recipe"`
	Version    int32           `json:"version"` // active recipe version (D56)
	Status     string          `json:"status"`
	VideoKey   *string         `json:"-"`
	SrtKey     *string         `json:"-"`
	DurationMs *int64          `json:"durationMs"`
	SizeBytes  *int64          `json:"sizeBytes"`
	Warnings   []Warning       `json:"warnings"`
	Error      *string         `json:"error"`
	Draft      json.RawMessage `json:"-"` // a Draft not rendered yet (D60)
	DraftRev   int32           `json:"-"`
	Text       *ClipText       `json:"text"`       // to post it with (D62); kept while a rewrite is pending or failed
	TextStatus string          `json:"textStatus"` // NONE | PENDING | READY | FAILED
	TextError  *string         `json:"textError"`
	Hook       *Hook           `json:"hook"` // the suggested opening (D63); nil: none found, or an engine before 1.7
}

// Hook is a sentence of the clip worth opening with, in source time.
type Hook struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

// ClipText is what an AI model wrote for posting a clip.
type ClipText struct {
	Titles   []string `json:"titles"`
	Caption  string   `json:"caption"`
	Hashtags []string `json:"hashtags"`
	Model    string   `json:"model"`
}

// Check bounds what a worker sent: the engine already cut it to size.
func (t ClipText) Check() error {
	if len(t.Titles) == 0 || len(t.Titles) > 5 || t.Caption == "" || len(t.Caption) > 4000 || len(t.Hashtags) > 10 || len(t.Model) > 500 {
		return ErrJobOutput.WithDetail("clip text")
	}
	for _, s := range slices.Concat(t.Titles, t.Hashtags) {
		if s == "" || len(s) > 1000 {
			return ErrJobOutput.WithDetail("clip text")
		}
	}
	return nil
}

// Draft is what the editor autosaves: the edited recipe, and the recipe over
// the segments it was edited on. Base keeps the words, camera and layout of
// parts cut out, so they come back intact, and tells recipe.refit which parts
// are new.
type Draft struct {
	Recipe json.RawMessage `json:"recipe"`
	Base   json.RawMessage `json:"base"`
}

// ClipVersion is one saved recipe of a clip (D56). Recipe is left out of lists.
type ClipVersion struct {
	Version       int32           `json:"version"`
	Refit         bool            `json:"refit"` // waiting for recipe.refit, or abandoned by a newer save
	CreatedBy     *string         `json:"createdBy"`
	CreatedByName *string         `json:"createdByName"`
	CreatedAt     time.Time       `json:"createdAt"`
	Recipe        json.RawMessage `json:"recipe,omitempty"`
	// Base is the segments the recipe was edited on; nil: the version before it.
	Base json.RawMessage `json:"-"`
}

// Source is the slice of a source the pipeline needs.
type Source struct {
	ID         string
	OwnerID    string
	Kind       string
	Status     string
	URL        *string
	StorageKey *string
	Filename   *string
	DurationMs *int64
}

// Downloaded is a finished source.download.
type Downloaded struct {
	SHA256     string
	SizeBytes  int64
	DurationMs *int64
	Filename   *string
	StorageKey string
}

type JobFilter struct {
	Status *string
	Kind   *string
	RunID  *string
}

// StageJob is a live or finished job used to compute progress.
type StageJob struct {
	Kind       string
	Status     string
	Progress   float32
	ChunkIndex *int32
}

// Repository is the queue's Postgres. Methods join the ctx transaction.
// Worker methods are installation-level; the rest need a tenant in ctx.
type Repository interface {
	Tenants(ctx context.Context) ([]string, error)
	XactLock(ctx context.Context, key int64) error

	CreateWorker(ctx context.Context, w Worker, createdBy string) (Worker, error)
	WorkerByToken(ctx context.Context, hash string) (Worker, error)
	Worker(ctx context.Context, id string) (Worker, error)
	RegisterWorker(ctx context.Context, id string, caps json.RawMessage, engine string) error
	TouchWorker(ctx context.Context, id string) error
	SetWorkerJob(ctx context.Context, id string, jobID, tenantID *string) error
	ClearWorkerJob(ctx context.Context, jobID string) error
	Workers(ctx context.Context, tenant string) ([]Worker, error)
	DeleteWorker(ctx context.Context, id, tenant string) (Worker, error)
	MarkStaleWorkers(ctx context.Context, after time.Duration) ([]Worker, error)
	OnlineWorkers(ctx context.Context) (int64, error)
	WorkersWith(ctx context.Context, kind string) (int64, error) // online workers that list the kind or capability

	Enqueue(ctx context.Context, j NewJob) (bool, error)
	Claim(ctx context.Context, workerID string, kinds []string) (Job, error)
	Job(ctx context.Context, id string) (Job, error)
	LockJob(ctx context.Context, id string) (Job, error)
	Heartbeat(ctx context.Context, id, workerID string, progress float32) (time.Time, bool, error)
	FinishJob(ctx context.Context, id, status string, result json.RawMessage, code, msg *string) error
	RequeueJob(ctx context.Context, id string, delay time.Duration, refund bool, code, msg *string) error
	ResetJob(ctx context.Context, id string) error
	RequestCancel(ctx context.Context, id string) error
	ExpiredLeases(ctx context.Context) ([]Job, error)
	SucceededStages(ctx context.Context, analysisID string) (map[string]bool, error)
	TranscribeModel(ctx context.Context, analysisID string) (*string, error)
	CancelJobs(ctx context.Context, runID, analysisID *string) (canceled, requested int64, err error)
	ActiveJobs(ctx context.Context, runID, analysisID *string) (int64, error)
	// StageJobs are the jobs of a run, of its analysis, and its source's download.
	StageJobs(ctx context.Context, runID, analysisID, sourceID *string) ([]StageJob, error)
	Jobs(ctx context.Context, f JobFilter, limit, offset int32) ([]Job, int64, error)
	QueueStats(ctx context.Context) (map[string]map[string]int64, *time.Time, error)

	EnsureAnalysis(ctx context.Context, sourceID string) (Analysis, error) // locked
	Analysis(ctx context.Context, id string) (Analysis, error)
	LockAnalysis(ctx context.Context, id string) (Analysis, error)
	UpdateAnalysis(ctx context.Context, a Analysis) error
	RunningAnalysesOn(ctx context.Context, sourceID string) ([]string, error)

	CreateRun(ctx context.Context, r Run) (Run, bool, error)
	Run(ctx context.Context, id string) (Run, error)
	LockRun(ctx context.Context, id string) (Run, error)
	UpdateRun(ctx context.Context, r Run) error
	QueuedRuns(ctx context.Context) ([]Run, error)
	ActiveRunsByOwner(ctx context.Context) (map[string]int, error)
	ActiveRunIDs(ctx context.Context, analysisID, sourceID *string) ([]string, error)
	Runs(ctx context.Context, ownerID string, statuses []string, limit, offset int32) ([]RunSummary, int64, error)
	DeleteRun(ctx context.Context, id string) error
	ExpiredBundles(ctx context.Context, before time.Time) ([]ExpiredBundle, error)
	ClearBundle(ctx context.Context, runID string) error
	JobByDedup(ctx context.Context, key string) (Job, error)

	InsertClip(ctx context.Context, c Clip) error
	Clips(ctx context.Context, runID string) ([]Clip, error)
	Clip(ctx context.Context, id string) (Clip, error)
	UpdateClip(ctx context.Context, c Clip) error
	LockClip(ctx context.Context, id string) (Clip, error)
	SetClipRecipe(ctx context.Context, c Clip) error // recipe, version, title, status, warnings; clears error
	SetClipText(ctx context.Context, runID, clipID string, t ClipText) error
	PendClipTexts(ctx context.Context, runID string, ids []string) error
	FailClipTexts(ctx context.Context, runID string, ids []string, msg string) error // the pending ones; nil ids: all of the run
	InsertClipVersion(ctx context.Context, clipID string, v ClipVersion) error
	ClipVersion(ctx context.Context, clipID string, version int32) (ClipVersion, error)
	BaseVersion(ctx context.Context, clipID string, below int32) (ClipVersion, error) // newest finished version below
	SetClipVersionRecipe(ctx context.Context, clipID string, version int32, recipe json.RawMessage) error
	ClipVersions(ctx context.Context, clipID string) ([]ClipVersion, error)
	CancelClipJobs(ctx context.Context, clipID string) error
	ClipProgress(ctx context.Context, runID string) (map[string]float32, error)              // live renders by clip id
	SetClipDraft(ctx context.Context, clipID string, draft json.RawMessage, rev int32) error // nil draft clears it
	DeleteClip(ctx context.Context, id string) error

	InsertWatermark(ctx context.Context, w WatermarkImage, createdBy string) (WatermarkImage, error) // the same bytes return the stored one
	Watermark(ctx context.Context, id string) (WatermarkImage, error)
	Watermarks(ctx context.Context) ([]WatermarkImage, error)

	Emit(ctx context.Context, typ string, payload any) error
	PendingEvents(ctx context.Context) (int, error)

	Source(ctx context.Context, id string) (Source, error)
	SourceBySHA(ctx context.Context, sha string) (Source, error)
	SourceDownloaded(ctx context.Context, id string, d Downloaded) error
	SetSourceStatus(ctx context.Context, id, status string, code *string) error
}

// Storage signs URLs for workers and checks what they uploaded.
type Storage interface {
	// GetURL signs a link. downloadAs names the file and makes browsers save it
	// instead of opening it: the <a download> attribute does nothing across
	// origins, and storage is one. "" leaves the link plain.
	GetURL(ctx context.Context, key, downloadAs string, ttl time.Duration) (string, error)
	PutURL(ctx context.Context, key string, ttl time.Duration) (string, error)
	Stat(ctx context.Context, key string) (int64, error)
	Remove(ctx context.Context, key string) error
	Put(ctx context.Context, key string, body []byte, contentType string) error
}

// LLM is one entry of the model chain handed to a moments.suggest or llm.write job, or
// the connection a llm.ping job checks.
type LLM struct {
	Protocol string  `json:"protocol"`
	BaseURL  *string `json:"base_url"`
	APIKey   string  `json:"api_key"`
	Model    *string `json:"model"`
}

// Limits are installation settings the queue reads (decision M5 A5, A8).
// PingResult is what a llm.ping job reports.
type PingResult struct {
	OK    bool    `json:"ok"`
	Ms    *int32  `json:"latency_ms"`
	Model *string `json:"model"`
	Error *string `json:"error"`
}

type Limits struct {
	Defaults       Settings
	RunsPerUser    int
	RunsPerInstall int
	URLMaxSeconds  int
	URLMaxBytes    int64
	LLMMoments     bool
}
