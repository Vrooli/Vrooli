package demand

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Factor is an evidence-backed normalized rating. Value is on [0,1] and must
// have both a rationale and at least one source reference. Nil means missing.
type Factor struct {
	Value     *float64 `json:"value,omitempty"`
	Rationale string   `json:"rationale,omitempty"`
	Evidence  []string `json:"evidence,omitempty"`
}

type FactorEvidenceAudit struct {
	Factor            string   `json:"factor"`
	Status            string   `json:"status"`
	RequiredSources   string   `json:"required_sources"`
	ObservedKinds     []string `json:"observed_source_kinds,omitempty"`
	EvidenceCount     int      `json:"evidence_count"`
	ComparisonCount   int      `json:"comparison_count,omitempty"`
	CandidateCoverage int      `json:"candidate_coverage,omitempty"`
	Note              string   `json:"note"`
}

type ScoreInput struct {
	// CandidateCount is the number of named candidates in the matching archived
	// comparison plan. Factor audits separately require evidence coverage for
	// every candidate before demand or line value can be scored.
	CandidateCount   int                   `json:"candidate_count"`
	Demand           Factor                `json:"demand"`
	Intent           Factor                `json:"intent"`
	Winnability      Factor                `json:"winnability"`
	LineValue        Factor                `json:"line_value"`
	AIAbsorptionRisk Factor                `json:"ai_absorption_risk"`
	EvidenceAudit    []FactorEvidenceAudit `json:"evidence_audit,omitempty"`
}

type ScoreResult struct {
	MethodVersion string   `json:"method_version"`
	Status        string   `json:"status"`
	Score         *float64 `json:"score_0_to_100,omitempty"`
	Formula       string   `json:"formula"`
	Meaning       string   `json:"meaning"`
	Missing       []string `json:"missing,omitempty"`
	ScoreInput    `json:"factors"`
}

const scoringMethodVersion = "SP2-target-score/1.2-2026-11-21"

const scoringFormula = "100 * demand * intent * winnability * line_value * (1 - ai_absorption_risk)"

// EvaluateScore never fills a missing factor. Ratings are bounded and require
// source references; a complete score is an evidence-indexed prioritization
// aid, not a probability of ranking or sales.
func EvaluateScore(input ScoreInput) (ScoreResult, error) {
	if input.CandidateCount < 0 {
		return ScoreResult{}, fmt.Errorf("candidate_count cannot be negative")
	}
	// Do not preserve a caller-supplied normalized rating when the comparison
	// set cannot support it. Keep its rationale and references for follow-up.
	if input.CandidateCount < 2 {
		input.Demand.Value = nil
		input.LineValue.Value = nil
		for i := range input.EvidenceAudit {
			if input.EvidenceAudit[i].Factor == "demand" || input.EvidenceAudit[i].Factor == "line_value" {
				input.EvidenceAudit[i].Status = "insufficient_comparison"
				input.EvidenceAudit[i].Note = "At least two comparable candidates measured with the same provider, region, and window are required."
			}
		}
	}
	result := ScoreResult{
		MethodVersion: scoringMethodVersion,
		Status:        "unscored",
		Formula:       scoringFormula,
		Meaning:       "Evidence-indexed relative targeting score; not a probability or a demand estimate.",
		ScoreInput:    input,
	}
	factors := []struct {
		name  string
		value Factor
	}{
		{"demand", input.Demand},
		{"intent", input.Intent},
		{"winnability", input.Winnability},
		{"line_value", input.LineValue},
		{"ai_absorption_risk", input.AIAbsorptionRisk},
	}
	values := make(map[string]float64, len(factors))
	for _, item := range factors {
		factor := item.value
		if (item.name == "demand" || item.name == "line_value") && input.CandidateCount < 2 {
			result.Missing = append(result.Missing, item.name)
			continue
		}
		if factor.Value == nil {
			result.Missing = append(result.Missing, item.name)
			continue
		}
		if math.IsNaN(*factor.Value) || math.IsInf(*factor.Value, 0) || *factor.Value < 0 || *factor.Value > 1 {
			return ScoreResult{}, fmt.Errorf("%s value must be between 0 and 1", item.name)
		}
		if strings.TrimSpace(factor.Rationale) == "" || len(nonblank(factor.Evidence)) == 0 {
			return ScoreResult{}, fmt.Errorf("%s requires a rationale and at least one evidence reference", item.name)
		}
		values[item.name] = *factor.Value
	}
	if len(result.Missing) != 0 {
		return result, nil
	}
	score := 100 * values["demand"] * values["intent"] * values["winnability"] * values["line_value"] * (1 - values["ai_absorption_risk"])
	result.Score = &score
	result.Status = "scored"
	return result, nil
}

