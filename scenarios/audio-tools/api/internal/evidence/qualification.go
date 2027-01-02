package evidence

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DictationPolicy governs automatic local software routing only. It does not
// represent corpus, platform or commercial qualification.
type DictationPolicy struct {
	MinComparisons int `json:"min_comparisons"`
	MaxAgeDays     int `json:"max_age_days"`
}

const DictationScope = "fixed_reference"

// Qualification binds the exact readings, source, rule and executing worker.
// A rollback retains the receipt and all diagnostic rows.
type Qualification struct {
	Mode             string `json:"execution_backend"`
	ComparisonSHA256 string `json:"comparison_sha256"`
	Scope            string `json:"scope"`
	RouteID          string `json:"route_id"`
	Version          string `json:"version"`
	Platform         string `json:"platform"`
	Condition        string `json:"condition"`
	ResultSHA256     string `json:"result_sha256"`
	CohortSHA256     string `json:"cohort_sha256"`
	EvidenceSHA256   string `json:"evidence_sha256"`
	RuleSHA256       string `json:"rule_sha256"`
	SensorsSHA256    string `json:"sensors_sha256"`
	BaseModel        string `json:"base_model"`
	ModelSHA256      string `json:"model_sha256"`
	RuntimeSHA256    string `json:"runtime_sha256"`
	ContractSHA256   string `json:"serving_contract_sha256,omitempty"`
	Comparisons      int    `json:"comparisons"`
	Revoked          string `json:"revoked,omitempty"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (q Qualification) validate(ev RouteEvidence, policy DictationPolicy) error {
	if q.Revoked != "" {
		return fmt.Errorf("qualification_revoked:%s", q.Revoked)
	}
	if (q.Condition == "cpu" && q.Mode != "cpu") || (q.Condition == "gpu" && !slices.Contains([]string{"cuda", "vulkan", "rocm", "metal"}, q.Mode)) {
		return errors.New("unverified_execution_backend")
	}
	if q.Scope != DictationScope || q.RouteID != ev.RouteID || q.Platform != ev.Platform || q.Condition != ev.Condition ||
		(q.Condition != "cpu" && q.Condition != "gpu") || q.Comparisons < policy.MinComparisons || q.Comparisons != len(ev.Takes) {
		return errors.New("qualification_cell_or_cohort_mismatch")
	}
	for _, hash := range []string{q.ModelSHA256, q.RuntimeSHA256, q.CohortSHA256, q.ComparisonSHA256, q.ResultSHA256} {
		if raw, err := hex.DecodeString(hash); err != nil || len(raw) != sha256.Size {
			return errors.New("invalid_qualification_digest")
		}
	}
	if q.RuleSHA256 != RuleSHA256() || q.SensorsSHA256 != digest(sensorsJSON) {
		return errors.New("stale_qualification_policy")
	}
	if contract, ok := DefaultServingRoutes().Resolve(q.RouteID); ok {
		if q.ContractSHA256 != contract.SHA256() || contract.Version != q.Version || contract.BaseModel != q.BaseModel {
			return errors.New("stale_serving_contract")
		}
	} else if q.RouteID != q.BaseModel || q.ContractSHA256 != "" {
		return errors.New("unknown_serving_contract")
	}
	now := time.Now()
	earliest := now.AddDate(0, 0, -policy.MaxAgeDays)
	for _, tr := range ev.Takes {
		if tr.CaseKey == "" || tr.Take.Metadata["completed"] != true || tr.Take.Metadata["candidate_version"] != q.Version {
			return errors.New("incomplete_qualification_measurement")
		}
		observed, err := time.Parse(time.RFC3339Nano, tr.Take.CreatedAt)
		if err != nil || observed.After(now) || observed.Before(earliest) {
			return errors.New("stale_qualification_measurement")
		}
	}
	raw, err := json.Marshal(ev.Takes)
	if err != nil || digest(raw) != q.EvidenceSHA256 {
		return errors.New("stale_qualification_evidence")
	}
	return nil
}

// ListQualifications includes revocations for audit and restart recovery.
func (s reader) ListQualifications(ctx context.Context, platform, condition string) ([]Qualification, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT result_sha256,route_id,platform,condition,receipt_json,revoked FROM evidence_dictation_qualifications
        WHERE (?='' OR platform=?) AND (?='' OR condition=?) ORDER BY rowid`, platform, platform, condition, condition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Qualification
	for rows.Next() {
		var id, route, p, c, raw, revoked string
		var q Qualification
		if err := rows.Scan(&id, &route, &p, &c, &raw, &revoked); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &q) != nil || q.ResultSHA256 != id || q.RouteID != route || q.Platform != p || q.Condition != c {
			return nil, errors.New("invalid dictation qualification row")
		}
		q.Revoked = revoked
		out = append(out, q)
	}
	return out, rows.Err()
}

