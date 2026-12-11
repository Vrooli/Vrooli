package learningruns

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	repo     *Repository
	runtime  ProgramRuntime
	now      func() time.Time
	mu       sync.Mutex
	inflight map[string]bool
}

func NewService(repo *Repository, runtime ProgramRuntime, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, runtime: runtime, now: now, inflight: map[string]bool{}}
}

func validate(in Input) error {
	if strings.TrimSpace(in.RequestID) == "" || len(in.RequestID) > 128 || strings.ContainsAny(in.RequestID, "\r\n\x00") {
		return ErrInvalid
	}
	for _, s := range []string{in.Target, in.WorkflowID, in.DeviceID, in.ContextKey, in.FlowID} {
		if strings.TrimSpace(s) == "" || len(s) > 512 || strings.ContainsAny(s, "\r\n\x00") {
			return ErrInvalid
		}
	}
	if in.WorkflowVersion < 1 || in.FlowVersion < 1 {
		return ErrInvalid
	}
	return nil
}

func (s *Service) Start(ctx context.Context, actor string, input Input) (Record, error) {
	if strings.TrimSpace(actor) == "" {
		return Record{}, ErrInvalid
	}
	if err := validate(input); err != nil {
		return Record{}, err
	}
	input.RequestID = strings.TrimSpace(input.RequestID)
	canonical, err := json.Marshal(input)
	if err != nil {
		return Record{}, err
	}
	digest := sha256.Sum256(canonical)
	now := s.now().UTC().Format(time.RFC3339Nano)
	rec, created, err := s.repo.Create(ctx, Record{ID: uuid.NewString(), Actor: actor, RequestID: input.RequestID, IntentDigest: hex.EncodeToString(digest[:]), IntentJSON: string(canonical), Status: "admitting", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return Record{}, err
	}
	if created || rec.Status == "admitting" || rec.Status == "running" || rec.Status == "unknown" || rec.Status == "processing" {
		s.reconcileAndLaunch(rec)
	}
	return rec, nil
}

func (s *Service) Get(ctx context.Context, actor, id string) (Record, error) {
	rec, err := s.repo.ByID(ctx, actor, id)
	if err != nil {
		return Record{}, err
	}
	if rec.Status == "admitting" || rec.Status == "running" || rec.Status == "unknown" || rec.Status == "processing" {
		s.reconcileAndLaunch(rec)
	}
	return rec, nil
}

func (s *Service) reconcileAndLaunch(rec Record) {
	s.mu.Lock()
	if s.inflight[rec.ID] {
		s.mu.Unlock()
		return
	}
	s.inflight[rec.ID] = true
	s.mu.Unlock()
	go func() {
		defer func() { s.mu.Lock(); delete(s.inflight, rec.ID); s.mu.Unlock() }()
		s.run(context.Background(), rec)
	}()
}

func (s *Service) run(parent context.Context, rec Record) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
	defer cancel()
	var input Input
	if json.Unmarshal([]byte(rec.IntentJSON), &input) != nil {
		s.fail(rec, "stored request is invalid")
		return
	}
	key := "portal-learning:" + rec.ID + ":task"
	deadline := s.admissionDeadline(rec)
	programDone := false
	program, found, err := s.runtime.DeclaredExecution(ctx, TaskProgram, key)
	if err != nil {
		s.keepPending(rec, "admission receipt unavailable")
		return
	}
	if !found {
		digest := rec.ProgramDigest
		if digest == "" {
			digest, err = s.runtime.Digest(ctx, TaskProgram)
			if err != nil || digest == "" {
				s.keepPending(rec, "declared task contract unavailable")
				return
			}
			digest, err = s.repo.PinDigest(ctx, rec.ID, rec.Actor, digest, false)
			if err != nil || digest == "" {
				s.keepPending(rec, "declared task digest could not be pinned")
				return
			}
		}
		rec.ProgramDigest = digest
		program, programDone, err = s.runtime.RunDeclared(ctx, TaskProgram, digest, key, deadline, map[string]any{
			"target": input.Target, "workflow_id": input.WorkflowID, "workflow_version": input.WorkflowVersion,
			"device_id": input.DeviceID, "context_key": input.ContextKey, "flow_id": input.FlowID,
			"flow_version": input.FlowVersion, "actor": rec.Actor,
		})
		if err != nil { // The call can have been accepted before transport failed. Reconcile the same key only.
			program, found, err = s.runtime.DeclaredExecution(ctx, TaskProgram, key)
			if err != nil || !found {
				s.keepPending(rec, "task admission outcome unknown; exact key retained for reconciliation")
				return
			}
		}
	}
	if program.ID == "" {
		s.keepPending(rec, "runtime receipt has no program id")
		return
	}
	if rec.ProgramDigest == "" && program.Digest != "" {
		rec.ProgramDigest, _ = s.repo.PinDigest(ctx, rec.ID, rec.Actor, program.Digest, false)
	}
	rec.ProgramID = program.ID
	rec.Status = "running"
	_ = s.repo.Update(ctx, rec)
	if !programDone && !terminal(program.Status) {
		program, programDone, err = s.runtime.Wait(ctx, program.ID)
		if err != nil || !programDone {
			s.keepPending(rec, "task completion is unknown; exact program id retained")
			return
		}
	}
	if program.ID == "" {
		program.ID = rec.ProgramID
	}
	s.buildAndStore(ctx, rec, input, program)
}

