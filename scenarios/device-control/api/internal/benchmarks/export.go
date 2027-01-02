package benchmarks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// ExperimentExportSchema names the portable experiment record contract.
	ExperimentExportSchema = "vrooli.device-control.benchmark-experiment-export/v1"
	// Traces are optional payloads; cap count and aggregate size so one export
	// cannot become an unbounded response.
	exportMaxTraces     = 50
	exportMaxTraceBytes = 8 << 20
)

// ExperimentExport is a self-contained, checksummed record of one benchmark
// experiment: its request, arms, events, optional full traces, and routing
// lineage (decision + feedback). It is the portable analogue of the
// manifest/result experiment directory: enough to archive, diff or replay a
// run without the live server.
type ExperimentExport struct {
	Schema          string               `json:"schema"`
	ExportedAt      time.Time            `json:"exported_at"`
	CatalogVersion  int                  `json:"catalog_version"`
	Experiment      Experiment           `json:"experiment"`
	Events          []Event              `json:"events"`
	TraceSummaries  []TraceSummary       `json:"trace_summaries"`
	Traces          []ObservationTrace   `json:"traces,omitempty"`
	TracesIncluded  bool                 `json:"traces_included"`
	TracesTruncated bool                 `json:"traces_truncated,omitempty"`
	RouteDecision   *RoutePolicyDecision `json:"route_decision,omitempty"`
	RouteFeedback   []RouteFeedback      `json:"route_feedback,omitempty"`
	ChecksumSHA256  string               `json:"checksum_sha256"`
}

// ExportExperiment builds a checksummed record for one experiment. Events come
// from the live registry when the runner is still present, otherwise from the
// checkpointer-persisted ledger. Trace summaries are always included; full
// traces are included only when includeTraces is true and stay within the
// declared count/byte bounds.
func (s *Service) ExportExperiment(ctx context.Context, id string, includeTraces bool) (ExperimentExport, error) {
	exp, found, err := s.GetExperiment(ctx, id)
	if err != nil {
		return ExperimentExport{}, err
	}
	if !found {
		return ExperimentExport{}, ErrExperimentNotFound
	}
	events, err := s.exportEvents(ctx, id)
	if err != nil {
		return ExperimentExport{}, err
	}
	export := ExperimentExport{
		Schema:         ExperimentExportSchema,
		ExportedAt:     s.Now().UTC(),
		CatalogVersion: s.Catalog.Version,
		Experiment:     exp,
		Events:         events,
	}
	if export.Events == nil {
		export.Events = []Event{}
	}
	summaries, err := s.ListTraces(ctx, id, traceMaxListLimit)
	if err != nil {
		return ExperimentExport{}, fmt.Errorf("export traces: %w", err)
	}
	export.TraceSummaries = summaries
	if includeTraces && len(summaries) > 0 {
		export.TracesIncluded = true
		totalBytes := 0
		// ListTraces is newest-first; export chronological order for portable
		// records while keeping the summary list in its existing order.
		for index := len(summaries) - 1; index >= 0; index-- {
			if len(export.Traces) >= exportMaxTraces {
				export.TracesTruncated = true
				break
			}
			trace, found, err := s.GetTrace(ctx, summaries[index].ID)
			if err != nil {
				return ExperimentExport{}, fmt.Errorf("export trace %s: %w", summaries[index].ID, err)
			}
			if !found {
				continue
			}
			encoded, err := json.Marshal(trace)
			if err != nil {
				return ExperimentExport{}, fmt.Errorf("encode export trace: %w", err)
			}
			if totalBytes+len(encoded) > exportMaxTraceBytes {
				export.TracesTruncated = true
				break
			}
			totalBytes += len(encoded)
			export.Traces = append(export.Traces, trace)
		}
	}
	if decisionID := exp.Request.RouteDecisionID; decisionID != "" {
		decision, found, err := s.GetRouteDecision(ctx, decisionID)
		if err != nil {
			return ExperimentExport{}, fmt.Errorf("export route decision: %w", err)
		}
		if found {
			export.RouteDecision = &decision
		}
	}
	feedback, err := s.listAllRouteFeedback(ctx)
	if err != nil {
		return ExperimentExport{}, fmt.Errorf("export route feedback: %w", err)
	}
	captureFeedbackID := ""
	if exp.RouteCapture != nil {
		captureFeedbackID = exp.RouteCapture.FeedbackID
	}
	for _, item := range feedback {
		if item.ID == captureFeedbackID || (item.Source == "benchmark-experiment" && item.SourceID == exp.ID) {
			export.RouteFeedback = append(export.RouteFeedback, item)
		}
	}
	checksum, err := ExperimentExportChecksum(export)
	if err != nil {
		return ExperimentExport{}, err
	}
	export.ChecksumSHA256 = checksum
	return export, nil
}

