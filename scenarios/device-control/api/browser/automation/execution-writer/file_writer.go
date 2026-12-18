package executionwriter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	corestorage "github.com/vrooli/api-core/storage"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executionartifactlock"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// FileWriter persists step outcomes and telemetry to JSON files on disk.
// The database stores only execution index data (status, progress, result_path).
// Detailed execution data lives in JSON files at the result_path location.
//
// Artifact collection is controlled by ArtifactCollectionSettings which can be set
// via SetArtifactConfig(). When not set, defaults to "full" profile (all artifacts).
type FileWriter struct {
	repo    ExecutionIndexRepository
	storage storage.StorageInterface
	log     *logrus.Logger
	root    storage.RootProvider // Request-aware base directory for execution result files

	// Mutex for concurrent file writes
	mu sync.Mutex
	// Cache of execution result data being built up
	results sync.Map // executionID -> *ExecutionResultData
	// Cache of proto timeline data being built up (preferred on-disk format).
	timelines sync.Map // executionID -> *executionTimelineData

	// Artifact collection configuration - controls what artifacts are persisted.
	// Protected by mu for thread-safe access. This is the writer-wide fallback;
	// per-execution settings in perExecConfig take precedence.
	artifactConfig config.ArtifactCollectionSettings

	// perExecConfig holds artifact settings scoped to a single execution so that
	// concurrent executions sharing this recorder cannot leak each other's
	// configuration. Keyed by execution ID string -> config.ArtifactCollectionSettings.
	perExecConfig sync.Map
}

// ExecutionResultData accumulates execution results to be written to disk.
// This is the file format stored at ExecutionIndex.ResultPath.
type ExecutionResultData struct {
	ExecutionID    string                 `json:"execution_id"`
	WorkflowID     string                 `json:"workflow_id"`
	Steps          []StepResultData       `json:"steps"`
	Artifacts      []ArtifactData         `json:"artifacts"`
	Telemetry      []TelemetryData        `json:"telemetry"`
	Summary        ExecutionSummary       `json:"summary"`
	PurgeAuxiliary []PurgeArtifactReceipt `json:"-"`
	counts         database.ExecutionCounts
	mu             sync.Mutex `json:"-"`
}