// InstallQualification publishes a verified route from a locked read-only
// snapshot. Copy only that route, preserving unrelated running experiments.
// Readers see either the entire new cohort or the previous decision.
func (s *Store) InstallQualification(ctx context.Context, source *sql.DB, q Qualification) (Qualification, error) {
	fail := func(err error) (Qualification, error) { return Qualification{}, err }
	find := func(r reader) (RouteEvidence, error) {
		rows, err := r.RouteEvidence(ctx, JobDictate, q.Platform, q.Condition)
		if err != nil {
			return RouteEvidence{}, err
		}
		for _, ev := range rows {
			if ev.RouteID == q.RouteID {
				return ev, nil
			}
		}
		return RouteEvidence{}, errors.New("qualification missing route evidence")
	}
	ev, err := find(reader{source})
	if err != nil {
		return fail(err)
	}
	raw, err := json.Marshal(ev.Takes)
	if err != nil {
		return fail(err)
	}
	q.EvidenceSHA256 = digest(raw)
	q.RuleSHA256 = RuleSHA256()
	q.SensorsSHA256 = digest(sensorsJSON)
	policy := DefaultRule().Dictation
	if err = q.validate(ev, policy); err != nil {
		return fail(err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	dst := reader{tx}
	vetoes, err := dst.ListRouteRejections(ctx, JobDictate)
	if err != nil {
		return fail(err)
	}
	for _, v := range vetoes {
		if v.RouteID == q.RouteID || v.RouteID == q.BaseModel {
			return fail(fmt.Errorf("rejected route %s", v.RouteID))
		}
	}
	prior, err := dst.ListQualifications(ctx, q.Platform, q.Condition)
	if err != nil {
		return fail(err)
	}
	for _, p := range prior {
		if p.Revoked != "" {
			if p.ResultSHA256 == q.ResultSHA256 || p.EvidenceSHA256 == q.EvidenceSHA256 {
				return fail(errors.New("revoked evidence requires a fresh qualification"))
			}
			continue
		}
		if p.ComparisonSHA256 != q.ComparisonSHA256 {
			return fail(errors.New("unmatched active qualification cohort"))
		}
	}
	write := Recorder{tx}
	for _, tr := range ev.Takes {
		t := tr.Take
		if _, err := write.UpsertCase(ctx, Case{ID: t.CaseID, Job: t.Job, CaseKey: tr.CaseKey, SourceRef: t.ProducerRef, Frozen: true, CreatedAt: t.CreatedAt}); err != nil {
			return fail(err)
		}
		// Re-import must not repair a modified destination row under an old
		// receipt. The target digest below also covers pre-existing data.
		if _, err := write.GetTakeByProducerRef(ctx, t.ProducerRef); err == nil {
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fail(err)
		}
		if _, err := write.InsertTake(ctx, t); err != nil {
			return fail(err)
		}
		if err := write.ReplaceReadings(ctx, t.ID, tr.Readings); err != nil {
			return fail(err)
		}
	}
	target, err := find(dst)
	if err != nil {
		return fail(err)
	}
	if err = q.validate(target, policy); err != nil {
		return fail(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE evidence_dictation_qualifications SET revoked='superseded' WHERE route_id=? AND platform=? AND condition=? AND revoked='' AND result_sha256<>?`, q.RouteID, q.Platform, q.Condition, q.ResultSHA256); err != nil {
		return fail(err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO evidence_dictation_qualifications(result_sha256,route_id,platform,condition,receipt_json) VALUES (?,?,?,?,?) ON CONFLICT DO NOTHING`, q.ResultSHA256, q.RouteID, q.Platform, q.Condition, marshalJSON(q))
	if err != nil {
		return fail(err)
	}
	return q, tx.Commit()
}

// RevokeQualification is compare-and-set by receipt. A late rollback cannot
// accidentally demote a newer version.
func (s *Store) RevokeQualification(ctx context.Context, result, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("rollback requires a reason")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE evidence_dictation_qualifications SET revoked=? WHERE result_sha256=? AND revoked=''`, reason, result)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return errors.New("unknown or inactive qualification")
	}
	return nil
}
