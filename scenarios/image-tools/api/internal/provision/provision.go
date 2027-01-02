// Package provision prepares a complete local model runtime through the same
// installation and lifecycle owners used by ordinary inference.
package provision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

const Operation = "model_provision"
const EvidenceKey = jobs.MetaProvisioningEvidence

type Request struct {
	ModelIDs []string `json:"model_ids"`
	Plan     Plan     `json:"plan"`
}

type ModelResult struct {
	Lifecycle models.ModelLifecycle `json:"lifecycle"`
	Seconds   float64               `json:"seconds"`
	Error     string                `json:"error,omitempty"`
}

type Report struct {
	SchemaVersion       int                  `json:"schema_version"`
	StartedAt           time.Time            `json:"started_at"`
	FinishedAt          time.Time            `json:"finished_at"`
	Seconds             float64              `json:"seconds"`
	RuntimeSeconds      float64              `json:"runtime_seconds"`
	RuntimeError        string               `json:"runtime_error,omitempty"`
	Ready               bool                 `json:"ready"`
	Mode                string               `json:"mode"`
	CoverageComplete    bool                 `json:"coverage_complete"`
	SelectedModelIDs    []string             `json:"selected_model_ids"`
	CoveredOperations   []string             `json:"covered_operations,omitempty"`
	UncoveredOperations []UncoveredOperation `json:"uncovered_operations,omitempty"`
	ExcludedModels      []ExcludedModel      `json:"excluded_models,omitempty"`
	CandidateGaps       []CandidateGap       `json:"candidate_gaps,omitempty"`
	Models              []ModelResult        `json:"models"`
}

type Service struct {
	Installer         *models.Installer
	EnsureRuntime     func(context.Context, func(int, string)) error
	EnsureBackend     func(context.Context, models.Model) error
	RuntimeNeeded     func(models.Model) bool
	PythonInterpreter string
}

// SetupBytes estimates additional disk space on the first install that uses
// the managed Python environment. This is a measured Linux footprint, shared by
// subsequent models. The size of downloads and other platforms can differ.
func (s *Service) SetupBytes(m models.Model) int64 {
	if s.RuntimeNeeded == nil || !s.RuntimeNeeded(m) {
		return 0
	}
	if info, err := os.Stat(s.PythonInterpreter); err == nil && info.Mode().IsRegular() {
		return 0
	}
	return 5_300_000_000
}

// Run retains timings and partial outcomes even when a model fails. A canceled
// client cannot cancel this server-owned job; explicit job cancellation stops
// further work and each installer releases its claim before returning.
func (s *Service) Run(ctx context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
	var request Request
	if err := json.Unmarshal(job.Payload, &request); err != nil {
		return jobs.Result{}, err
	}
	if len(request.ModelIDs) == 0 && request.Plan.Mode != PlanHostFit {
		return jobs.Result{}, errors.New("provision: at least one model is required")
	}
	if emit == nil {
		emit = func(int, string) {}
	}
	mode := request.Plan.Mode
	if mode == "" {
		mode = PlanExplicit
	}
	coverageComplete := request.Plan.CoverageComplete
	if mode == PlanExplicit {
		coverageComplete = true
	}
	report := Report{
		SchemaVersion:       1,
		StartedAt:           time.Now().UTC(),
		Ready:               true,
		Mode:                mode,
		CoverageComplete:    coverageComplete,
		SelectedModelIDs:    append([]string(nil), request.ModelIDs...),
		CoveredOperations:   append([]string(nil), request.Plan.CoveredOperations...),
		UncoveredOperations: append([]UncoveredOperation(nil), request.Plan.UncoveredOperations...),
		ExcludedModels:      append([]ExcludedModel(nil), request.Plan.ExcludedModels...),
		CandidateGaps:       append([]CandidateGap(nil), request.Plan.CandidateGaps...),
		Models:              make([]ModelResult, 0, len(request.ModelIDs)),
	}
	var failures []error
	prepare := sync.OnceValue(func() error {
		if s.EnsureRuntime == nil {
			return nil
		}
		began := time.Now()
		err := s.EnsureRuntime(ctx, emit)
		report.RuntimeSeconds = time.Since(began).Seconds()
		if err != nil {
			report.RuntimeError = err.Error()
		}
		return err
	})
	for i, id := range request.ModelIDs {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		start := time.Now()
		_, err := s.install(ctx, id, job.ID+":"+id, prepare, func(p int, message string) {
			emit((i*100+p)/len(request.ModelIDs), id+": "+message)
		})
		state, err := s.outcome(ctx, id, err)
		result := ModelResult{Lifecycle: state, Seconds: time.Since(start).Seconds()}
		if err != nil {
			result.Error = err.Error()
			failures = append(failures, err)
		}
		report.Models = append(report.Models, result)
	}
	if mode == PlanHostFit && !coverageComplete {
		var operations []string
		for _, gap := range report.UncoveredOperations {
			operations = append(operations, gap.Operation)
		}
		failures = append(failures, fmt.Errorf("provision: enabled capability coverage is incomplete (%s)", strings.Join(operations, ", ")))
	}
	report.FinishedAt = time.Now().UTC()
	report.Seconds = report.FinishedAt.Sub(report.StartedAt).Seconds()
	report.Ready = len(request.ModelIDs) > 0 && len(failures) == 0 && len(report.Models) == len(request.ModelIDs) && (mode != PlanHostFit || coverageComplete)
	raw, err := json.Marshal(report)
	if err != nil {
		return jobs.Result{}, err
	}
	return jobs.Result{Meta: map[string]string{EvidenceKey: string(raw)}}, errors.Join(failures...)
}

