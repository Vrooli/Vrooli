package model_eval

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/searcheval"
)

// CandidateRequest is the stable, candidate-scoped evaluation identity passed
// from the optimization owner. It contains no prompt text.
type CandidateRequest struct {
	SchemaVersion          string            `json:"schema_version"`
	RunID                  string            `json:"run_id"`
	EvaluationID           string            `json:"evaluation_id"`
	SuiteID                string            `json:"suite_id"`
	CaseIDs                []string          `json:"case_ids"`
	CaseSetSHA256          string            `json:"case_set_sha256"`
	AcquisitionID          string            `json:"acquisition_receipt_id"`
	Artifacts              map[string]string `json:"candidate_artifact_sha256"`
	GatewayReadiness       json.RawMessage   `json:"gateway_readiness"`
	GatewayReadinessSHA256 string            `json:"gateway_readiness_sha256"`
}

type GateReceipt struct {
	RequestSHA256             string `json:"request_sha256"`
	CallerShapeEvidenceSHA256 string `json:"caller_shape_evidence_sha256"`
	Rights                    bool   `json:"rights"`
	Privacy                   bool   `json:"privacy"`
	Denominator               bool   `json:"denominator"`
	Quality                   bool   `json:"quality"`
	Capacity                  bool   `json:"capacity"`
	Disk                      bool   `json:"disk"`
	EvidenceID                string `json:"evidence_id"`
}

// GatewayCallerShape is the metadata-only fixed denominator for one exact
// policy-role/task-role/consumer tuple from Gateway's Search Hub-backed report.
type GatewayCallerShape struct {
	ShapeID       string   `json:"shape_id"`
	PolicyRole    string   `json:"policy_role"`
	TaskRole      string   `json:"task_role"`
	Consumer      string   `json:"consumer"`
	Cases         int      `json:"accepted_cases"`
	CaseIDs       []string `json:"case_ids"`
	CaseSetSHA256 string   `json:"case_set_sha256"`
}

// CandidateCallerShapeEvidence is the verified shape snapshot passed to the
// candidate readiness owner and retained in the durable evaluation receipt.
type CandidateCallerShapeEvidence struct {
	FixedDenominatorSetSHA256 string               `json:"fixed_denominator_set_sha256"`
	Shapes                    []GatewayCallerShape `json:"caller_shape_coverage"`
	SHA256                    string               `json:"caller_shape_evidence_sha256"`
}