func terminal(status string) bool {
	s := strings.ToUpper(status)
	return strings.Contains(s, "SUCCEEDED") || strings.Contains(s, "FAILED") || strings.Contains(s, "CANCELLED")
}

func (s *Service) admissionDeadline(rec Record) string {
	created, err := time.Parse(time.RFC3339Nano, rec.CreatedAt)
	if err != nil {
		created = s.now().UTC()
	}
	return created.Add(24 * time.Hour).Format(time.RFC3339)
}

func (s *Service) buildAndStore(ctx context.Context, rec Record, input Input, task Program) {
	env := map[string]any{}
	_ = json.Unmarshal([]byte(task.Stdout), &env)
	signals, _ := env["signals"].(map[string]any)
	result, _ := signals["result"].(map[string]any)
	identity, _ := result["identity"].(map[string]any)
	assertions, _ := result["assertions"].(map[string]any)
	browser, _ := result["browser"].(map[string]any)
	desktop, _ := result["desktop"].(map[string]any)
	unknown := []string{}
	learning := map[string]any{}
	if task.Learning != "" {
		_ = json.Unmarshal([]byte(task.Learning), &learning)
	}
	status := stringField(env, "status")
	contextKey := stringField(identity, "context_key")
	if contextKey == "" {
		unknown = append(unknown, "pinned context identity missing from Program Runtime result")
	}
	comparison := map[string]any{}
	baselineFrom, baselineTo, currentFrom, currentTo, windowsFound := persistedWindows(rec.ReportJSON)
	currentEndTime := s.now().UTC()
	currentStartTime := currentEndTime.Add(-7 * 24 * time.Hour)
	baselineEndTime := currentStartTime
	baselineStartTime := baselineEndTime.Add(-7 * 24 * time.Hour)
	if !windowsFound {
		baselineFrom, baselineTo = baselineStartTime.Format(time.RFC3339), baselineEndTime.Format(time.RFC3339)
		currentFrom, currentTo = currentStartTime.Format(time.RFC3339), currentEndTime.Format(time.RFC3339)
	}
	measurements := learningMeasurements(learning)
	ownerReceipts := map[string]any{
		"browser": map[string]any{"execution_id": browser["execution_id"], "workflow_id": browser["workflow_id"], "workflow_version": browser["workflow_version"], "status": browser["status"]},
		"desktop": map[string]any{"run_id": desktop["run_id"], "flow_id": desktop["flow_id"], "flow_version": desktop["flow_version"], "device_id": desktop["device_id"], "context_key": desktop["context_key"], "status": desktop["status"]},
	}
	run := map[string]any{
		"task_id": learning["task_id"], "attempt_id": learning["attempt_id"], "program_id": task.ID, "program_digest": task.Digest,
		"provenance": "operator", "acceptance_id": identity["acceptance_id"], "acceptance_version": identity["acceptance_version"],
		"acceptance_digest": identity["acceptance_digest"], "context_key": contextKey, "identity": identity,
		"outcome": status, "owner_receipts": ownerReceipts, "assertions": assertions, "errors": array(env["errors"]), "learning_receipt": learning,
	}
	baselinePending := Comparison{Status: "unknown", From: baselineFrom, To: baselineTo, Unknown: "comparison pending"}
	currentPending := Comparison{Status: "unknown", From: currentFrom, To: currentTo, Unknown: "comparison pending"}
	stage := Envelope{ReportID: rec.ID, Status: "processing", Report: Report{Run: run, Measurements: measurements, Comparison: comparisonReport(baselinePending, currentPending), Unknown: unknown}}
	stageBytes, _ := json.Marshal(stage)
	rec.ReportJSON, rec.Status, rec.ProgramID = string(stageBytes), "processing", task.ID
	stored, staged, err := s.repo.PersistStage(ctx, rec)
	if err != nil {
		s.keepPending(rec, "comparison window stage could not be persisted")
		return
	}
	if !staged {
		if stored.Status == "complete" || stored.Status == "partial" || stored.Status == "failed" {
			return
		}
		rec = stored
		bf, bt, cf, ct, ok := persistedWindows(rec.ReportJSON)
		if !ok {
			s.keepPending(rec, "comparison windows are unavailable for reconciliation")
			return
		}
		baselineFrom, baselineTo, currentFrom, currentTo = bf, bt, cf, ct
	}
	if contextKey != "" {
		baseline := s.compare(ctx, &rec, "baseline", baselineFrom, baselineTo, contextKey)
		current := s.compare(ctx, &rec, "current", currentFrom, currentTo, contextKey)
		comparison = comparisonReport(baseline, current)
	} else {
		unknown = append(unknown, "learning comparison unavailable without producer-derived context key")
		baseline := Comparison{Status: "unknown", From: baselineFrom, To: baselineTo, Unknown: "producer context key unavailable"}
		current := Comparison{Status: "unknown", From: currentFrom, To: currentTo, Unknown: "producer context key unavailable"}
		comparison = comparisonReport(baseline, current)
	}
	if stringField(browser, "execution_id") == "" {
		unknown = append(unknown, "browser owner receipt unavailable")
	}
	if stringField(desktop, "run_id") == "" {
		unknown = append(unknown, "device owner receipt unavailable")
	}
	if assertions == nil {
		unknown = append(unknown, "assertion integrity was not returned by the task evaluator")
	}
	reportStatus := "partial"
	if status == "ok" && stringField(browser, "execution_id") != "" && stringField(desktop, "run_id") != "" && assertions != nil {
		reportStatus = "complete"
	}
	report := Report{Run: run, Measurements: measurements, Comparison: comparison, Unknown: unknown}
	envelope := Envelope{ReportID: rec.ID, Status: reportStatus, Report: report}
	data, err := json.Marshal(envelope)
	if err != nil {
		s.fail(rec, "learning report could not be serialized")
		return
	}
	rec.ReportJSON = string(data)
	rec.Status = reportStatus
	rec.ProgramID = task.ID
	_ = s.repo.Update(ctx, rec)
}