func nonblank(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, value)
		}
	}
	return result
}

// ScoreRecord ties a prioritization calculation to one income line and query.
// It records incomplete inputs too so missing research remains visible.
type ScoreRecord struct {
	ID         string    `json:"id,omitempty"`
	TargetLine string    `json:"target_line"`
	TargetName string    `json:"target_name,omitempty"`
	Query      string    `json:"seed_keyword"`
	ObservedAt time.Time `json:"observed_at"`
	ScoreResult
}

func (s *SQLStore) ValidateScoreReferences(ctx context.Context, line, target, query string, input ScoreInput) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("demand store is unavailable")
	}
	comparisonSet, _, _, err := s.archivedComparisonSet(ctx, line, target, query)
	if err != nil {
		return err
	}
	factors := []struct {
		name  string
		value Factor
	}{
		{"demand", input.Demand},
		{"intent", input.Intent},
		{"winnability", input.Winnability},
		{"line_value", input.LineValue},
		{"ai_absorption_risk", input.AIAbsorptionRisk},
	}
	for _, item := range factors {
		if item.value.Value == nil {
			continue
		}
		for _, reference := range nonblank(item.value.Evidence) {
			kinds, err := s.evidenceKinds(ctx, line, target, query, item.name, comparisonSet, reference)
			if err != nil {
				return err
			}
			if len(kinds) == 0 {
				return fmt.Errorf("%s evidence reference is not in the %s demand archive", item.name, line)
			}
		}
	}
	return nil
}