func (s *Service) exportEvents(ctx context.Context, id string) ([]Event, error) {
	s.mu.Lock()
	live := s.live[id]
	s.mu.Unlock()
	if live != nil {
		live.mu.RLock()
		events := append([]Event(nil), live.events...)
		live.mu.RUnlock()
		return events, nil
	}
	return s.storedEvents(ctx, id)
}

// ExperimentExportChecksum computes the canonical SHA-256 over the export
// with checksum_sha256 omitted. encoding/json sorts map keys, so the digest is
// stable across processes.
func ExperimentExportChecksum(export ExperimentExport) (string, error) {
	export.ChecksumSHA256 = ""
	raw, err := json.Marshal(export)
	if err != nil {
		return "", fmt.Errorf("encode experiment export for checksum: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyExperimentExportChecksum recomputes the digest and rejects a tampered
// or incomplete export record.
func VerifyExperimentExportChecksum(export ExperimentExport) error {
	if export.Schema != ExperimentExportSchema {
		return fmt.Errorf("unsupported experiment export schema %q", export.Schema)
	}
	expected, err := ExperimentExportChecksum(export)
	if err != nil {
		return err
	}
	if export.ChecksumSHA256 == "" || export.ChecksumSHA256 != expected {
		return fmt.Errorf("experiment export checksum mismatch")
	}
	return nil
}

// ErrExperimentExists is returned when an import targets an id already stored
// in this service; imports never overwrite existing evidence.
var ErrExperimentExists = errors.New("benchmark experiment already exists")

// ErrExportConflict is returned when an imported record shares an id with an
// existing decision, feedback or trace row whose content differs.
var ErrExportConflict = errors.New("benchmark export conflicts with stored record")

// ImportExperimentResult summarizes one completed import.
type ImportExperimentResult struct {
	Imported       bool   `json:"imported"`
	ExperimentID   string `json:"experiment_id"`
	Status         string `json:"status"`
	Events         int    `json:"events"`
	Traces         int    `json:"traces"`
	TraceSummaries int    `json:"trace_summaries"`
	ChecksumSHA256 string `json:"checksum_sha256"`
}

// ImportExperiment validates a portable export and stores it idempotently
// into a fresh or compatible store. Existing experiment ids are always
// refused; shared decision/feedback/trace ids are skipped only when their
// stored JSON is byte-equivalent. The import is transactional when the database
// supports transactions.
func (s *Service) ImportExperiment(ctx context.Context, export ExperimentExport) (ImportExperimentResult, error) {
	if err := VerifyExperimentExportChecksum(export); err != nil {
		return ImportExperimentResult{}, err
	}
	if s.DB == nil {
		return ImportExperimentResult{}, fmt.Errorf("import requires a persistent benchmark store")
	}
	if s.Catalog.Version != 0 && export.CatalogVersion != s.Catalog.Version {
		return ImportExperimentResult{}, fmt.Errorf("export catalog version %d does not match local version %d", export.CatalogVersion, s.Catalog.Version)
	}
	exp := export.Experiment
	exp.ID = strings.TrimSpace(exp.ID)
	if exp.ID == "" || len(exp.ID) > 128 {
		return ImportExperimentResult{}, fmt.Errorf("export experiment id is required and must be at most 128 bytes")
	}
	if exp.Status == "" {
		exp.Status = "completed"
	}
	if exp.Status == "running" {
		exp.Status = "interrupted"
	}
	for index := range export.Events {
		event := &export.Events[index]
		if event.ExperimentID == "" {
			event.ExperimentID = exp.ID
		}
		if event.ExperimentID != exp.ID {
			return ImportExperimentResult{}, fmt.Errorf("export event %d belongs to experiment %q, not %q", index, event.ExperimentID, exp.ID)
		}
	}
	seenTrace := map[string]bool{}
	for index := range export.Traces {
		trace := &export.Traces[index]
		if trace.ExperimentID != exp.ID {
			return ImportExperimentResult{}, fmt.Errorf("export trace %d belongs to experiment %q, not %q", index, trace.ExperimentID, exp.ID)
		}
		if strings.TrimSpace(trace.ID) == "" || seenTrace[trace.ID] {
			return ImportExperimentResult{}, fmt.Errorf("export trace %d has an empty or duplicate id", index)
		}
		seenTrace[trace.ID] = true
	}
	requestJSON, err := json.Marshal(exp.Request)
	if err != nil {
		return ImportExperimentResult{}, fmt.Errorf("encode imported experiment request: %w", err)
	}
	expJSON, err := json.Marshal(exp)
	if err != nil {
		return ImportExperimentResult{}, fmt.Errorf("encode imported experiment: %w", err)
	}
	eventsJSON, err := json.Marshal(export.Events)
	if err != nil {
		return ImportExperimentResult{}, fmt.Errorf("encode imported events: %w", err)
	}
	now := s.Now().UTC()
	created := exp.StartedAt.UTC().Format(time.RFC3339Nano)
	if exp.StartedAt.IsZero() {
		created = now.Format(time.RFC3339Nano)
	}
	// The checksum covers the original record; the stored experiment may be
	// normalized (running -> interrupted), while the returned/event identity is
	// unchanged.
	result := ImportExperimentResult{
		Imported: true, ExperimentID: exp.ID, Status: exp.Status,
		Events: len(export.Events), Traces: len(export.Traces),
		TraceSummaries: len(export.TraceSummaries), ChecksumSHA256: export.ChecksumSHA256,
	}
	err = s.withBenchmarkTx(ctx, func(exec benchmarkTxExecutor) error {
		var existing string
		err := exec.QueryRowContext(ctx, `SELECT id FROM device_control_benchmark_experiments WHERE id=?`, exp.ID).Scan(&existing)
		if err == nil {
			return ErrExperimentExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check imported experiment: %w", err)
		}
		if _, err := exec.ExecContext(ctx, `INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, exp.Status, string(requestJSON), string(expJSON), string(eventsJSON), created, now.Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("store imported experiment: %w", err)
		}
		for _, trace := range export.Traces {
			payload, err := json.Marshal(trace)
			if err != nil {
				return fmt.Errorf("encode imported trace %s: %w", trace.ID, err)
			}
			var stored string
			err = exec.QueryRowContext(ctx, `SELECT trace_json FROM device_control_benchmark_traces WHERE id=?`, trace.ID).Scan(&stored)
			if err == nil {
				if stored != string(payload) {
					return fmt.Errorf("%w: trace %s already exists with different content", ErrExportConflict, trace.ID)
				}
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("check imported trace %s: %w", trace.ID, err)
			}
			createdAt := trace.CreatedAt.UTC().Format(time.RFC3339Nano)
			if trace.CreatedAt.IsZero() {
				createdAt = now.Format(time.RFC3339Nano)
			}
			if _, err := exec.ExecContext(ctx, `INSERT INTO device_control_benchmark_traces
				(id, experiment_id, benchmark_id, controller_id, trial, fixture, created_at, trace_json)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				trace.ID, trace.ExperimentID, trace.BenchmarkID, trace.ControllerID,
				trace.Trial, trace.Fixture, createdAt, string(payload)); err != nil {
				return fmt.Errorf("store imported trace %s: %w", trace.ID, err)
			}
		}
		if export.RouteDecision != nil {
			decision := *export.RouteDecision
			decision.DecisionID = strings.TrimSpace(decision.DecisionID)
			if decision.DecisionID == "" {
				return fmt.Errorf("imported route decision requires a decision_id")
			}
			payload, err := json.Marshal(decision)
			if err != nil {
				return fmt.Errorf("encode imported route decision: %w", err)
			}
			var stored string
			queryErr := exec.QueryRowContext(ctx, `SELECT decision_json FROM device_control_benchmark_route_decisions WHERE id=?`, decision.DecisionID).Scan(&stored)
			if queryErr == nil {
				if stored != string(payload) {
					return fmt.Errorf("%w: route decision %s already exists with different content", ErrExportConflict, decision.DecisionID)
				}
			} else if errors.Is(queryErr, sql.ErrNoRows) {
				evaluated := decision.EvaluatedAt.UTC().Format(time.RFC3339Nano)
				if decision.EvaluatedAt.IsZero() {
					evaluated = now.Format(time.RFC3339Nano)
				}
				if _, err := exec.ExecContext(ctx, `INSERT INTO device_control_benchmark_route_decisions
					(id, benchmark_id, policy_id, created_at, decision_json) VALUES (?, ?, ?, ?, ?)`,
					decision.DecisionID, decision.BenchmarkID, decision.PolicyID, evaluated, string(payload)); err != nil {
					return fmt.Errorf("store imported route decision: %w", err)
				}
			} else {
				return fmt.Errorf("check imported route decision: %w", queryErr)
			}
		}
		for _, feedback := range export.RouteFeedback {
			feedback.ID = strings.TrimSpace(feedback.ID)
			if feedback.ID == "" {
				return fmt.Errorf("imported route feedback requires an id")
			}
			payload, err := json.Marshal(feedback)
			if err != nil {
				return fmt.Errorf("encode imported route feedback: %w", err)
			}
			var stored string
			queryErr := exec.QueryRowContext(ctx, `SELECT feedback_json FROM device_control_benchmark_route_feedback WHERE id=?`, feedback.ID).Scan(&stored)
			if queryErr == nil {
				if stored != string(payload) {
					return fmt.Errorf("%w: route feedback %s already exists with different content", ErrExportConflict, feedback.ID)
				}
				continue
			}
			if !errors.Is(queryErr, sql.ErrNoRows) {
				return fmt.Errorf("check imported route feedback: %w", queryErr)
			}
			recordedAt := feedback.RecordedAt.UTC().Format(time.RFC3339Nano)
			if feedback.RecordedAt.IsZero() {
				recordedAt = now.Format(time.RFC3339Nano)
			}
			if _, err := exec.ExecContext(ctx, `INSERT INTO device_control_benchmark_route_feedback
				(id, benchmark_id, policy_id, task_set_id, decision_id, created_at, feedback_json) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				feedback.ID, feedback.BenchmarkID, feedback.PolicyID, feedback.TaskSetID, feedback.DecisionID, recordedAt, string(payload)); err != nil {
				return fmt.Errorf("store imported route feedback: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return ImportExperimentResult{}, err
	}
	return result, nil
}

type benchmarkTxExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) withBenchmarkTx(ctx context.Context, fn func(benchmarkTxExecutor) error) error {
	type beginner interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	}
	if starter, ok := s.DB.(beginner); ok {
		tx, err := starter.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	}
	return fn(s.DB)
}