func learningMeasurements(receipt map[string]any) map[string]any {
	measurements, _ := receipt["measurements"].(map[string]any)
	if measurements == nil {
		for _, raw := range array(receipt["attempts"]) {
			attempt, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if receiptID := stringField(receipt, "attempt_id"); receiptID == "" || stringField(attempt, "attempt_id") == receiptID {
				measurements = attempt
				break
			}
		}
	}
	out := map[string]any{"first_action_at": nil, "first_action_seconds": nil, "tool_round_trips": nil, "visual_reasoning_calls": nil, "reused_workflow": nil, "assertions_required": nil, "assertions_completed": nil}
	for key := range out {
		if value, ok := measurements[key]; ok {
			out[key] = value
		}
	}
	return out
}

func persistedWindows(raw string) (string, string, string, string, bool) {
	var envelope map[string]any
	if json.Unmarshal([]byte(raw), &envelope) != nil {
		return "", "", "", "", false
	}
	report, _ := envelope["report"].(map[string]any)
	comparison, _ := report["comparison"].(map[string]any)
	baseline, _ := comparison["baseline"].(map[string]any)
	current, _ := comparison["current"].(map[string]any)
	baseWindow, _ := baseline["window"].(map[string]any)
	currentWindow, _ := current["window"].(map[string]any)
	bf, bt := stringField(baseWindow, "from"), stringField(baseWindow, "to")
	cf, ct := stringField(currentWindow, "from"), stringField(currentWindow, "to")
	return bf, bt, cf, ct, bf != "" && bt != "" && cf != "" && ct != ""
}