type CandidateQualityReceipt struct {
	CandidateID    string `json:"candidate_id"`
	EvaluationID   string `json:"evaluation_id"`
	RequestSHA256  string `json:"request_sha256"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	SuiteID        string `json:"suite_id"`
	CaseSetSHA256  string `json:"case_set_sha256"`
	Denominator    int    `json:"denominator"`
	Succeeded      int    `json:"succeeded"`
	Failed         int    `json:"failed"`
	Refused        int    `json:"refused"`
	Unattempted    int    `json:"unattempted"`
	State          string `json:"state"`
}

type CandidateReceipt struct {
	RunID                  string                        `json:"run_id"`
	EvaluationID           string                        `json:"evaluation_id"`
	RequestSHA256          string                        `json:"request_sha256"`
	State                  string                        `json:"state"`
	FailureCode            string                        `json:"failure_code,omitempty"`
	Readiness              *GateReceipt                  `json:"readiness,omitempty"`
	GatewayReadiness       json.RawMessage               `json:"gateway_readiness,omitempty"`
	GatewayReadinessSHA256 string                        `json:"gateway_readiness_sha256,omitempty"`
	CallerShapeEvidence    *CandidateCallerShapeEvidence `json:"caller_shape_evidence,omitempty"`
	Candidates             []CandidateQualityReceipt     `json:"candidates,omitempty"`
	UpdatedAt              time.Time                     `json:"updated_at"`
}

type CandidateReadiness interface {
	Check(context.Context, CandidateRequest, string, CandidateCallerShapeEvidence) (GateReceipt, error)
}
type CandidateDispatcher interface {
	EvaluateCandidate(context.Context, CandidateRequest, string, string) (CandidateQualityReceipt, error)
}
type CandidateJournal interface {
	Begin(context.Context, CandidateRequest, string) (CandidateReceipt, bool, error)
	Save(context.Context, CandidateReceipt) error
}

// CandidateRunner validates a fixed request and binds every durable receipt to
// the same digest. A running record is replayed as recovery-required rather
// than redispatched after a crash, preventing duplicate model calls.
type CandidateRunner struct {
	Readiness  CandidateReadiness
	Dispatcher CandidateDispatcher
	Journal    CandidateJournal
	Now        func() time.Time
}

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidateCandidateRequest(r CandidateRequest) error {
	if r.SchemaVersion != "lm2-candidate-eval.v1" || strings.TrimSpace(r.RunID) == "" || r.EvaluationID != r.RunID+":evaluate" || strings.TrimSpace(r.AcquisitionID) == "" || strings.TrimSpace(r.SuiteID) == "" || len(r.CaseIDs) == 0 || len(r.Artifacts) == 0 || !sha256Pattern.MatchString(strings.ToLower(r.CaseSetSHA256)) {
		return errors.New("candidate evaluation identity is incomplete")
	}
	seen := map[string]bool{}
	for _, id := range r.CaseIDs {
		if strings.TrimSpace(id) == "" || seen[id] {
			return errors.New("fixed case identities are invalid")
		}
		seen[id] = true
	}
	// Case order is part of a paired evaluation's frozen assignment, so hash
	// the supplied order exactly as Program Runtime does.
	encoded, _ := json.Marshal(r.CaseIDs)
	sum := sha256.Sum256(encoded)
	if hex.EncodeToString(sum[:]) != strings.ToLower(r.CaseSetSHA256) {
		return errors.New("fixed case digest mismatch")
	}
	if len(r.GatewayReadiness) == 0 || !sha256Pattern.MatchString(strings.ToLower(r.GatewayReadinessSHA256)) {
		return errors.New("complete Gateway readiness report is missing")
	}
	var readiness gatewayReadinessProof
	if err := json.Unmarshal(r.GatewayReadiness, &readiness); err != nil || !readiness.complete() {
		return errors.New("Gateway readiness report is not complete and ready")
	}
	var readinessObject map[string]json.RawMessage
	if err := json.Unmarshal(r.GatewayReadiness, &readinessObject); err != nil || readinessObject == nil {
		return errors.New("Gateway readiness report is invalid")
	}
	canonicalReadiness, err := json.Marshal(readinessObject)
	if err != nil {
		return errors.New("Gateway readiness report is invalid")
	}
	readinessHash := sha256.Sum256(canonicalReadiness)
	if !strings.EqualFold(hex.EncodeToString(readinessHash[:]), r.GatewayReadinessSHA256) {
		return errors.New("Gateway readiness report digest mismatch")
	}
	for id, digest := range r.Artifacts {
		if strings.TrimSpace(id) == "" || !sha256Pattern.MatchString(strings.ToLower(digest)) {
			return errors.New("candidate artifact identity is invalid")
		}
	}
	// A candidate set is meaningful only when each identity names a distinct
	// acquired artifact. Otherwise a provider could return one arm's result for
	// multiple IDs and still satisfy the digest map.
	seenArtifacts := map[string]string{}
	for id, digest := range r.Artifacts {
		digest = strings.ToLower(digest)
		if prior, exists := seenArtifacts[digest]; exists {
			return fmt.Errorf("candidate artifacts %q and %q are identical", prior, id)
		}
		seenArtifacts[digest] = id
	}
	return nil
}

// gatewayReadinessProof deliberately mirrors the complete, metadata-only
// readiness fields that Gateway uses to gate model-eval. A ready boolean alone
// is not an admission proof: Agent Manager must reject truncated or synthetic
// reports before its own rights, privacy, denominator, quality, capacity and
// disk owners are consulted.
type gatewayReadinessProof struct {
	SchemaVersion              string                    `json:"schema_version"`
	Ready                      bool                      `json:"ready"`
	RegisteredSuites           int                       `json:"registered_suites"`
	RequiredRetrievalSuites    int                       `json:"required_retrieval_suites"`
	SuiteInventoryDeficit      int                       `json:"suite_inventory_deficit"`
	FixedDenominatorSetSHA256  string                    `json:"fixed_denominator_set_sha256"`
	MissingDenominatorIDs      []string                  `json:"missing_denominator_suite_ids"`
	InvalidDenominatorIDs      []string                  `json:"invalid_denominator_suite_ids"`
	MissingCorpusValidationIDs []string                  `json:"missing_corpus_validation_suite_ids"`
	InvalidCorpusValidationIDs []string                  `json:"invalid_corpus_validation_suite_ids"`
	MissingCoverageInventories []string                  `json:"missing_coverage_inventories"`
	CorpusValidation           []gatewayCorpusValidation `json:"corpus_validation"`
	RoleCoverage               []gatewayCoverage         `json:"role_coverage"`
	TaskRoleCoverage           []gatewayCoverage         `json:"task_role_coverage"`
	ConsumerCoverage           []gatewayCoverage         `json:"consumer_coverage"`
	CallerShapeCoverage        []gatewayCallerShape      `json:"caller_shape_coverage"`
	ObservedRuntimeModels      []gatewayRuntimeModel     `json:"observed_runtime_models"`
}

type gatewayCoverage struct {
	Role      string `json:"role"`
	Cases     int    `json:"accepted_cases"`
	Required  int    `json:"required_cases"`
	Deficient bool   `json:"deficient"`
}

type gatewayCorpusValidation struct {
	SuiteID string `json:"suite_id"`
}

type gatewayCallerShape struct {
	ShapeID       string   `json:"shape_id"`
	PolicyRole    string   `json:"policy_role"`
	TaskRole      string   `json:"task_role"`
	Consumer      string   `json:"consumer"`
	Cases         int      `json:"accepted_cases"`
	CaseIDs       []string `json:"case_ids"`
	CaseSetSHA256 string   `json:"case_set_sha256"`
}

type gatewayRuntimeModel struct {
	Scenario string `json:"scenario"`
}

func (r gatewayReadinessProof) complete() bool {
	if r.SchemaVersion != "1.0.0" || !r.Ready || r.RequiredRetrievalSuites < 35 ||
		r.RegisteredSuites < r.RequiredRetrievalSuites || r.SuiteInventoryDeficit != 0 ||
		!sha256Pattern.MatchString(strings.ToLower(r.FixedDenominatorSetSHA256)) ||
		len(r.MissingDenominatorIDs) != 0 || len(r.InvalidDenominatorIDs) != 0 ||
		len(r.MissingCorpusValidationIDs) != 0 || len(r.InvalidCorpusValidationIDs) != 0 ||
		r.MissingDenominatorIDs == nil || r.InvalidDenominatorIDs == nil || r.MissingCorpusValidationIDs == nil ||
		r.InvalidCorpusValidationIDs == nil || r.MissingCoverageInventories == nil ||
		r.CorpusValidation == nil || r.CallerShapeCoverage == nil || r.ObservedRuntimeModels == nil ||
		len(r.MissingCoverageInventories) != 0 || !completeGatewayCoverage(r.RoleCoverage) ||
		!completeGatewayCoverage(r.TaskRoleCoverage) || !completeGatewayCoverage(r.ConsumerCoverage) ||
		!completeGatewayCallerShapes(r.CallerShapeCoverage) {
		return false
	}
	return true
}

func completeGatewayCallerShapes(rows []gatewayCallerShape) bool {
	if len(rows) == 0 {
		return false
	}
	seenShapeIDs := map[string]bool{}
	seenCaseIDs := map[string]string{}
	previousShapeID := ""
	for _, row := range rows {
		if row.ShapeID == "" || row.PolicyRole == "" || row.TaskRole == "" || row.Consumer == "" ||
			strings.TrimSpace(row.PolicyRole) != row.PolicyRole || strings.TrimSpace(row.TaskRole) != row.TaskRole || strings.TrimSpace(row.Consumer) != row.Consumer ||
			row.ShapeID != GatewayCallerShapeID(row.PolicyRole, row.TaskRole, row.Consumer) ||
			row.Cases <= 0 || row.Cases != len(row.CaseIDs) || !sort.StringsAreSorted(row.CaseIDs) ||
			row.CaseSetSHA256 != searcheval.CaseIDsDigest(row.CaseIDs) || seenShapeIDs[row.ShapeID] ||
			previousShapeID != "" && row.ShapeID <= previousShapeID {
			return false
		}
		previousShapeID = row.ShapeID
		seenShapeIDs[row.ShapeID] = true
		for i, caseID := range row.CaseIDs {
			if strings.TrimSpace(caseID) == "" || i > 0 && row.CaseIDs[i-1] == caseID {
				return false
			}
			if priorShapeID, exists := seenCaseIDs[caseID]; exists && priorShapeID != row.ShapeID {
				return false
			}
			seenCaseIDs[caseID] = row.ShapeID
		}
	}
	return true
}

func GatewayCallerShapeID(policyRole, taskRole, consumer string) string {
	policyRole, taskRole, consumer = strings.TrimSpace(policyRole), strings.TrimSpace(taskRole), strings.TrimSpace(consumer)
	if policyRole == "" || taskRole == "" || consumer == "" {
		return ""
	}
	identity, _ := json.Marshal(struct {
		Version    string `json:"version"`
		PolicyRole string `json:"policy_role"`
		TaskRole   string `json:"task_role"`
		Consumer   string `json:"consumer"`
	}{"model-eval-caller-shape/v1", policyRole, taskRole, consumer})
	sum := sha256.Sum256(identity)
	return "caller-shape-v1-" + hex.EncodeToString(sum[:])
}

func gatewayCallerShapeEvidence(readinessRaw json.RawMessage) (CandidateCallerShapeEvidence, error) {
	var readiness gatewayReadinessProof
	if err := json.Unmarshal(readinessRaw, &readiness); err != nil || !readiness.complete() {
		return CandidateCallerShapeEvidence{}, errors.New("Gateway caller-shape evidence is incomplete or invalid")
	}
	evidence := CandidateCallerShapeEvidence{
		FixedDenominatorSetSHA256: strings.ToLower(readiness.FixedDenominatorSetSHA256),
		Shapes:                    make([]GatewayCallerShape, 0, len(readiness.CallerShapeCoverage)),
	}
	for _, row := range readiness.CallerShapeCoverage {
		evidence.Shapes = append(evidence.Shapes, GatewayCallerShape{
			ShapeID: row.ShapeID, PolicyRole: row.PolicyRole, TaskRole: row.TaskRole, Consumer: row.Consumer,
			Cases: row.Cases, CaseIDs: append([]string(nil), row.CaseIDs...), CaseSetSHA256: strings.ToLower(row.CaseSetSHA256),
		})
	}
	unsigned, err := json.Marshal(struct {
		FixedDenominatorSetSHA256 string               `json:"fixed_denominator_set_sha256"`
		Shapes                    []GatewayCallerShape `json:"caller_shape_coverage"`
	}{evidence.FixedDenominatorSetSHA256, evidence.Shapes})
	if err != nil {
		return CandidateCallerShapeEvidence{}, errors.New("encode Gateway caller-shape evidence")
	}
	sum := sha256.Sum256(unsigned)
	evidence.SHA256 = hex.EncodeToString(sum[:])
	return evidence, nil
}

func completeGatewayCoverage(rows []gatewayCoverage) bool {
	if len(rows) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if strings.TrimSpace(row.Role) == "" || seen[row.Role] || row.Required < 20 || row.Cases < row.Required || row.Deficient {
			return false
		}
		seen[row.Role] = true
	}
	return true
}

func CandidateRequestDigest(r CandidateRequest) (string, error) {
	if err := ValidateCandidateRequest(r); err != nil {
		return "", err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (r CandidateRunner) Execute(ctx context.Context, req CandidateRequest) (CandidateReceipt, error) {
	digest, err := CandidateRequestDigest(req)
	if err != nil {
		return CandidateReceipt{}, err
	}
	shapeEvidence, err := gatewayCallerShapeEvidence(req.GatewayReadiness)
	if err != nil {
		return CandidateReceipt{}, err
	}
	if r.Journal == nil {
		return CandidateReceipt{}, errors.New("candidate evaluation journal unavailable")
	}
	receipt, replay, err := r.Journal.Begin(ctx, req, digest)
	if err != nil {
		return CandidateReceipt{}, err
	}
	if replay {
		if receipt.State == "running" {
			receipt.State = "recovery_required"
			receipt.FailureCode = "dispatch_outcome_unknown_no_automatic_retry"
		}
		return receipt, nil
	}
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now().UTC()
	}
	receipt = CandidateReceipt{RunID: req.RunID, EvaluationID: req.EvaluationID, RequestSHA256: digest, State: "refused", GatewayReadiness: append(json.RawMessage(nil), req.GatewayReadiness...), GatewayReadinessSHA256: strings.ToLower(req.GatewayReadinessSHA256), CallerShapeEvidence: &shapeEvidence, UpdatedAt: now}
	if r.Readiness == nil {
		receipt.FailureCode = "readiness_owner_unavailable"
		return receipt, errors.Join(errors.New("candidate readiness unavailable"), r.Journal.Save(ctx, receipt))
	}
	gate, err := r.Readiness.Check(ctx, req, digest, shapeEvidence)
	if err != nil || gate.RequestSHA256 != digest || gate.CallerShapeEvidenceSHA256 != shapeEvidence.SHA256 || gate.EvidenceID == "" || !gate.Rights || !gate.Privacy || !gate.Denominator || !gate.Quality || !gate.Capacity || !gate.Disk {
		receipt.FailureCode = "candidate_evidence_incomplete_or_mismatched"
		return receipt, errors.Join(errors.New("candidate evidence incomplete or mismatched; dispatch refused"), r.Journal.Save(ctx, receipt))
	}
	receipt.Readiness = &gate
	if r.Dispatcher == nil {
		receipt.FailureCode = "candidate_dispatch_owner_unavailable"
		return receipt, errors.Join(errors.New("candidate dispatcher unavailable; dispatch refused"), r.Journal.Save(ctx, receipt))
	}
	receipt.State = "running"
	receipt.FailureCode = ""
	if err := r.Journal.Save(ctx, receipt); err != nil {
		receipt.State = "refused"
		receipt.FailureCode = "candidate_journal_unavailable_before_dispatch"
		return receipt, fmt.Errorf("candidate dispatch refused because recovery receipt could not be saved: %w", err)
	}
	ids := make([]string, 0, len(req.Artifacts))
	for id := range req.Artifacts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		q, e := r.Dispatcher.EvaluateCandidate(ctx, req, id, strings.ToLower(req.Artifacts[id]))
		if e != nil || q.CandidateID != id || q.EvaluationID != req.EvaluationID || q.RequestSHA256 != digest || q.ArtifactSHA256 != strings.ToLower(req.Artifacts[id]) || q.SuiteID != req.SuiteID || q.CaseSetSHA256 != strings.ToLower(req.CaseSetSHA256) || q.Denominator != len(req.CaseIDs) || q.Succeeded < 0 || q.Failed < 0 || q.Refused < 0 || q.Unattempted < 0 || q.Succeeded+q.Failed+q.Refused+q.Unattempted != q.Denominator || strings.TrimSpace(q.State) == "" {
			receipt.State = "failed"
			receipt.FailureCode = "candidate_quality_receipt_invalid"
			receipt.UpdatedAt = now
			if saveErr := r.Journal.Save(ctx, receipt); saveErr != nil {
				return receipt, errors.Join(fmt.Errorf("candidate quality receipt invalid for %s", id), saveErr)
			}
			return receipt, fmt.Errorf("candidate quality receipt invalid for %s", id)
		}
		receipt.Candidates = append(receipt.Candidates, q)
		receipt.UpdatedAt = now
		if err := r.Journal.Save(ctx, receipt); err != nil {
			// The candidate call may have completed. Keep the durable row in
			// running/recovery-required state and never advance to another arm.
			return receipt, fmt.Errorf("candidate result could not be durably recorded after dispatch: %w", err)
		}
	}
	// This state describes execution completion; per-candidate State and outcome
	// counts carry quality pass/fail. Program Runtime requires the owner run to
	// have completed before it evaluates each candidate's quality outcome.
	receipt.State = "succeeded"
	receipt.UpdatedAt = now
	if err := r.Journal.Save(ctx, receipt); err != nil {
		return receipt, fmt.Errorf("completed candidate receipt could not be persisted: %w", err)
	}
	return receipt, nil
}

// SQLiteCandidateJournal provides durable request-keyed replay and refuses
// evaluation identity reuse with changed request bytes.
type SQLiteCandidateJournal struct{ DB *sql.DB }

func (j SQLiteCandidateJournal) Ensure(ctx context.Context) error {
	if j.DB == nil {
		return errors.New("journal database unavailable")
	}
	_, err := j.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS lm2_candidate_eval_receipts (evaluation_id TEXT PRIMARY KEY, request_sha256 TEXT NOT NULL, receipt_json TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	return err
}

func (j SQLiteCandidateJournal) Begin(ctx context.Context, req CandidateRequest, digest string) (CandidateReceipt, bool, error) {
	if err := j.Ensure(ctx); err != nil {
		return CandidateReceipt{}, false, err
	}
	data, _ := j.DB.QueryContext(ctx, `SELECT request_sha256, receipt_json FROM lm2_candidate_eval_receipts WHERE evaluation_id=?`, req.EvaluationID)
	defer data.Close()
	if data.Next() {
		var old string
		var raw string
		if err := data.Scan(&old, &raw); err != nil {
			return CandidateReceipt{}, false, err
		}
		if old != digest {
			return CandidateReceipt{}, false, errors.New("evaluation identity reused with changed request digest")
		}
		var rec CandidateReceipt
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return CandidateReceipt{}, false, err
		}
		return rec, true, nil
	}
	rec := CandidateReceipt{RunID: req.RunID, EvaluationID: req.EvaluationID, RequestSHA256: digest, State: "running", UpdatedAt: time.Now().UTC()}
	raw, _ := json.Marshal(rec)
	_, err := j.DB.ExecContext(ctx, `INSERT INTO lm2_candidate_eval_receipts(evaluation_id,request_sha256,receipt_json,updated_at) VALUES(?,?,?,?)`, req.EvaluationID, digest, string(raw), rec.UpdatedAt.Format(time.RFC3339Nano))
	return rec, false, err
}

func (j SQLiteCandidateJournal) Save(ctx context.Context, rec CandidateReceipt) error {
	if j.DB == nil {
		return errors.New("journal database unavailable")
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	res, err := j.DB.ExecContext(ctx, `UPDATE lm2_candidate_eval_receipts SET receipt_json=?,updated_at=? WHERE evaluation_id=? AND request_sha256=?`, string(raw), rec.UpdatedAt.Format(time.RFC3339Nano), rec.EvaluationID, rec.RequestSHA256)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return errors.New("candidate receipt identity disappeared or changed")
	}
	return nil
}