// AuditScoreEvidence checks archive scope and source kind per factor. A public
// SERP is not silently promoted to volume, revenue, or task-analysis evidence.
// Unsupported caller-provided ratings are cleared so the saved record stays
// unscored and shows the missing source class.
func (s *SQLStore) AuditScoreEvidence(ctx context.Context, line, target, query string, input ScoreInput) (ScoreInput, error) {
	if err := s.ValidateScoreReferences(ctx, line, target, query, input); err != nil {
		return ScoreInput{}, err
	}
	comparisonSet, archivedCount, hasComparison, err := s.archivedComparisonSet(ctx, line, target, query)
	if err != nil {
		return ScoreInput{}, err
	}
	comparisonAudit := FactorEvidenceAudit{Factor: "candidate_count", RequiredSources: "a saved comparison plan for the same line, target, and query"}
	switch {
	case !hasComparison:
		input.CandidateCount = 0
		comparisonAudit.Status = "missing_comparison_plan"
		comparisonAudit.Note = "Candidate counts are derived from an archived forecast comparison plan; the caller count was not trusted."
	case input.CandidateCount == 0:
		input.CandidateCount = archivedCount
		comparisonAudit.Status = "derived_from_archived_plan"
		comparisonAudit.EvidenceCount = archivedCount
		comparisonAudit.Note = "Candidate count was loaded from the matching dated comparison plan."
	case input.CandidateCount != archivedCount:
		input.CandidateCount = 0
		comparisonAudit.Status = "caller_count_mismatch"
		comparisonAudit.EvidenceCount = archivedCount
		comparisonAudit.Note = "Caller count differs from the latest archived comparison plan and was rejected."
	default:
		comparisonAudit.Status = "matches_archived_plan"
		comparisonAudit.EvidenceCount = archivedCount
		comparisonAudit.Note = "Candidate count matches the latest archived comparison plan."
	}
	input.EvidenceAudit = []FactorEvidenceAudit{comparisonAudit}
	factors := []struct {
		name     string
		value    *Factor
		required string
		accept   func(string) bool
	}{
		{"demand", &input.Demand, "search-volume source (Search Console totals are site observations)", func(kind string) bool {
			return hasAny(kind, "volume", "keyword-planner", "google-ads", "bing-keyword", "search-console")
		}},
		{"intent", &input.Intent, "query-matched SERP or first-person task evidence", func(kind string) bool { return hasAny(kind, "general", "web", "serp", "community", "reddit", "forum") }},
		{"winnability", &input.Winnability, "the candidate's archived top-10 SERP", func(kind string) bool { return hasAny(kind, "general", "web", "serp") }},
		{"line_value", &input.LineValue, "conversion, price, royalty, cost, or margin evidence", func(kind string) bool {
			return hasAny(kind, "conversion", "price", "royalty", "cost", "margin", "economics")
		}},
		{"ai_absorption_risk", &input.AIAbsorptionRisk, "task analysis or first-hand execution evidence", func(kind string) bool { return hasAny(kind, "task-analysis", "execution-analysis", "first-hand-task") }},
	}
	for _, item := range factors {
		audit := FactorEvidenceAudit{Factor: item.name, RequiredSources: item.required}
		if item.value.Value == nil {
			audit.Status = "missing_factor"
			audit.Note = "No numeric factor was supplied; no value was inferred."
			input.EvidenceAudit = append(input.EvidenceAudit, audit)
			continue
		}
		kindSet := map[string]bool{}
		matched := false
		serpCount := 0
		coveredCandidates := map[string]bool{}
		for _, reference := range nonblank(item.value.Evidence) {
			kinds, err := s.evidenceKinds(ctx, line, target, query, item.name, comparisonSet, reference)
			if err != nil {
				return ScoreInput{}, err
			}
			for _, source := range kinds {
				audit.EvidenceCount += source.Count
				kindSet[fmt.Sprintf("%s: %s (%d)", source.CandidateName, source.Kind, source.Count)] = true
				if item.accept(strings.ToLower(source.Kind)) {
					matched = true
					if (item.name == "demand" || item.name == "line_value") && containsFold(comparisonSet, source.CandidateName) {
						coveredCandidates[strings.ToLower(source.CandidateName)] = true
					}
					if hasAny(strings.ToLower(source.Kind), "general", "web", "serp") {
						serpCount += source.Count
					}
				}
			}
		}
		for kind := range kindSet {
			audit.ObservedKinds = append(audit.ObservedKinds, kind)
		}
		sort.Strings(audit.ObservedKinds)
		if item.name == "demand" || item.name == "line_value" {
			audit.ComparisonCount = archivedCount
			audit.CandidateCoverage = len(coveredCandidates)
			if archivedCount >= 2 && len(coveredCandidates) < archivedCount {
				matched = false
				audit.RequiredSources += fmt.Sprintf("; compatible source evidence must cover all %d candidates in the saved comparison set", archivedCount)
			}
		}
		if item.name == "winnability" && serpCount < 10 {
			matched = false
			audit.RequiredSources += "; at least 10 result rows must be archived"
		}
		if matched {
			audit.Status = "source_class_present_review_rationale"
			audit.Note = "Source class is compatible; this does not independently validate the supplied rating."
		} else {
			audit.Status = "unsupported_source_class"
			if (item.name == "demand" || item.name == "line_value") && len(coveredCandidates) > 0 && len(coveredCandidates) < archivedCount {
				audit.Status = "insufficient_candidate_coverage"
			}
			audit.Note = "Caller-provided value was cleared because its archived references do not contain the required source class."
			item.value.Value = nil
		}
		input.EvidenceAudit = append(input.EvidenceAudit, audit)
	}
	return input, nil
}