func PendingReport() Report {
	return Report{
		Run:          map[string]any{"outcome": "unknown", "owner_receipts": map[string]any{"browser": nil, "desktop": nil}, "assertions": nil, "errors": []any{}},
		Measurements: learningMeasurements(map[string]any{}),
		Comparison:   map[string]any{"baseline": map[string]any{"status": "unknown", "window": nil, "cohorts": []any{}, "denominators": map[string]any{}}, "current": map[string]any{"status": "unknown", "window": nil, "cohorts": []any{}, "denominators": map[string]any{}}, "reliability": map[string]any{"status": "unknown", "reliable": nil}, "assertion_integrity": map[string]any{"status": "unknown", "regressed": nil}, "truncated": nil},
		Unknown:      []string{"Program Runtime outcome and owner receipts are being reconciled"},
	}
}

func comparisonReport(baseline, current Comparison) map[string]any {
	base := comparisonWindow(baseline)
	curr := comparisonWindow(current)
	status := "unavailable"
	if baseline.Status == "ok" && current.Status == "ok" {
		status = "available"
	}
	baseIntegrity := rowByName(baseline.Rows, "assertion-integrity")
	currIntegrity := rowByName(current.Rows, "assertion-integrity")
	integrityStatus, regressed := assertionIntegrityState(baseIntegrity, currIntegrity)
	return map[string]any{"baseline": base, "current": curr, "reliability": map[string]any{"status": status, "baseline": baseline.Reliability, "current": current.Reliability, "reason": firstNonempty(baseline.Unknown, current.Unknown)}, "assertion_integrity": map[string]any{"status": integrityStatus, "baseline": baseIntegrity, "current": currIntegrity, "regressed": regressed, "reason": firstNonempty(baseline.Unknown, current.Unknown)}, "truncated": truncationState(baseline.Reliability, current.Reliability)}
}

func comparisonWindow(c Comparison) map[string]any {
	denominators := map[string]any{}
	for _, raw := range c.Rows {
		row, _ := raw.(map[string]any)
		reading, _ := row["reading"].(map[string]any)
		if reading != nil {
			denominators[stringField(row, "row")] = map[string]any{"eligible_attempts": reading["eligible_attempts"], "cohorts": len(array(reading["cohorts"]))}
		}
	}
	for _, rawRow := range c.Rows {
		row, _ := rawRow.(map[string]any)
		reading, _ := row["reading"].(map[string]any)
		if reading == nil {
			continue
		}
		cohorts := array(reading["cohorts"])
		counters := map[string]string{"first_action_at": "firstActionSamples", "tool_round_trips": "toolRoundTripSamples", "visual_reasoning_calls": "visualReasoningSamples", "reused_workflow": "reuseSamples", "assertions_required": "assertionsRequiredSamples", "assertions_completed": "assertionsCompletedSamples"}
		for metric, counter := range counters {
			var total float64
			known := false
			for _, rawCohort := range cohorts {
				cohort, ok := rawCohort.(map[string]any)
				if !ok {
					continue
				}
				if value, ok := cohort[counter].(float64); ok {
					total += value
					known = true
				}
			}
			if known {
				denominators[metric] = total
			}
		}
	}
	return map[string]any{"window": map[string]any{"from": c.From, "to": c.To}, "cohorts": c.Rows, "denominators": denominators, "status": c.Status, "unknown": c.Unknown}
}
func rowByName(rows []any, name string) any {
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok && stringField(row, "row") == name {
			return row
		}
	}
	return nil
}
func firstNonempty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func truncationState(reliability ...map[string]any) any {
	known := false
	for _, m := range reliability {
		for _, key := range []string{"truncated", "cohorts_truncated"} {
			if v, ok := m[key].(bool); ok {
				known = true
				if v {
					return true
				}
			}
		}
	}
	if !known {
		return nil
	}
	return false
}