// PurgeArtifactReceipt is private, writer-authored ownership evidence for a
// storage object outside the public evidence manifest.
type PurgeArtifactReceipt struct {
	ArtifactID string `json:"artifact_id"`
	Storage    string `json:"storage"`
	Path       string `json:"path,omitempty"`
	ObjectKey  string `json:"object_key,omitempty"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
}

type executionTimelineData struct {
	mu sync.Mutex
	pb *bastimeline.ExecutionTimeline
}

// StepResultData captures individual step execution results.
type StepResultData struct {
	StepID      string         `json:"step_id"`
	StepIndex   int            `json:"step_index"`
	NodeID      string         `json:"node_id"`
	StepType    string         `json:"step_type"`
	Status      string         `json:"status"`
	StartedAt   time.Time      `json:"started_at"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	DurationMs  int            `json:"duration_ms"`
	Error       string         `json:"error,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// ArtifactData captures execution artifacts (screenshots, DOM snapshots, etc).
type ArtifactData struct {
	ArtifactID     string         `json:"artifact_id"`
	StepID         string         `json:"step_id,omitempty"`
	StepIndex      *int           `json:"step_index,omitempty"`
	ArtifactType   string         `json:"artifact_type"`
	Label          string         `json:"label,omitempty"`
	StorageURL     string         `json:"storage_url,omitempty"`
	ThumbnailURL   string         `json:"thumbnail_url,omitempty"`
	ContentType    string         `json:"content_type,omitempty"`
	SizeBytes      *int64         `json:"size_bytes,omitempty"`
	SHA256         string         `json:"sha256,omitempty"`
	Classification string         `json:"classification,omitempty"`
	RetentionClass string         `json:"retention_class,omitempty"`
	AccessPolicy   string         `json:"access_policy,omitempty"`
	Redacted       bool           `json:"redacted,omitempty"`
	Payload        map[string]any `json:"payload,omitempty"`
	// PurgeStorageClass/Path are private writer receipts used only by the
	// contained-directory inventory. They never enter result or evidence JSON.
	PurgeStorageClass string `json:"-"`
	PurgeStoragePath  string `json:"-"`
	PurgeObjectKey    string `json:"-"`
}

// TelemetryData captures step telemetry for debugging.
type TelemetryData struct {
	StepIndex int                     `json:"step_index"`
	Data      contracts.StepTelemetry `json:"data"`
	Timestamp time.Time               `json:"timestamp"`
}

// ExecutionSummary provides aggregate statistics.
type ExecutionSummary struct {
	TotalSteps      int       `json:"total_steps"`
	CompletedSteps  int       `json:"completed_steps"`
	FailedSteps     int       `json:"failed_steps"`
	TotalDurationMs int       `json:"total_duration_ms"`
	LastUpdated     time.Time `json:"last_updated"`
}

// NewFileWriter constructs an ExecutionWriter that writes to files and updates the DB index.
// By default, uses the "full" artifact profile (all artifacts collected).
// Call SetArtifactConfig() to customize artifact collection before starting execution.
func NewFileWriter(repo ExecutionIndexRepository, storage storage.StorageInterface, log *logrus.Logger, root storage.RootProvider) *FileWriter {
	return &FileWriter{
		repo:           repo,
		storage:        storage,
		log:            log,
		root:           root,
		artifactConfig: config.DefaultArtifactSettings(),
	}
}

const (
	resultFileName        = "result.json"
	protoTimelineFileName = "timeline.proto.json"
	readmeFileName        = "README.md"
)

// getOrCreateResult gets or creates the result data for an execution.
func (r *FileWriter) getOrCreateResult(plan contracts.ExecutionPlan) *ExecutionResultData {
	key := plan.ExecutionID.String()
	if val, ok := r.results.Load(key); ok {
		return val.(*ExecutionResultData)
	}

	result := &ExecutionResultData{
		ExecutionID: plan.ExecutionID.String(),
		WorkflowID:  plan.WorkflowID.String(),
		Steps:       make([]StepResultData, 0),
		Artifacts:   make([]ArtifactData, 0),
		Telemetry:   make([]TelemetryData, 0),
		Summary: ExecutionSummary{
			LastUpdated: time.Now().UTC(),
		},
	}
	r.results.Store(key, result)
	return result
}

// resultFilePath returns the path where execution results should be stored.
func (r *FileWriter) resultFilePath(ctx context.Context, executionID uuid.UUID) (string, error) {
	if r == nil || r.root == nil {
		return "", fmt.Errorf("execution artifact root is unavailable")
	}
	root, err := r.root.Root(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve execution artifact root: %w", err)
	}
	return filepath.Join(root, executionID.String(), resultFileName), nil
}

func (r *FileWriter) readmeFilePath(ctx context.Context, executionID uuid.UUID) (string, error) {
	if r == nil || r.root == nil {
		return "", fmt.Errorf("execution artifact root is unavailable")
	}
	root, err := r.root.Root(ctx)
	if err != nil {
		return "", fmt.Errorf("resolve execution artifact root: %w", err)
	}
	return filepath.Join(root, executionID.String(), readmeFileName), nil
}

// writeResultFile persists the execution result data to disk.
func (r *FileWriter) writeResultFile(ctx context.Context, executionID uuid.UUID, result *ExecutionResultData, timeline *executionTimelineData) error {
	if result != nil {
		result.mu.Lock()
		result.Summary.LastUpdated = time.Now().UTC()
		result.mu.Unlock()
	}

	payload, err := buildResultManifestPayload(executionID, result, timeline)
	if err != nil {
		return err
	}

	filePath, err := r.resultFilePath(ctx, executionID)
	if err != nil {
		return err
	}
	dir := filepath.Dir(filePath)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create result directory: %w", err)
	}

	if err := r.writeReadmeFile(ctx, executionID); err != nil {
		return err
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal result data: %w", err)
	}

	if err := corestorage.WriteFileAtomic(filePath, data, 0o644); err != nil {
		return fmt.Errorf("write result file: %w", err)
	}
	r.root.RecordWrite(ctx)
	if err := r.writeEvidenceManifest(ctx, executionID, result, timeline); err != nil {
		return err
	}
	workflowID, err := uuid.Parse(result.WorkflowID)
	if err != nil || workflowID == uuid.Nil {
		return fmt.Errorf("result workflow identity is invalid")
	}
	bindings, err := r.purgeArtifactBindings(ctx, executionID, result)
	if err != nil {
		return err
	}
	return r.writePurgeInventory(ctx, executionID, workflowID, bindings)
}

func (r *FileWriter) writeReadmeFile(ctx context.Context, executionID uuid.UUID) error {
	path, err := r.readmeFilePath(ctx, executionID)
	if err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return nil
	}

	content := []byte(`# Device Control Execution Artifacts

This folder contains artifacts captured during a single workflow execution.

## Top-level files
- execution.proto.json: immutable admission metadata (workflow/version, trigger, input parameters and initial status/timestamps). Read the execution API for current lifecycle status.
- checkpoint.json: private completed cursor and mutable workflow store; independent of artifact policy.
- result.json: normalized execution timeline (proto-aligned JSON).
- timeline.proto.json: raw timeline protobuf JSON.
- evidence.proto.json: versioned, storage-independent replay package and evidence manifest.

## artifacts/
- artifacts/screenshots: per-step replay screenshots (ordered by step number).
- artifacts/videos: Playwright recordings (per page).
- artifacts/traces: Playwright traces (.zip).
- artifacts/har: HAR captures (.har).
- artifacts/dom: per-step DOM snapshots (.html) when enabled.

If an artifact type is missing, it was not requested or the engine failed to produce it.
`)

	if err := corestorage.WriteFileAtomic(path, content, 0o644); err != nil {
		return fmt.Errorf("write readme file: %w", err)
	}
	r.root.RecordWrite(ctx)
	return nil
}

// RecordStepOutcome stores the execution step and key artifacts to files.
// Respects the artifact collection settings configured via SetArtifactConfig().
func (r *FileWriter) RecordStepOutcome(ctx context.Context, plan contracts.ExecutionPlan, outcome contracts.StepOutcome) (recordResult RecordResult, err error) {
	err = r.withExecutionArtifactLock(ctx, plan.ExecutionID, func(lockCtx context.Context) error {
		recordResult, err = r.recordStepOutcomeLocked(lockCtx, plan, outcome)
		return err
	})
	return recordResult, err
}

func (r *FileWriter) recordStepOutcomeLocked(ctx context.Context, plan contracts.ExecutionPlan, outcome contracts.StepOutcome) (recordResult RecordResult, err error) {
	if r == nil {
		return RecordResult{}, nil
	}

	// Get the artifact config scoped to this execution (thread-safe copy)
	cfg := r.artifactConfigForExecution(plan.ExecutionID)

	// Apply configurable limits during sanitization
	outcome = r.sanitizeOutcomeWithConfig(outcome, cfg)
	screenshotInfo, screenshotStorageDuration, screenshotErr := r.prepareOutcomeScreenshot(ctx, plan, &outcome, cfg.CollectScreenshots)
	defer func() {
		err = errors.Join(err, screenshotErr)
		if err != nil {
			recordResult = RecordResult{}
		}
	}()

	// Drop extracted data up front when collection is disabled so every
	// downstream sink (artifact, timeline aggregates preview) stays gated by
	// the single profile switch.
	if !cfg.CollectExtractedData {
		outcome.ExtractedData = nil
	}
	// Validate the whole core payload before changing the execution accumulators.
	// Retain its structured projection so the large outcome is encoded only once.
	outcomeValue, err := contracts.EncodeJsonValue(outcome)
	if err != nil {
		return RecordResult{}, fmt.Errorf("project step outcome: %w", err)
	}
	result := r.getOrCreateResult(plan)
	timeline := r.getOrCreateTimeline(plan)

	stepID := uuid.New()
	artifactIDs := make([]uuid.UUID, 0, 8)
	artifacts := make([]*ArtifactData, 0, 8)

	// Build step result (always recorded - core execution data)
	step := StepResultData{
		StepID:      stepID.String(),
		StepIndex:   outcome.StepIndex,
		NodeID:      outcome.NodeID,
		StepType:    outcome.StepType,
		Status:      statusFromOutcome(outcome),
		StartedAt:   outcome.StartedAt,
		CompletedAt: outcome.CompletedAt,
		DurationMs:  outcome.DurationMs,
		Metadata: map[string]any{
			"attempt":         outcome.Attempt,
			"payload_version": outcome.PayloadVersion,
		},
	}
	if outcome.Failure != nil {
		step.Metadata["failure"] = outcome.Failure
		step.Error = outcome.Failure.Message
	}

	result.mu.Lock()
	result.Steps = append(result.Steps, step)
	result.Summary.TotalSteps = len(result.Steps)
	if step.Status == "completed" {
		result.Summary.CompletedSteps++
	} else {
		result.Summary.FailedSteps++
	}
	result.Summary.TotalDurationMs += outcome.DurationMs
	result.mu.Unlock()

	// A failed step is evidence, not a terminal execution decision. The
	// executor knows whether the graph routes to recovery or is configured to
	// continue on error; only it (and the workflow service at completion) may
	// transition the execution index to a terminal status.

	// Store core outcome payload as artifact (always recorded - essential for debugging)
	outcomeArtifactID := uuid.New()
	outcomeArtifact := ArtifactData{
		ArtifactID:   outcomeArtifactID.String(),
		StepID:       stepID.String(),
		StepIndex:    &outcome.StepIndex,
		ArtifactType: "step_outcome",
		Payload:      map[string]any{"outcome": outcomeValue},
	}
	result.mu.Lock()
	outcomeArtifact.PurgeStorageClass = "inline"
	result.Artifacts = append(result.Artifacts, outcomeArtifact)
	result.mu.Unlock()
	artifactIDs = append(artifactIDs, outcomeArtifactID)
	artifacts = append(artifacts, &outcomeArtifact)

	artifactBaseName := buildScreenshotBaseName(plan, outcome)
	var consoleArtifact *telemetryArtifactRef
	var networkArtifact *telemetryArtifactRef

	// Console logs - controlled by CollectConsoleLogs
	// Add as TimelineArtifact with inline payload for UI access, and also persist to storage
	if cfg.CollectConsoleLogs {
		// Add each console log as a TimelineArtifact with inline payload
		for i, log := range outcome.ConsoleLogs {
			id := uuid.New()
			artifact := ArtifactData{
				ArtifactID:   id.String(),
				StepID:       stepID.String(),
				StepIndex:    &outcome.StepIndex,
				ArtifactType: "console",
				Label:        fmt.Sprintf("Console %d", i+1),
				Payload: map[string]any{
					"level":     log.Type,
					"text":      log.Text,
					"timestamp": log.Timestamp.Format(time.RFC3339Nano),
					"stack":     log.Stack,
					"location":  log.Location,
				},
			}
			if err := setPayloadDigest(&artifact); err != nil {
				return RecordResult{}, fmt.Errorf("digest console artifact: %w", err)
			}
			result.mu.Lock()
			artifact.PurgeStorageClass = "inline"
			result.Artifacts = append(result.Artifacts, artifact)
			result.mu.Unlock()
			artifactIDs = append(artifactIDs, id)
			artifacts = append(artifacts, &artifact)
		}

		// Also persist to storage for TelemetryArtifact reference
		// Persist an explicit empty array when capture was requested and the
		// browser reported no console messages. Without this receipt, downstream
		// reviewers cannot distinguish a quiet capture from an omitted capture.
		consoleLogs := outcome.ConsoleLogs
		if consoleLogs == nil {
			consoleLogs = []contracts.ConsoleLogEntry{}
		}
		payload, err := json.Marshal(consoleLogs)
		if err != nil && r.log != nil {
			r.log.WithError(err).Warn("Failed to serialize console logs")
		} else if err == nil {
			ref, err := r.persistTelemetryArtifact(ctx, plan.ExecutionID, "console", artifactBaseName, ".json", "application/json", payload)
			if err != nil && r.log != nil {
				r.log.WithError(err).Warn("Failed to persist console log artifact")
			} else if ref != nil {
				consoleArtifact = ref
				appendPurgeAuxiliary(result, *ref)
			}
		}
	}

	// Network events - controlled by CollectNetworkEvents
	// Add as TimelineArtifact with inline payload for UI access, and also persist to storage
	if cfg.CollectNetworkEvents {
		// Add each network event as a TimelineArtifact with inline payload
		for i, event := range outcome.Network {
			id := uuid.New()
			artifact := ArtifactData{
				ArtifactID:   id.String(),
				StepID:       stepID.String(),
				StepIndex:    &outcome.StepIndex,
				ArtifactType: "network",
				Label:        fmt.Sprintf("Network %d", i+1),
				Payload: map[string]any{
					"type":         event.Type,
					"url":          event.URL,
					"method":       event.Method,
					"resourceType": event.ResourceType,
					"status":       event.Status,
					"ok":           event.OK,
					"failure":      event.Failure,
					"timestamp":    event.Timestamp.Format(time.RFC3339Nano),
				},
			}
			if err := setPayloadDigest(&artifact); err != nil {
				return RecordResult{}, fmt.Errorf("digest network artifact: %w", err)
			}
			result.mu.Lock()
			artifact.PurgeStorageClass = "inline"
			result.Artifacts = append(result.Artifacts, artifact)
			result.mu.Unlock()
			artifactIDs = append(artifactIDs, id)
			artifacts = append(artifacts, &artifact)
		}

		// Also persist to storage for TelemetryArtifact reference
		// Keep a receipt for quiet windows too. An empty array means network
		// observation ran and saw no events; no artifact means it was not
		// requested or could not be persisted.
		networkEvents := outcome.Network
		if networkEvents == nil {
			networkEvents = []contracts.NetworkEvent{}
		}
		payload, err := json.Marshal(networkEvents)
		if err != nil && r.log != nil {
			r.log.WithError(err).Warn("Failed to serialize network events")
		} else if err == nil {
			ref, err := r.persistTelemetryArtifact(ctx, plan.ExecutionID, "network", artifactBaseName, ".json", "application/json", payload)
			if err != nil && r.log != nil {
				r.log.WithError(err).Warn("Failed to persist network event artifact")
			} else if ref != nil {
				networkArtifact = ref
				appendPurgeAuxiliary(result, *ref)
			}
		}
	}

	// Assertion result - controlled by CollectAssertions
	if cfg.CollectAssertions && outcome.Assertion != nil {
		id := uuid.New()
		artifact := ArtifactData{
			ArtifactID:   id.String(),
			StepID:       stepID.String(),
			StepIndex:    &outcome.StepIndex,
			ArtifactType: "assertion",
			Label:        deriveStepLabel(outcome),
			Payload:      map[string]any{"assertion": outcome.Assertion},
		}
		artifact.PurgeStorageClass = "inline"
		result.mu.Lock()
		result.Artifacts = append(result.Artifacts, artifact)
		result.mu.Unlock()
		artifactIDs = append(artifactIDs, id)
		artifacts = append(artifacts, &artifact)
	}

	// Extracted data - controlled by CollectExtractedData
	if cfg.CollectExtractedData && outcome.ExtractedData != nil && len(outcome.ExtractedData) > 0 {
		id := uuid.New()
		artifact := ArtifactData{
			ArtifactID:   id.String(),
			StepID:       stepID.String(),
			StepIndex:    &outcome.StepIndex,
			ArtifactType: "extracted_data",
			Label:        deriveStepLabel(outcome),
			Payload:      map[string]any{"value": outcome.ExtractedData},
		}
		artifact.PurgeStorageClass = "inline"
		result.mu.Lock()
		result.Artifacts = append(result.Artifacts, artifact)
		result.mu.Unlock()
		artifactIDs = append(artifactIDs, id)
		artifacts = append(artifacts, &artifact)
	}

	var timelineScreenshotURL string
	var timelineScreenshotThumbURL string
	var timelineScreenshotID *uuid.UUID
	var timelineScreenshotPath string
	var timelineScreenshotSizeBytes int64

	if screenshotInfo != nil {
		id := uuid.New()
		digest := sha256.Sum256(outcome.Screenshot.Data)
		artifact := ArtifactData{
			ArtifactID:   id.String(),
			StepID:       stepID.String(),
			StepIndex:    &outcome.StepIndex,
			ArtifactType: "screenshot",
			ContentType:  outcome.Screenshot.MediaType,
			SHA256:       hex.EncodeToString(digest[:]),
			StorageURL:   screenshotInfo.URL,
			ThumbnailURL: screenshotInfo.ThumbnailURL,
			SizeBytes:    &screenshotInfo.SizeBytes,
			Payload: map[string]any{
				"width":               outcome.Screenshot.Width,
				"height":              outcome.Screenshot.Height,
				"from_cache":          outcome.Screenshot.FromCache,
				"hash":                outcome.Screenshot.Hash,
				"storage_duration_ns": screenshotStorageDuration.Nanoseconds(),
			},
			PurgeStorageClass: "external",
			PurgeStoragePath:  screenshotInfo.Path,
			PurgeObjectKey:    screenshotInfo.ObjectName,
		}
		if screenshotInfo.Path != "" {
			artifact.PurgeStorageClass = "execution_file"
		}
		// File and object-store locations are storage implementation details.
		// Replay consumers resolve the artifact ID through the authorized
		// storage seam instead of receiving either location in result data.
		result.mu.Lock()
		result.Artifacts = append(result.Artifacts, artifact)
		result.mu.Unlock()
		artifactIDs = append(artifactIDs, id)
		artifacts = append(artifacts, &artifact)
		timelineScreenshotID = &id
		timelineScreenshotURL = screenshotInfo.URL
		timelineScreenshotThumbURL = screenshotInfo.ThumbnailURL
		timelineScreenshotPath = screenshotInfo.Path
		timelineScreenshotSizeBytes = screenshotInfo.SizeBytes
	}

	var domSnapshotArtifact *telemetryArtifactRef

	// DOM snapshot - controlled by CollectDOMSnapshots
	if cfg.CollectDOMSnapshots && outcome.DOMSnapshot != nil && outcome.DOMSnapshot.HTML != "" {
		html := outcome.DOMSnapshot.HTML
		maxBytes := cfg.MaxDOMSnapshotBytes
		if maxBytes <= 0 {
			maxBytes = contracts.DOMSnapshotMaxBytes
		}
		if len(html) > maxBytes {
			html = html[:maxBytes]
			outcome.DOMSnapshot.Truncated = true
		}
		ref, err := r.persistTelemetryArtifact(ctx, plan.ExecutionID, "dom", artifactBaseName, ".html", "text/html", []byte(html))
		if err != nil && r.log != nil {
			r.log.WithError(err).Warn("Failed to persist DOM snapshot artifact")
		} else if ref != nil {
			domSnapshotArtifact = ref
			appendPurgeAuxiliary(result, *ref)
		}
	}

	if err := r.appendProtoTimelineEntry(ctx, plan, outcome, artifacts, timelineScreenshotID, timelineScreenshotURL, timelineScreenshotThumbURL, timelineScreenshotPath, timelineScreenshotSizeBytes, domSnapshotArtifact, consoleArtifact, networkArtifact, timeline); err != nil {
		return RecordResult{}, fmt.Errorf("write proto timeline: %w", err)
	}
	// Write result to file
	if err := r.writeResultFile(ctx, plan.ExecutionID, result, timeline); err != nil {
		return RecordResult{}, fmt.Errorf("write execution result: %w", err)
	}

	// Update database index with result path
	if r.repo != nil {
		resultPath, pathErr := r.resultFilePath(ctx, plan.ExecutionID)
		if pathErr != nil {
			return RecordResult{}, pathErr
		}
		result.mu.Lock()
		result.observe(plan.ExecutionID, outcome)
		counts := result.counts
		result.mu.Unlock()
		if err := r.repo.UpdateExecutionResult(ctx, plan.ExecutionID, resultPath, counts, time.Now().UTC()); err != nil {
			return RecordResult{}, fmt.Errorf("update execution index: %w", err)
		}
	}

	timelineID := uuid.New()
	return RecordResult{
		StepID:             stepID,
		ArtifactIDs:        artifactIDs,
		TimelineArtifactID: &timelineID,
	}, nil
}

func (r *FileWriter) withExecutionArtifactLock(ctx context.Context, executionID uuid.UUID, write func(context.Context) error) error {
	if r == nil {
		return write(ctx)
	}
	if r.root == nil {
		if r.repo != nil {
			return errors.New("execution artifact root is unavailable")
		}
		return write(ctx)
	}
	root, err := r.root.Root(ctx)
	if err != nil {
		return err
	}
	return executionartifactlock.WithLock(ctx, root, executionID, func(lockCtx context.Context) error {
		if r.repo != nil {
			reader, ok := r.repo.(interface {
				GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
			})
			if !ok {
				return errors.New("execution artifact owner status is unavailable")
			}
			entry, err := reader.GetExecution(lockCtx, executionID)
			if err != nil {
				return err
			}
			if entry == nil {
				return database.ErrNotFound
			}
			if entry.Status != database.ExecutionStatusPending && entry.Status != database.ExecutionStatusRunning {
				return fmt.Errorf("execution %s is %q; artifact writes require a pending or running owner", executionID, entry.Status)
			}
		}
		return write(lockCtx)
	})
}

func (r *FileWriter) appendProtoTimelineEntry(
	ctx context.Context,
	plan contracts.ExecutionPlan,
	outcome contracts.StepOutcome,
	artifacts []*ArtifactData,
	screenshotArtifactID *uuid.UUID,
	screenshotURL string,
	screenshotThumbURL string,
	screenshotPath string,
	screenshotSizeBytes int64,
	domSnapshotArtifact *telemetryArtifactRef,
	consoleArtifact *telemetryArtifactRef,
	networkArtifact *telemetryArtifactRef,
	timeline *executionTimelineData,
) error {
	if r == nil || timeline == nil || timeline.pb == nil {
		return nil
	}

	entry, err := stepOutcomeToTimelineEntry(outcome, plan.ExecutionID)
	if err != nil {
		return err
	}

	if screenshotArtifactID != nil && strings.TrimSpace(screenshotURL) != "" {
		if entry.Telemetry == nil {
			entry.Telemetry = &basdomain.ActionTelemetry{}
		}
		if entry.Telemetry.Screenshot == nil {
			entry.Telemetry.Screenshot = &basdomain.TimelineScreenshot{}
		}
		entry.Telemetry.Screenshot.ArtifactId = screenshotArtifactID.String()
		entry.Telemetry.Screenshot.Url = screenshotURL
		if strings.TrimSpace(screenshotThumbURL) != "" {
			entry.Telemetry.Screenshot.ThumbnailUrl = screenshotThumbURL
		}
		if screenshotPath != "" {
			entry.Telemetry.Screenshot.Path = &screenshotPath
		}
		if screenshotSizeBytes > 0 {
			size := screenshotSizeBytes
			entry.Telemetry.Screenshot.SizeBytes = &size
		}
		if outcome.Screenshot != nil {
			if outcome.Screenshot.Width > 0 {
				entry.Telemetry.Screenshot.Width = int32(outcome.Screenshot.Width)
			}
			if outcome.Screenshot.Height > 0 {
				entry.Telemetry.Screenshot.Height = int32(outcome.Screenshot.Height)
			}
			if outcome.Screenshot.MediaType != "" {
				entry.Telemetry.Screenshot.ContentType = outcome.Screenshot.MediaType
			}
		}
	}
	if domSnapshotArtifact != nil {
		if entry.Telemetry == nil {
			entry.Telemetry = &basdomain.ActionTelemetry{}
		}
		entry.Telemetry.DomSnapshot = &basdomain.TelemetryArtifact{
			ArtifactId:  domSnapshotArtifact.ID.String(),
			StorageUrl:  domSnapshotArtifact.URL,
			ContentType: domSnapshotArtifact.ContentType,
		}
		if domSnapshotArtifact.Path != "" {
			entry.Telemetry.DomSnapshot.Path = &domSnapshotArtifact.Path
		}
		if domSnapshotArtifact.SizeBytes > 0 {
			size := domSnapshotArtifact.SizeBytes
			entry.Telemetry.DomSnapshot.SizeBytes = &size
		}
	}
	if consoleArtifact != nil {
		if entry.Telemetry == nil {
			entry.Telemetry = &basdomain.ActionTelemetry{}
		}
		entry.Telemetry.ConsoleLogArtifact = &basdomain.TelemetryArtifact{
			ArtifactId:  consoleArtifact.ID.String(),
			StorageUrl:  consoleArtifact.URL,
			ContentType: consoleArtifact.ContentType,
		}
		if consoleArtifact.Path != "" {
			entry.Telemetry.ConsoleLogArtifact.Path = &consoleArtifact.Path
		}
		if consoleArtifact.SizeBytes > 0 {
			size := consoleArtifact.SizeBytes
			entry.Telemetry.ConsoleLogArtifact.SizeBytes = &size
		}
	}
	if networkArtifact != nil {
		if entry.Telemetry == nil {
			entry.Telemetry = &basdomain.ActionTelemetry{}
		}
		entry.Telemetry.NetworkEventArtifact = &basdomain.TelemetryArtifact{
			ArtifactId:  networkArtifact.ID.String(),
			StorageUrl:  networkArtifact.URL,
			ContentType: networkArtifact.ContentType,
		}
		if networkArtifact.Path != "" {
			entry.Telemetry.NetworkEventArtifact.Path = &networkArtifact.Path
		}
		if networkArtifact.SizeBytes > 0 {
			size := networkArtifact.SizeBytes
			entry.Telemetry.NetworkEventArtifact.SizeBytes = &size
		}
	}
	if entry.Telemetry == nil {
		entry.Telemetry = &basdomain.ActionTelemetry{}
	}
	if outcome.ElementBoundingBox != nil {
		entry.Telemetry.ElementBoundingBox = outcome.ElementBoundingBox
	}
	if outcome.ClickPosition != nil {
		entry.Telemetry.ClickPosition = outcome.ClickPosition
	}
	if len(outcome.CursorTrail) > 0 {
		entry.Telemetry.CursorTrail = extractCursorPoints(outcome.CursorTrail)
	}
	if len(outcome.HighlightRegions) > 0 {
		entry.Telemetry.HighlightRegions = outcome.HighlightRegions
	}
	if len(outcome.MaskRegions) > 0 {
		entry.Telemetry.MaskRegions = outcome.MaskRegions
	}
	if outcome.ZoomFactor != 0 {
		zoom := outcome.ZoomFactor
		entry.Telemetry.ZoomFactor = &zoom
	}
	if entry.Aggregates == nil {
		entry.Aggregates = &bastimeline.TimelineEntryAggregates{FocusedElement: outcome.FocusedElement}
	}
	if outcome.Success {
		entry.Aggregates.Status = basbase.StepStatus_STEP_STATUS_COMPLETED
	} else {
		entry.Aggregates.Status = basbase.StepStatus_STEP_STATUS_FAILED
	}
	// The whole read side (export timeline loader, markdown renderer,
	// checkpoint variable accumulation) consumes ExtractedDataPreview, but
	// nothing ever populated it — extracted data only survived inside a
	// JsonValue-wrapped custom artifact. Set the aggregate directly so
	// frames carry it. (ExtractedData is already nil here when the profile
	// disables collection — see RecordStepOutcome.)
	if len(outcome.ExtractedData) > 0 {
		entry.Aggregates.ExtractedDataPreview, err = contracts.EncodeJsonValue(outcome.ExtractedData)
		if err != nil {
			return fmt.Errorf("project extracted data: %w", err)
		}
	}
	if consoleArtifact != nil {
		entry.Aggregates.ConsoleLogCount = int32(len(outcome.ConsoleLogs))
	}
	if networkArtifact != nil {
		entry.Aggregates.NetworkEventCount = int32(len(outcome.Network))
	}

	for _, a := range artifacts {
		if a == nil {
			continue
		}
		artifact, err := artifactDataToProto(a)
		if err != nil {
			return err
		}
		entry.Aggregates.Artifacts = append(entry.Aggregates.Artifacts, artifact)
	}

	timeline.mu.Lock()
	timeline.pb.Entries = append(timeline.pb.Entries, entry)
	totalSteps := len(plan.Instructions)
	if plan.Graph != nil && len(plan.Graph.Steps) > 0 {
		totalSteps = len(plan.Graph.Steps)
	}
	if totalSteps > 0 {
		completed := 0
		for _, step := range timeline.pb.Entries {
			if step != nil && step.GetContext().GetSuccess() {
				completed++
			}
		}
		timeline.pb.Progress = int32(min(100, completed*100/totalSteps))
	}
	timeline.mu.Unlock()

	// Timeline persistence is part of the same request-scoped execution write as
	// the result file. Retaining ctx is essential for routed test storage; using
	// a background context silently split replay evidence across roots.
	return r.writeProtoTimelineFile(ctx, plan.ExecutionID, timeline)
}

func artifactDataToProto(a *ArtifactData) (*bastimeline.TimelineArtifact, error) {
	contentType := strings.TrimSpace(a.ContentType)
	if contentType == "" {
		contentType = "application/json"
	}
	storageURL := strings.TrimSpace(a.StorageURL)
	if storageURL == "" {
		storageURL = "inline:" + a.ArtifactID
	}

	pb := &bastimeline.TimelineArtifact{
		Id:          a.ArtifactID,
		Type:        artifactTypeToProto(a.ArtifactType),
		StorageUrl:  storageURL,
		ContentType: contentType,
		Payload:     map[string]*commonv1.JsonValue{},
	}
	if strings.TrimSpace(a.Label) != "" {
		label := a.Label
		pb.Label = &label
	}
	if strings.TrimSpace(a.ThumbnailURL) != "" {
		thumb := a.ThumbnailURL
		pb.ThumbnailUrl = &thumb
	}
	if a.SizeBytes != nil {
		pb.SizeBytes = a.SizeBytes
	}
	if a.StepIndex != nil {
		stepIndex := int32(*a.StepIndex)
		pb.StepIndex = &stepIndex
	}
	if a.Payload != nil {
		for k, v := range a.Payload {
			value, err := contracts.EncodeJsonValue(v)
			if err != nil {
				return nil, fmt.Errorf("project artifact %s field %q: %w", a.ArtifactType, k, err)
			}
			pb.Payload[k] = value
		}
	}
	return pb, nil
}

func artifactTypeToProto(kind string) basbase.ArtifactType {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "timeline_frame":
		return basbase.ArtifactType_ARTIFACT_TYPE_TIMELINE_FRAME
	case "console":
		return basbase.ArtifactType_ARTIFACT_TYPE_CONSOLE_LOG
	case "network":
		return basbase.ArtifactType_ARTIFACT_TYPE_NETWORK_EVENT
	case "screenshot":
		return basbase.ArtifactType_ARTIFACT_TYPE_SCREENSHOT
	case "dom_snapshot":
		return basbase.ArtifactType_ARTIFACT_TYPE_DOM_SNAPSHOT
	case "trace", "video", "har", "trace_meta", "video_meta", "har_meta":
		return basbase.ArtifactType_ARTIFACT_TYPE_TRACE
	default:
		return basbase.ArtifactType_ARTIFACT_TYPE_CUSTOM
	}
}

func stepOutcomeToTimelineEntry(outcome contracts.StepOutcome, executionID uuid.UUID) (*bastimeline.TimelineEntry, error) {
	var err error
	entryID := timelineEntryID(executionID, outcome.StepIndex, outcome.Attempt)
	stepIndex := int32(outcome.StepIndex)
	success := outcome.Success
	ctx := &basbase.EventContext{
		Origin:      &basbase.EventContext_ExecutionId{ExecutionId: executionID.String()},
		Success:     &success,
		Condition:   contracts.ConditionOutcomeToProto(outcome.Condition),
		RetryStatus: &basbase.RetryStatus{CurrentAttempt: int32(outcome.Attempt), MaxAttempts: 1, Configured: outcome.Attempt > 0},
	}
	if outcome.Failure != nil && strings.TrimSpace(outcome.Failure.Message) != "" {
		msg := outcome.Failure.Message
		ctx.Error = &msg
		if code := strings.TrimSpace(outcome.Failure.Code); code != "" {
			ctx.ErrorCode = &code
		}
	}

	// Convert assertion outcome to proto format for persistence in timeline.
	// This enables assertions.md to show detailed assertion results.
	if outcome.Assertion != nil {
		assertionResult := &basbase.AssertionResult{
			Mode:          enums.StringToAssertionMode(outcome.Assertion.Mode),
			Selector:      outcome.Assertion.Selector,
			Success:       outcome.Assertion.Success,
			Negated:       outcome.Assertion.Negated,
			CaseSensitive: outcome.Assertion.CaseSensitive,
		}
		if outcome.Assertion.Message != "" {
			assertionResult.Message = &outcome.Assertion.Message
		}
		if outcome.Assertion.Expected != nil {
			assertionResult.Expected, err = contracts.EncodeJsonValue(outcome.Assertion.Expected)
			if err != nil {
				return nil, fmt.Errorf("project assertion expected: %w", err)
			}
		}
		if outcome.Assertion.Actual != nil {
			assertionResult.Actual, err = contracts.EncodeJsonValue(outcome.Assertion.Actual)
			if err != nil {
				return nil, fmt.Errorf("project assertion actual: %w", err)
			}
		}
		ctx.Assertion = assertionResult
	}
	if len(outcome.ExtractedData) > 0 {
		ctx.ExtractedData = make(map[string]*commonv1.JsonValue, len(outcome.ExtractedData))
		for key, value := range outcome.ExtractedData {
			ctx.ExtractedData[key], err = contracts.EncodeJsonValue(value)
			if err != nil {
				return nil, fmt.Errorf("project context extracted data %q: %w", key, err)
			}
		}
	}

	entry := &bastimeline.TimelineEntry{
		Id:          entryID,
		SequenceNum: int32(outcome.StepIndex),
		StepIndex:   &stepIndex,
		Action: &basactions.ActionDefinition{
			Type: enums.StringToActionType(outcome.StepType),
		},
		Context: ctx,
	}
	if outcome.SelectorConfidence > 0 || outcome.ElementSnapshot != nil {
		entry.Action.Metadata = &basactions.ActionMetadata{ElementSnapshot: outcome.ElementSnapshot}
		if outcome.SelectorConfidence > 0 {
			entry.Action.Metadata.Confidence = &outcome.SelectorConfidence
		}
		if !outcome.StartedAt.IsZero() {
			entry.Action.Metadata.CapturedAt = timestamppb.New(outcome.StartedAt)
		}
	}

	if strings.TrimSpace(outcome.NodeID) != "" {
		nodeID := outcome.NodeID
		entry.NodeId = &nodeID
	}
	if !outcome.StartedAt.IsZero() {
		entry.Timestamp = timestamppb.New(outcome.StartedAt)
	}
	if outcome.DurationMs > 0 {
		dur := int32(outcome.DurationMs)
		entry.DurationMs = &dur
	}
	if entry.Telemetry == nil {
		entry.Telemetry = &basdomain.ActionTelemetry{}
	}
	entry.Telemetry.Url = outcome.FinalURL

	return entry, nil
}

func timelineEntryID(executionID uuid.UUID, stepIndex int, attempt int) string {
	return fmt.Sprintf("%s-step-%d-attempt-%d", executionID.String(), stepIndex, attempt)
}

func extractCursorPoints(trail []contracts.CursorPosition) []*basbase.Point {
	if len(trail) == 0 {
		return nil
	}
	points := make([]*basbase.Point, 0, len(trail))
	for _, entry := range trail {
		if entry.Point != nil {
			points = append(points, entry.Point)
		}
	}
	return points
}

// Each call to RecordStepOutcome is the final result of one visit. Retry
// telemetry is independent. A resumed execution starts its own empty result
// and never imports counts from its predecessor.
func (result *ExecutionResultData) observe(executionID uuid.UUID, out contracts.StepOutcome) {
	if out.ExecutionID != executionID || executionID == uuid.Nil || out.StepIndex < 0 || out.Attempt < 1 || out.NodeID == "" || out.StepType == "" ||
		out.StartedAt.IsZero() || out.CompletedAt == nil || out.CompletedAt.Before(out.StartedAt) ||
		out.Success != (out.Failure == nil) || (out.Success && out.Assertion != nil && !out.Assertion.Success) {
		return
	}
	if failure := out.Failure; failure != nil {
		if failure.Code == contracts.FailureCodeInstructionOutcomeUncertain || failure.Kind == contracts.FailureKindCancelled || failure.Kind == contracts.FailureKindNone {
			return
		}
		result.counts.FailedSteps++
	}
	result.counts.Steps++
	if out.SelectorAttempted {
		result.counts.SelectorAttempts++
		if !out.Success {
			result.counts.FailedSelectors++
		}
	}
}

// prepareOutcomeScreenshot keeps capture receipt policy before outcome projection.
// Required failures remain readable in the core outcome even if no image survived.
func (r *FileWriter) prepareOutcomeScreenshot(ctx context.Context, plan contracts.ExecutionPlan, outcome *contracts.StepOutcome, collect bool) (*storage.ScreenshotInfo, time.Duration, error) {
	if !collect {
		return nil, 0, nil
	}
	required := outcome.Success && strings.EqualFold(outcome.StepType, "screenshot")
	if outcome.Screenshot == nil && !required {
		return nil, 0, nil
	}
	info, duration, err := r.persistScreenshot(ctx, plan, plan.ExecutionID, outcome)
	if err == nil {
		return info, duration, nil
	}
	if duration > 0 {
		if outcome.Notes == nil {
			outcome.Notes = make(map[string]string, 2)
		}
		outcome.Notes["screenshot_storage_duration_ns"] = strconv.FormatInt(duration.Nanoseconds(), 10)
	}
	if reason := outcome.Notes["screenshot_omitted"]; reason != "" {
		err = fmt.Errorf("screenshot omitted: %s", reason)
	}
	outcome.Notes["screenshot_persistence_error"] = err.Error()
	outcome.Screenshot = nil
	if !required {
		if r.log != nil {
			r.log.WithError(err).Warn("Optional screenshot unavailable")
		}
		return nil, duration, nil
	}
	outcome.Success = false
	outcome.Failure = &contracts.StepFailure{Kind: contracts.FailureKindInfra, Source: contracts.FailureSourceRecorder, Code: "SCREENSHOT_PERSISTENCE_FAILED", Message: err.Error()}
	return nil, duration, err
}

func (r *FileWriter) persistScreenshot(ctx context.Context, plan contracts.ExecutionPlan, executionID uuid.UUID, outcome *contracts.StepOutcome) (*storage.ScreenshotInfo, time.Duration, error) {
	if outcome == nil || outcome.Screenshot == nil || len(outcome.Screenshot.Data) == 0 {
		return nil, 0, errors.New("screenshot bytes unavailable")
	}
	imageConfig, format, err := validateScreenshotImage(ctx, outcome.Screenshot.Data)
	if err != nil {
		return nil, 0, err
	}
	outcome.Screenshot.Width = imageConfig.Width
	outcome.Screenshot.Height = imageConfig.Height
	outcome.Screenshot.MediaType = "image/" + format
	if r.storage == nil {
		return nil, 0, errors.New("screenshot storage unavailable")
	}
	objects, err := storage.ExecutionObjects(ctx, r.storage, r.root)
	if err != nil {
		return nil, 0, err
	}
	storeStarted := time.Now()
	info, err := objects.StoreScreenshot(ctx, executionID, buildScreenshotBaseName(plan, *outcome), outcome.Screenshot.Data, "image/"+format)
	storeDuration := time.Since(storeStarted)
	if err != nil {
		return nil, storeDuration, fmt.Errorf("store screenshot: %w", err)
	}
	if info == nil || strings.TrimSpace(info.ObjectName) == "" || strings.TrimSpace(info.URL) == "" {
		return nil, storeDuration, errors.New("screenshot storage returned an incomplete receipt")
	}
	if info.SizeBytes != int64(len(outcome.Screenshot.Data)) {
		return nil, storeDuration, errors.New("screenshot storage size differs from captured bytes")
	}
	return info, storeDuration, nil
}

type telemetryArtifactRef struct {
	ID          uuid.UUID
	URL         string
	Path        string
	ContentType string
	SizeBytes   int64
	ObjectName  string
	SHA256      string
}

func appendPurgeAuxiliary(result *ExecutionResultData, artifact telemetryArtifactRef) {
	if result == nil || artifact.Path == "" && artifact.ObjectName == "" {
		return
	}
	storageClass := "external"
	objectKey := artifact.ObjectName
	if artifact.Path != "" {
		storageClass = "execution_file"
		objectKey = ""
	}
	result.mu.Lock()
	defer result.mu.Unlock()
	result.PurgeAuxiliary = append(result.PurgeAuxiliary, PurgeArtifactReceipt{
		ArtifactID: artifact.ID.String(), Storage: storageClass, Path: artifact.Path,
		ObjectKey: objectKey,
		Bytes:     artifact.SizeBytes, SHA256: artifact.SHA256,
	})
}

func (r *FileWriter) persistTelemetryArtifact(ctx context.Context, executionID uuid.UUID, folder string, baseName string, ext string, contentType string, data []byte) (*telemetryArtifactRef, error) {
	if r.storage == nil {
		return nil, nil
	}
	if len(data) == 0 {
		return nil, nil
	}
	if strings.TrimSpace(ext) == "" {
		ext = ".bin"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	objectName := fmt.Sprintf("%s/artifacts/%s/%s%s", executionID.String(), folder, baseName, ext)
	objects, err := storage.ExecutionObjects(ctx, r.storage, r.root)
	if err != nil {
		return nil, err
	}
	info, err := objects.StoreArtifact(ctx, objectName, data, contentType)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, nil
	}
	digest := sha256.Sum256(data)
	if strings.TrimSpace(info.ObjectName) == "" || strings.TrimSpace(info.URL) == "" || info.SizeBytes != int64(len(data)) || !strings.EqualFold(strings.TrimSpace(info.SHA256), hex.EncodeToString(digest[:])) {
		return nil, errors.New("telemetry storage returned an incomplete or mismatched receipt")
	}
	return &telemetryArtifactRef{
		ID:          uuid.New(),
		URL:         info.URL,
		Path:        info.Path,
		ContentType: info.ContentType,
		SizeBytes:   info.SizeBytes,
		ObjectName:  info.ObjectName,
		SHA256:      info.SHA256,
	}, nil
}

func statusFromOutcome(outcome contracts.StepOutcome) string {
	if outcome.Success {
		return "completed"
	}
	return "failed"
}

func deriveStepLabel(outcome contracts.StepOutcome) string {
	if strings.TrimSpace(outcome.NodeID) != "" {
		return outcome.NodeID
	}
	if outcome.StepIndex >= 0 {
		return fmt.Sprintf("step-%d", outcome.StepIndex)
	}
	return "step"
}

func buildScreenshotBaseName(plan contracts.ExecutionPlan, outcome contracts.StepOutcome) string {
	stepNumber := outcome.StepIndex + 1
	if stepNumber < 0 {
		stepNumber = 0
	}
	stepToken := fmt.Sprintf("%05d", stepNumber)

	workflowName := workflowNameForArtifacts(plan)
	if workflowName == "" {
		workflowName = plan.WorkflowID.String()
	}
	workflowToken := slugifyFilenamePart(workflowName, "-")
	if workflowToken == "" {
		workflowToken = "workflow"
	}

	nodeToken := slugifyFilenamePart(outcome.NodeID, "-")
	if nodeToken == "" {
		nodeToken = "node"
	}

	actionToken := normalizeActionType(outcome.StepType)

	name := fmt.Sprintf("%s--%s--%s--%s", stepToken, workflowToken, nodeToken, actionToken)
	if outcome.Attempt > 1 {
		name = fmt.Sprintf("%s--attempt-%02d", name, outcome.Attempt)
	}
	return name
}

func workflowNameForArtifacts(plan contracts.ExecutionPlan) string {
	if plan.Metadata == nil {
		return ""
	}
	if value, ok := plan.Metadata["workflowName"]; ok {
		if name, ok := value.(string); ok {
			return strings.TrimSpace(name)
		}
	}
	if value, ok := plan.Metadata["workflow_name"]; ok {
		if name, ok := value.(string); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func slugifyFilenamePart(input string, delimiter string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	lastWasDelimiter := false

	for _, r := range trimmed {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastWasDelimiter = false
			continue
		}
		if !lastWasDelimiter {
			b.WriteString(delimiter)
			lastWasDelimiter = true
		}
	}

	out := strings.Trim(b.String(), delimiter)
	return out
}

func normalizeActionType(actionType string) string {
	trimmed := strings.TrimSpace(actionType)
	if trimmed == "" {
		return "ACTION_TYPE_UNKNOWN"
	}

	var b strings.Builder
	b.Grow(len(trimmed))
	lastWasUnderscore := false

	for _, r := range trimmed {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastWasUnderscore = false
			continue
		}
		if !lastWasUnderscore {
			b.WriteByte('_')
			lastWasUnderscore = true
		}
	}

	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "UNKNOWN"
	}
	if !strings.HasPrefix(out, "ACTION_TYPE_") {
		out = "ACTION_TYPE_" + out
	}
	return out
}

// sanitizeOutcomeWithConfig applies configurable size limits from ArtifactCollectionSettings.
func (r *FileWriter) sanitizeOutcomeWithConfig(out contracts.StepOutcome, cfg config.ArtifactCollectionSettings) contracts.StepOutcome {
	// The outcome itself is embedded in the timeline, so disabling an artifact
	// must remove its payload before that core projection is serialized too.
	if !cfg.CollectScreenshots {
		out.Screenshot = nil
	}
	if !cfg.CollectDOMSnapshots {
		out.DOMSnapshot = nil
	}
	maxScreenshot := cfg.MaxScreenshotBytes
	if maxScreenshot <= 0 {
		maxScreenshot = contracts.ScreenshotMaxBytes
	}
	maxDOM := cfg.MaxDOMSnapshotBytes
	if maxDOM <= 0 {
		maxDOM = contracts.DOMSnapshotMaxBytes
	}
	maxConsole := cfg.MaxConsoleEntryBytes
	if maxConsole <= 0 {
		maxConsole = contracts.ConsoleEntryMaxBytes
	}
	maxNetwork := cfg.MaxNetworkPreviewBytes
	if maxNetwork <= 0 {
		maxNetwork = contracts.NetworkPayloadPreviewMaxBytes
	}
	return sanitizeOutcomeWithLimits(out, maxScreenshot, maxDOM, maxConsole, maxNetwork)
}

// sanitizeOutcomeWithLimits applies specified size limits to outcome fields.
func sanitizeOutcomeWithLimits(out contracts.StepOutcome, maxScreenshot, maxDOM, maxConsole, maxNetwork int) contracts.StepOutcome {
	notes := make(map[string]string, len(out.Notes))
	for key, value := range out.Notes {
		notes[key] = value
	}
	out.Notes = notes

	// Encoded images are indivisible. Omit oversized bytes without corrupting
	// the image or mutating the caller's capture; policy decides the verdict.
	if out.Screenshot != nil {
		screenshot := *out.Screenshot
		out.Screenshot = &screenshot
		if len(screenshot.Data) > maxScreenshot {
			out.Notes["screenshot_omitted"] = fmt.Sprintf("%d bytes exceeds %d byte limit", len(screenshot.Data), maxScreenshot)
			screenshot.Data = nil
		} else if dimensions, format, err := image.DecodeConfig(bytes.NewReader(screenshot.Data)); err == nil && (format == "png" || format == "jpeg") {
			screenshot.Width, screenshot.Height, screenshot.MediaType = dimensions.Width, dimensions.Height, "image/"+format
		}
	}
	if out.DOMSnapshot != nil {
		snapshot := *out.DOMSnapshot
		out.DOMSnapshot = &snapshot
	}

	// DOM truncation
	if out.DOMSnapshot != nil && len(out.DOMSnapshot.HTML) > maxDOM {
		hash := hashString(out.DOMSnapshot.HTML)
		out.DOMSnapshot.HTML = out.DOMSnapshot.HTML[:maxDOM]
		out.DOMSnapshot.Truncated = true
		out.DOMSnapshot.Hash = hash
		out.Notes["dom_truncated_hash"] = hash
	}

	out.ConsoleLogs = sanitizeConsoleWithLimit(out.ConsoleLogs, maxConsole)
	out.Network = sanitizeNetworkWithLimit(out.Network, maxNetwork)
	out.FinalURL = evidence.SanitizeNetworkURL(out.FinalURL, evidence.DefaultPolicy())

	return out
}

// sanitizeConsoleWithLimit applies configurable size limits to console log entries.
func sanitizeConsoleWithLimit(entries []contracts.ConsoleLogEntry, maxEntryBytes int) []contracts.ConsoleLogEntry {
	if len(entries) == 0 {
		return entries
	}
	sanitized := make([]contracts.ConsoleLogEntry, 0, len(entries))
	for idx, entry := range entries {
		if len(entry.Text) > maxEntryBytes {
			hash := hashString(entry.Text)
			entry.Text = entry.Text[:maxEntryBytes] + "[truncated]"
			entry.Location = appendHash(entry.Location, hash)
		}
		entry.Timestamp = entry.Timestamp.UTC()
		sanitized = append(sanitized, entry)
		if idx >= maxEntryBytes {
			break
		}
	}
	return sanitized
}

// sanitizeNetworkWithLimit applies configurable size limits to network events.
func sanitizeNetworkWithLimit(events []contracts.NetworkEvent, maxPreviewBytes int) []contracts.NetworkEvent {
	if len(events) == 0 {
		return events
	}
	policy := evidence.DefaultPolicy()
	sanitized := make([]contracts.NetworkEvent, 0, len(events))
	for idx, ev := range events {
		ev.URL = evidence.SanitizeNetworkURL(ev.URL, policy)
		ev.RequestHeaders = evidence.SanitizeNetworkHeaders(ev.RequestHeaders, policy)
		ev.ResponseHeaders = evidence.SanitizeNetworkHeaders(ev.ResponseHeaders, policy)
		ev.RequestBodyPreview = evidence.SanitizeNetworkPreview(ev.RequestBodyPreview, policy)
		ev.ResponseBodyPreview = evidence.SanitizeNetworkPreview(ev.ResponseBodyPreview, policy)
		if len(ev.RequestBodyPreview) > maxPreviewBytes {
			ev.Truncated = true
			ev.RequestBodyPreview = ev.RequestBodyPreview[:maxPreviewBytes]
		}
		if len(ev.ResponseBodyPreview) > maxPreviewBytes {
			ev.Truncated = true
			ev.ResponseBodyPreview = ev.ResponseBodyPreview[:maxPreviewBytes]
		}
		ev.Timestamp = ev.Timestamp.UTC()
		sanitized = append(sanitized, ev)
		if idx >= maxPreviewBytes {
			break
		}
	}
	return sanitized
}

func hashString(val string) string {
	sum := sha256.Sum256([]byte(val))
	return hex.EncodeToString(sum[:])
}

func appendHash(location, hash string) string {
	if strings.TrimSpace(hash) == "" {
		return location
	}
	if strings.TrimSpace(location) == "" {
		return "hash:" + hash
	}
	return location + " hash:" + hash
}

// Compile-time interface enforcement
var _ ExecutionWriter = (*FileWriter)(nil)