func (s *SQLStore) archivedComparisonSet(ctx context.Context, line, target, query string) ([]string, int, bool, error) {
	var count int
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT comparison_set,comparison_count FROM demand_forecast_plans WHERE target_line=$1 AND target_name=$2 AND query=$3 ORDER BY created_at DESC LIMIT 1`, line, target, query).Scan(&raw, &count)
	if err == sql.ErrNoRows {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	var candidates []string
	if err := json.Unmarshal(raw, &candidates); err != nil {
		return nil, 0, false, err
	}
	return candidates, count, true, nil
}

type evidenceKindCount struct {
	Kind          string
	Count         int
	CandidateName string
}

func (s *SQLStore) evidenceKinds(ctx context.Context, line, target, query, factor string, comparisonSet []string, reference string) ([]evidenceKindCount, error) {
	var rows *sql.Rows
	var err error
	if strings.HasPrefix(reference, "research:") {
		id := strings.TrimSpace(strings.TrimPrefix(reference, "research:"))
		rows, err = s.db.QueryContext(ctx, `SELECT r.target_line,COALESCE(r.target_name,''),r.query,COALESCE(e.category,''),count(*)
			FROM demand_research_runs r JOIN demand_research_evidence e ON e.research_id=r.id
			WHERE r.id::text=$1 GROUP BY r.target_line,r.target_name,r.query,e.category`, id)
	} else {
		parsed, parseErr := url.Parse(reference)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, nil
		}
		rows, err = s.db.QueryContext(ctx, `SELECT r.target_line,COALESCE(r.target_name,''),r.query,COALESCE(e.category,''),count(*)
			FROM demand_research_runs r JOIN demand_research_evidence e ON e.research_id=r.id
			WHERE e.url=$1 GROUP BY r.target_line,r.target_name,r.query,e.category`, reference)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []evidenceKindCount
	for rows.Next() {
		var source evidenceKindCount
		var sourceLine, sourceQuery string
		if err := rows.Scan(&sourceLine, &source.CandidateName, &sourceQuery, &source.Kind, &source.Count); err != nil {
			return nil, err
		}
		if source.Kind == "" || sourceLine != line {
			continue
		}
		if factor == "demand" || factor == "line_value" {
			if !containsFold(comparisonSet, source.CandidateName) {
				continue
			}
			candidateSet, _, found, err := s.archivedComparisonSet(ctx, line, source.CandidateName, sourceQuery)
			if err != nil {
				return nil, err
			}
			if !found || !sameStringSet(comparisonSet, candidateSet) {
				continue
			}
		} else if source.CandidateName != target || sourceQuery != query {
			continue
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func hasAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func containsFold(values []string, value string) bool {
	for _, item := range values {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(value)) {
			return true
		}
	}
	return false
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, item := range a {
		if !containsFold(b, item) {
			return false
		}
	}
	return true
}

func (s *SQLStore) RecordScore(ctx context.Context, line, target, query string, result ScoreResult, observedAt time.Time) (string, error) {
	if s == nil || s.db == nil {
		return "", fmt.Errorf("demand store is unavailable")
	}
	factors, err := json.Marshal(result.ScoreInput)
	if err != nil {
		return "", err
	}
	missing, err := json.Marshal(result.Missing)
	if err != nil {
		return "", err
	}
	var score any
	if result.Score != nil {
		score = *result.Score
	}
	var id string
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO demand_target_scores (target_line, target_name, query, method_version, status, score_0_to_100, formula, meaning, missing, factors, observed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id::text`,
		line, target, query, result.MethodVersion, result.Status, score, result.Formula, result.Meaning, missing, factors, observedAt,
	).Scan(&id)
	return id, err
}

func (s *SQLStore) ListScores(ctx context.Context, line string, limit int) ([]ScoreRecord, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("demand store is unavailable")
	}
	line = strings.ToUpper(strings.TrimSpace(line))
	if line != "O3" && line != "O14" {
		return nil, fmt.Errorf("target line must be O3 or O14")
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, target_line, COALESCE(target_name,''), query, observed_at, method_version, status,
			score_0_to_100, formula, meaning, missing, factors
		FROM demand_target_scores WHERE target_line = $1
		ORDER BY observed_at DESC LIMIT $2`, line, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []ScoreRecord
	for rows.Next() {
		var record ScoreRecord
		var score sql.NullFloat64
		var missing, factors []byte
		if err := rows.Scan(&record.ID, &record.TargetLine, &record.TargetName, &record.Query, &record.ObservedAt,
			&record.MethodVersion, &record.Status, &score, &record.Formula, &record.Meaning, &missing, &factors); err != nil {
			return nil, err
		}
		if score.Valid {
			value := score.Float64
			record.Score = &value
		}
		if err := json.Unmarshal(missing, &record.Missing); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(factors, &record.ScoreInput); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}