func assertionIntegrityState(baseline, current any) (string, any) {
	_, baseMeasured := assertionCohortState(baseline)
	currentRegression, currentMeasured := assertionCohortState(current)
	if !baseMeasured || !currentMeasured {
		return "unmeasured", nil
	}
	return "measured", currentRegression
}

func assertionCohortState(value any) (bool, bool) {
	row, ok := value.(map[string]any)
	if !ok {
		return false, false
	}
	reading, ok := row["reading"].(map[string]any)
	if !ok {
		return false, false
	}
	cohorts := array(reading["cohorts"])
	if len(cohorts) == 0 {
		return false, false
	}
	regressed, measured := false, false
	for _, raw := range cohorts {
		cohort, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch stringField(cohort, "integrity") {
		case "regression":
			regressed, measured = true, true
		case "measured":
			measured = true
		}
	}
	return regressed, measured
}

func (s *Service) compare(ctx context.Context, rec *Record, label, from, to, contextKey string) Comparison {
	key := fmt.Sprintf("portal-learning:%s:%s", rec.ID, label)
	digest := rec.ComparisonDigest
	var err error
	if digest == "" {
		digest, err = s.runtime.Digest(ctx, MeasureProgram)
		if err != nil || digest == "" {
			return Comparison{Status: "unavailable", From: from, To: to, Unknown: "declared Memory comparison contract unavailable"}
		}
		digest, err = s.repo.PinDigest(ctx, rec.ID, rec.Actor, digest, true)
		if err != nil || digest == "" {
			return Comparison{Status: "unknown", From: from, To: to, Unknown: "declared Memory comparison digest could not be pinned"}
		}
		rec.ComparisonDigest = digest
	}
	p, terminal, err := s.runtime.RunDeclared(ctx, MeasureProgram, digest, key, s.admissionDeadline(*rec), map[string]any{
		"scope": "portal-usage", "from": from, "to": to, "operation": "portal.do-task", "context_key": contextKey, "cohort_limit": 10,
	})
	if err != nil {
		return Comparison{Status: "unknown", From: from, To: to, Unknown: "Memory comparison admission unresolved"}
	}
	if !terminal {
		p, terminal, err = s.runtime.Wait(ctx, p.ID)
		if err != nil || !terminal {
			return Comparison{Status: "unknown", From: from, To: to, Unknown: "Memory comparison completion unknown"}
		}
	}
	var env map[string]any
	_ = json.Unmarshal([]byte(p.Stdout), &env)
	signals, _ := env["signals"].(map[string]any)
	rows := array(signals["rows"])
	reliability, _ := signals["reliability"].(map[string]any)
	status := stringField(env, "status")
	if len(env) == 0 {
		return Comparison{Status: "unknown", From: from, To: to, Unknown: "Memory comparison response unavailable"}
	}
	return Comparison{Status: status, From: from, To: to, Rows: rows, Reliability: reliability}
}

func array(v any) []any {
	a, _ := v.([]any)
	if a == nil {
		return []any{}
	}
	return a
}
func stringField(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}
func (s *Service) keepPending(rec Record, why string) {
	rec.Status = "unknown"
	_ = s.repo.Update(context.Background(), rec)
	_ = why
}
func (s *Service) fail(rec Record, why string) {
	rec.Status = "failed"
	failure := map[string]any{"code": "internal", "message": why}
	envelope := Envelope{ReportID: rec.ID, Status: "failed", Report: Report{Run: map[string]any{"outcome": "unknown", "errors": []any{failure}}, Measurements: learningMeasurements(map[string]any{}), Comparison: PendingReport().Comparison, Unknown: []string{why}}}
	data, _ := json.Marshal(envelope)
	rec.ReportJSON = string(data)
	_ = s.repo.Update(context.Background(), rec)
}