// A successful download can still leave the backend unavailable. Both
// one-model and batch jobs must report the same preparation outcome.
func (s *Service) outcome(ctx context.Context, id string, installErr error) (models.ModelLifecycle, error) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	state, err := s.Installer.Lifecycle(readCtx, id)
	if installErr != nil || err != nil {
		return state, errors.Join(installErr, err)
	}
	if !state.Ready() {
		return state, fmt.Errorf("model %s remains %s: %s", id, state.State, state.Reason)
	}
	return state, nil
}

// InstallModel is the single-model job from Toolkit and the CLI. Both it
// and a provisioning plan check rights before touching a runtime or weights.
func (s *Service) InstallModel(ctx context.Context, job jobs.Job, emit func(int, string)) (jobs.Result, error) {
	var input models.InstallPayload
	if err := json.Unmarshal(job.Payload, &input); err != nil {
		return jobs.Result{}, fmt.Errorf("decode install payload: %w", err)
	}
	if emit == nil {
		emit = func(int, string) {}
	}
	record, err := s.install(ctx, input.ModelID, job.ID, func() error {
		if s.EnsureRuntime == nil {
			return nil
		}
		return s.EnsureRuntime(ctx, emit)
	}, emit)
	if err != nil {
		return jobs.Result{}, err
	}
	if _, err := s.outcome(ctx, input.ModelID, nil); err != nil {
		return jobs.Result{}, err
	}
	return jobs.Result{Ref: record.Path}, nil
}

func (s *Service) install(ctx context.Context, id, jobID string, prepare func() error, emit func(int, string)) (models.InstallRecord, error) {
	var empty models.InstallRecord
	m, err := s.Installer.Resolve(ctx, id)
	if err != nil {
		return empty, err
	}
	if err := models.RequireLocalUsePermitted(ctx, s.Installer.Rights, m); err != nil {
		return empty, fmt.Errorf("model %s cannot be provisioned: %w", id, err)
	}
	if m.Backend == models.BackendOpenRouter {
		return empty, fmt.Errorf("model %s is remote; local provisioning cannot supply credentials", id)
	}
	if s.RuntimeNeeded != nil && s.RuntimeNeeded(m) {
		if err := prepare(); err != nil {
			return empty, err
		}
	}
	if s.EnsureBackend != nil {
		if err := s.EnsureBackend(ctx, m); err != nil {
			return empty, err
		}
	}
	return s.Installer.InstallForJob(ctx, id, jobID, emit)
}
