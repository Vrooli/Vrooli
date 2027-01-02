package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// EligibilityRule is one ordered eligibility gate from rule.json.
type EligibilityRule struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Min  int    `json:"min,omitempty"`
}

// OperatorPicksRule folds operator blind-pair choices into the ordered rule.
type OperatorPicksRule struct {
	Kind      string `json:"kind"`
	Position  string `json:"position"`
	Direction string `json:"direction"`
}

// RankCriterion is one lexicographic metric criterion.
type RankCriterion struct {
	Aggregation string `json:"aggregation,omitempty"`
	Metric      string `json:"metric"`
	Direction   string `json:"direction"`
}

// FallbackRule declares what happens when no measured route is eligible.
type FallbackRule struct {
	RouteByJob           map[string]string `json:"route_by_job"`
	RequiresMeasurement  bool              `json:"requires_measurement"`
	AlwaysMarkedDegraded bool              `json:"always_marked_degraded"`
	ReasonTemplate       string            `json:"reason_template"`
}

// SelectionRule is the data-loaded lexicographic selection rule.
type SelectionRule struct {
	sourceSHA256, decodedSHA256 string
	Dictation                   DictationPolicy            `json:"dictation"`
	Schema                      string                     `json:"schema"`
	ID                          string                     `json:"id"`
	Description                 string                     `json:"description"`
	Arithmetic                  string                     `json:"arithmetic"`
	Aggregation                 string                     `json:"aggregation"`
	Eligibility                 []EligibilityRule          `json:"eligibility"`
	OperatorPicks               OperatorPicksRule          `json:"operator_picks"`
	Ranking                     map[string][]RankCriterion `json:"ranking"`
	TieBreak                    string                     `json:"tie_break"`
	Fallback                    FallbackRule               `json:"fallback"`
}

// LoadRule parses and validates the embedded selection rule data.
func LoadRule() (SelectionRule, error) {
	rule, err := ParseRule(RuleJSON())
	if err != nil {
		return SelectionRule{}, err
	}
	if err := VerifyRuleBytes(RuleJSON()); err != nil {
		return SelectionRule{}, err
	}
	return rule, nil
}

// ParseRule decodes rule JSON without the policy checks.
func ParseRule(raw []byte) (SelectionRule, error) {
	var rule SelectionRule
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rule); err != nil {
		return SelectionRule{}, fmt.Errorf("parse selection rule: %w", err)
	}
	rule.sourceSHA256 = digest(raw)
	rule.decodedSHA256 = digest([]byte(marshalJSON(rule)))
	return rule, nil
}

// Preserve the exact file identity for a parsed rule and report changes if
// a caller mutates the in-memory copy.
func (r SelectionRule) SHA256() string {
	computed := digest([]byte(marshalJSON(r)))
	if r.decodedSHA256 == computed {
		return r.sourceSHA256
	}
	return computed
}

// DefaultRule returns the embedded rule and panics when the checked-in data
// violates the checked policy (a build-time defect).
func DefaultRule() SelectionRule {
	rule, err := LoadRule()
	if err != nil {
		panic(err)
	}
	return rule
}

// RuleSchema returns the raw data bytes of rule.json.
func RuleSchema() []byte { return RuleJSON() }

// RuleSHA256 returns the digest of rule.json.
func RuleSHA256() string {
	return digest(RuleJSON())
}

// VerifyRuleBytes enforces the rule's structural contract: held in data,
// lexicographic only, no weights, no multiplication, no score, and no
// naturalness ranking metric.
func VerifyRuleBytes(raw []byte) error {
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return fmt.Errorf("selection rule is not valid JSON: %w", err)
	}
	if key, ok := forbiddenRuleKey(generic); ok {
		return fmt.Errorf("selection rule contains forbidden weighted/arithmetic key %q", key)
	}
	rule, err := ParseRule(raw)
	if err != nil {
		return err
	}
	if rule.Schema != "audio-evidence-selection-rule/v1" {
		return fmt.Errorf("unexpected rule schema %q", rule.Schema)
	}
	if strings.TrimSpace(rule.ID) == "" {
		return errors.New("selection rule requires an id")
	}
	if rule.Arithmetic != "none" {
		return fmt.Errorf("selection rule arithmetic must be none, got %q", rule.Arithmetic)
	}
	if rule.Aggregation != "median" && rule.Aggregation != "min" && rule.Aggregation != "max" {
		return fmt.Errorf("selection rule aggregation must be declared data (median/min/max), got %q", rule.Aggregation)
	}
	if len(rule.Eligibility) == 0 {
		return errors.New("selection rule requires eligibility gates")
	}
	if rule.Dictation.MinComparisons < 4 || rule.Dictation.MaxAgeDays < 1 || rule.Dictation.MaxAgeDays > 365 {
		return errors.New("dictation requires at least four comparisons and a freshness limit of 1-365 days")
	}
	seenGate := map[string]bool{}
	kinds := map[string]bool{}
	for _, gate := range rule.Eligibility {
		if strings.TrimSpace(gate.ID) == "" || strings.TrimSpace(gate.Kind) == "" {
			return errors.New("eligibility gate requires id and kind")
		}
		if seenGate[gate.ID] {
			return fmt.Errorf("duplicate eligibility gate %q", gate.ID)
		}
		seenGate[gate.ID] = true
		kinds[gate.Kind] = true
		switch gate.Kind {
		case "platform_matches", "has_readings", "all_defect_floors_pass":
		default:
			return fmt.Errorf("unknown eligibility gate %q", gate.Kind)
		}
		if gate.Kind == "has_readings" && gate.Min < 1 {
			return errors.New("has_readings gate requires min >= 1")
		}
	}
	if len(kinds) != 3 {
		return errors.New("selection requires platform, measurement and defect gates")
	}
	if rule.OperatorPicks.Kind != "net_wins" {
		return fmt.Errorf("operator_picks kind must be net_wins, got %q", rule.OperatorPicks.Kind)
	}
	if rule.OperatorPicks.Position != "before_readings" && rule.OperatorPicks.Position != "after_readings" {
		return fmt.Errorf("operator_picks position must be before_readings or after_readings, got %q", rule.OperatorPicks.Position)
	}
	if rule.OperatorPicks.Direction != "desc" {
		return fmt.Errorf("operator_picks direction must be desc, got %q", rule.OperatorPicks.Direction)
	}
	for _, job := range RequiredJobs {
		criteria, ok := rule.Ranking[string(job)]
		if !ok || len(criteria) == 0 {
			return fmt.Errorf("selection rule ranks no criteria for job %q", job)
		}
		seenMetric := map[string]bool{}
		for _, c := range criteria {
			metric := strings.ToLower(strings.TrimSpace(c.Metric))
			if metric == "" {
				return fmt.Errorf("job %q has an empty ranking metric", job)
			}
			if seenMetric[metric] {
				return fmt.Errorf("job %q repeats ranking metric %q", job, c.Metric)
			}
			seenMetric[metric] = true
			expected := ""
			if c.Metric != metric {
				return fmt.Errorf("noncanonical ranking metric %q", c.Metric)
			}
			if job == JobDictate {
				switch metric {
				case "latency_ms":
					if c.Direction != "asc" {
						return errors.New("dictation must minimize latency")
					}
				default:
					return fmt.Errorf("unknown dictation metric %q", metric)
				case "wer":
					if c.Direction != "asc" {
						return fmt.Errorf("dictation must minimize WER")
					}
					expected = "corpus_wer"
				case "zero_edit_rate":
					if c.Direction != "desc" {
						return fmt.Errorf("dictation must maximize exact matches")
					}
					expected = "exact_fraction"
				}
			}
			if c.Aggregation != expected {
				return fmt.Errorf("job %q metric %q requires aggregation %q", job, metric, expected)
			}
			if strings.Contains(metric, "naturalness") || strings.Contains(metric, "mos") {
				return fmt.Errorf("job %q ranks automatic naturalness metric %q; naturalness is a defect floor only", job, c.Metric)
			}
			if c.Direction != "asc" && c.Direction != "desc" {
				return fmt.Errorf("job %q criterion %q has invalid direction %q", job, c.Metric, c.Direction)
			}
		}
		if job == JobDictate && (!seenMetric["wer"] || !seenMetric["zero_edit_rate"] || !seenMetric["latency_ms"]) {
			return fmt.Errorf("dictation requires WER, exact matches and latency")
		}
	}
	if rule.TieBreak != "route_id_asc" {
		return fmt.Errorf("tie_break must be route_id_asc, got %q", rule.TieBreak)
	}
	if !rule.Fallback.AlwaysMarkedDegraded {
		return errors.New("fallback must always be marked degraded")
	}
	if rule.Fallback.RequiresMeasurement {
		return errors.New("fallback must not claim measurement")
	}
	for _, job := range RequiredJobs {
		if strings.TrimSpace(rule.Fallback.RouteByJob[string(job)]) == "" {
			return fmt.Errorf("fallback route missing for job %q", job)
		}
	}
	if !strings.Contains(rule.Fallback.ReasonTemplate, "{job}") || !strings.Contains(rule.Fallback.ReasonTemplate, "{rejections}") {
		return errors.New("fallback reason_template must name {job} and {rejections}")
	}
	return nil
}

func forbiddenRuleKey(node any) (string, bool) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			lower := strings.ToLower(key)
			for _, token := range []string{"weight", "multiplier", "multiply", "multiplication", "coefficient", "factor", "score", "product", "formula", "linear", "dot"} {
				if strings.Contains(lower, token) {
					return key, true
				}
			}
			if bad, ok := forbiddenRuleKey(child); ok {
				return bad, true
			}
		}
	case []any:
		for _, child := range value {
			if bad, ok := forbiddenRuleKey(child); ok {
				return bad, true
			}
		}
	}
	return "", false
}

// ChoiceRequest names the selection cell.
type ChoiceRequest struct {
	Job           Job    `json:"job"`
	Platform      string `json:"platform"`
	Condition     string `json:"condition"`
	WriteFallback bool   `json:"write_fallback"`
}

// CandidateEvaluation explains one route's eligibility and values.
type CandidateEvaluation struct {
	Qualification    *Qualification     `json:"qualification,omitempty"`
	Counts           *DictationCounts   `json:"counts,omitempty"`
	RouteID          string             `json:"route_id"`
	Eligible         bool               `json:"eligible"`
	RejectionReasons []string           `json:"rejection_reasons,omitempty"`
	Values           map[string]float64 `json:"values,omitempty"`
	OperatorNetWins  int                `json:"operator_net_wins"`
	TakeIDs          []string           `json:"take_ids"`
	DefectFailures   []string           `json:"defect_failures,omitempty"`
}

// Choice is the selected route with its complete rule trace.
type Choice struct {
	blocked       map[string][]string
	Qualification *Qualification        `json:"qualification,omitempty"`
	Job           Job                   `json:"job"`
	Platform      string                `json:"platform"`
	Condition     string                `json:"condition"`
	RouteID       string                `json:"route_id"`
	Degraded      bool                  `json:"degraded"`
	Fallback      bool                  `json:"fallback"`
	Reason        string                `json:"reason"`
	RuleID        string                `json:"rule_id"`
	RuleSHA256    string                `json:"rule_sha256"`
	Ordering      []string              `json:"ordering"`
	Candidates    []CandidateEvaluation `json:"candidates"`
}

// Explanation is the human and machine answer to "explain this choice".
type Explanation struct {
	Choice   Choice      `json:"choice"`
	Summary  string      `json:"summary"`
	Evidence []string    `json:"evidence"`
	Rule     RuleSummary `json:"rule"`
}

// RuleSummary describes the rule data used.
type RuleSummary struct {
	Dictation   DictationPolicy   `json:"dictation"`
	ID          string            `json:"id"`
	SHA256      string            `json:"sha256"`
	Arithmetic  string            `json:"arithmetic"`
	Aggregation string            `json:"aggregation"`
	Eligibility []EligibilityRule `json:"eligibility"`
	Operator    OperatorPicksRule `json:"operator_picks"`
	Ranking     []RankCriterion   `json:"ranking"`
	TieBreak    string            `json:"tie_break"`
	Fallback    FallbackRule      `json:"fallback"`
}

// Select applies the data rule to the evidence store. It never falls back
// silently: a fallback choice is marked degraded with its cause and recorded.
func Select(ctx context.Context, store *Store, rule SelectionRule, req ChoiceRequest) (Choice, error) {
	if store == nil {
		return Choice{}, errors.New("selection requires an evidence store")
	}
	if req.Job == "" || req.Platform == "" || req.Condition == "" {
		return Choice{}, errors.New("selection requires job, platform and condition")
	}
	ruleDigest := rule.SHA256()
	criteria, ok := rule.Ranking[string(req.Job)]
	if !ok {
		return Choice{}, fmt.Errorf("selection rule declares no ranking for job %q", req.Job)
	}
	// Read one SQLite snapshot. Publishing a qualification or revocation
	// cannot splice two decisions into the same request.
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return Choice{}, err
	}
	defer tx.Rollback()
	snapshot := reader{tx}
	evidenceRows, err := snapshot.RouteEvidence(ctx, req.Job, req.Platform, req.Condition)
	if err != nil {
		return Choice{}, err
	}
	vetoes, err := snapshot.ListRouteRejections(ctx, req.Job)
	if err != nil {
		return Choice{}, err
	}
	blocked := map[string][]string{}
	for _, v := range vetoes {
		blocked[v.RouteID] = append(blocked[v.RouteID], "rejected:"+v.Version+":"+v.Reason+" ("+v.ResultSHA256+")")
	}
	qualified := map[string]*Qualification{}
	cohort := ""
	cases := map[string]bool{}
	if req.Job == JobDictate {
		receipts, err := snapshot.ListQualifications(ctx, req.Platform, req.Condition)
		if err != nil {
			return Choice{}, err
		}
		for _, q := range receipts {
			qualified[q.RouteID] = &q
			if q.Revoked == "" {
				if cohort != "" && q.ComparisonSHA256 != cohort {
					return Choice{}, errors.New("inconsistent active qualification cohorts")
				}
				cohort = q.ComparisonSHA256
			}
		}
		// Surface diagnostic coverage, without expanding a locked cohort
		// when unrelated experiments import additional cases.
		for _, ev := range evidenceRows {
			for _, tr := range ev.Takes {
				cases[tr.Take.CaseID] = true
			}
		}
	}
	picks, err := snapshot.ListPicks(ctx, req.Job)
	if err != nil {
		return Choice{}, err
	}
	if err := tx.Commit(); err != nil {
		return Choice{}, err
	}
	routes := DefaultServingRoutes()
	ordering := describeOrdering(rule, criteria)
	evals := make([]CandidateEvaluation, 0, len(evidenceRows))
	type rankable struct {
		index int
		route string
		net   int
		vals  []float64
	}
	var ranked []rankable
	eligibleTakes := map[string]int{}
	rejections := make([]string, 0)
	for i, ev := range evidenceRows {
		eval := CandidateEvaluation{
			RouteID: ev.RouteID, DefectFailures: ev.DefectFailures,
			Values: map[string]float64{},
		}
		for _, tr := range ev.Takes {
			eval.TakeIDs = append(eval.TakeIDs, tr.Take.ID)
		}
		reasons := evaluateEligibility(rule, req, ev)
		if req.Condition == "unobserved" {
			reasons = append(reasons, "placement_unobserved")
		}
		if req.Job == JobDictate && qualified[ev.RouteID] == nil && len(ev.Takes) != len(cases) {
			reasons = append(reasons, fmt.Sprintf("incomplete_cohort:%d/%d", len(ev.Takes), len(cases)))
		}
		reasons = append(reasons, blocked[strings.TrimSpace(ev.RouteID)]...)
		if plan, ok := routes.Resolve(ev.RouteID); ok {
			if err := plan.ValidateForJob(req.Job); err != nil {
				reasons = append(reasons, err.Error())
			}
			digest := plan.SHA256()
			for _, tr := range ev.Takes {
				if tr.Take.Metadata["serving_contract_sha256"] != digest {
					reasons = append(reasons, "unverified_serving_contract:"+digest)
					break
				}
			}
		}
		if req.Job == JobDictate {
			eval.Qualification = qualified[ev.RouteID]
			if eval.Qualification == nil {
				reasons = append(reasons, "missing_qualification")
			} else if eval.Qualification.RuleSHA256 != ruleDigest {
				reasons = append(reasons, "stale_qualification_policy")
			} else if err := eval.Qualification.validate(ev, rule.Dictation); err != nil {
				reasons = append(reasons, err.Error())
			} else if eval.Qualification.BaseModel != ev.RouteID {
				reasons = append(reasons, blocked[eval.Qualification.BaseModel]...)
			}
			stats, err := dictationTotals(ev.Takes)
			if err != nil {
				reasons = append(reasons, err.Error())
			} else {
				eval.Counts = &stats
				eval.Values["wer"] = round6(float64(stats.Edits) / float64(stats.Words))
				eval.Values["zero_edit_rate"] = round6(float64(stats.Exact) / float64(stats.Positive))
				if stats.Positive < int64(rule.Dictation.MinComparisons) {
					reasons = append(reasons, "insufficient_positive_cases")
				}
				if eval.Qualification != nil && (stats.Exact != stats.Positive || stats.Edits != 0) {
					reasons = append(reasons, "failed_fixed_reference")
				}
			}
			phases := map[string][]float64{}
			for _, tr := range ev.Takes {
				phase, _ := tr.Take.Metadata["phase"].(string)
				if phase == "cold" || phase == "warm" {
					phases[phase] = append(phases[phase], tr.Take.LatencyMs)
				}
			}
			for phase, ms := range phases {
				sort.Float64s(ms)
				eval.Values[phase+"_latency_p95_ms"] = ms[(95*len(ms)-1)/100]
				eval.Values[phase+"_attempts"] = float64(len(ms))
			}
		}
		for _, c := range criteria {
			if c.Aggregation != "" {
				continue
			}
			values := ev.MetricValues[c.Metric]
			if req.Job == JobDictate && !completeMetric(ev.Takes, c.Metric) {
				reasons = append(reasons, "incomplete_readings:"+c.Metric)
			}
			if len(values) == 0 {
				reasons = append(reasons, "missing_metric:"+c.Metric)
				continue
			}
			eval.Values[c.Metric] = round6(aggregate(rule.Aggregation, values))
		}
		sort.Strings(reasons)
		eval.RejectionReasons = reasons
		eval.Eligible = len(reasons) == 0
		if eval.Eligible {
			vals := make([]float64, len(criteria))
			for j, c := range criteria {
				vals[j] = eval.Values[c.Metric]
			}
			for _, id := range eval.TakeIDs {
				eligibleTakes[id] = len(ranked)
			}
			ranked = append(ranked, rankable{index: i, route: ev.RouteID, vals: vals})
		} else {
			rejections = append(rejections, ev.RouteID+": "+strings.Join(reasons, ","))
		}
		evals = append(evals, eval)
	}

	// Preferences compare two currently eligible, matched takes. Historic
	// votes on unrelated devices or withdrawn recipes cannot change a rank.
	for _, pick := range picks {
		w, okW := eligibleTakes[pick.WinnerTakeID]
		l, okL := eligibleTakes[pick.LoserTakeID]
		if okW && okL {
			ranked[w].net++
			ranked[l].net--
		}
	}
	for _, entry := range ranked {
		evals[entry.index].OperatorNetWins = entry.net
	}

	var chosenIndex = -1
	if len(ranked) > 0 {
		sort.SliceStable(ranked, func(a, b int) bool {
			return rankBefore(rule, criteria, ranked[a].net, ranked[a].vals, ranked[a].route, ranked[b].net, ranked[b].vals, ranked[b].route)
		})
		chosenIndex = ranked[0].index
		evals[chosenIndex].Eligible = true
	}
	choice := Choice{
		blocked: blocked, Job: req.Job, Platform: req.Platform, Condition: req.Condition,
		RuleID: rule.ID, RuleSHA256: ruleDigest, Ordering: ordering, Candidates: evals,
	}
	if chosenIndex >= 0 {
		choice.RouteID = evals[chosenIndex].RouteID
		choice.Qualification = evals[chosenIndex].Qualification
		choice.Degraded = false
		choice.Fallback = false
		choice.Reason = fmt.Sprintf("selected %s by rule %s (%s)", choice.RouteID, rule.ID, strings.Join(ordering, " then "))
		return choice, nil
	}

	fallbackRoute := rule.Fallback.RouteByJob[string(req.Job)]
	if req.Job == JobDictate {
		for route := range qualified {
			blocked[route] = append(blocked[route], "no_active_qualification")
		}
		if !choice.AllowsFallback(fallbackRoute) {
			rejections = append(rejections, "fallback_unavailable:"+fallbackRoute)
			fallbackRoute = ""
		}
	}
	if len(rejections) == 0 {
		rejections = append(rejections, "no measured takes for this cell")
	}
	reason := strings.NewReplacer(
		"{job}", string(req.Job),
		"{platform}", req.Platform,
		"{condition}", req.Condition,
		"{rejections}", strings.Join(rejections, "; "),
	).Replace(rule.Fallback.ReasonTemplate)
	if fallbackRoute != "" {
		reason += "; degraded fallback route " + fallbackRoute + " is not promoted by evidence"
	} else {
		reason += "; no safe local fallback"
	}
	choice.RouteID = fallbackRoute
	choice.Degraded = true
	choice.Fallback = true
	choice.Reason = reason
	if req.WriteFallback {
		if _, err := store.RecordFallback(ctx, Fallback{
			Job: req.Job, Platform: req.Platform, Condition: req.Condition,
			RequestedRouteID: "", FallbackRouteID: fallbackRoute,
			Cause: reason, Source: "selection",
		}); err != nil {
			return Choice{}, fmt.Errorf("record degraded fallback: %w", err)
		}
	}
	return choice, nil
}

// AllowsFallback keeps revoked and explicitly rejected routes out of both
// declared and replacement-worker fallback paths.
func (c Choice) AllowsFallback(route string) bool { return route != "" && len(c.blocked[route]) == 0 }

func completeMetric(takes []TakeWithReadings, metric string) bool {
	for _, tr := range takes {
		count := 0
		for _, r := range tr.Readings {
			if r.Metric == metric {
				count++
			}
		}
		if count != 1 {
			return false
		}
	}
	return len(takes) > 0
}

func evaluateEligibility(rule SelectionRule, req ChoiceRequest, ev RouteEvidence) []string {
	var reasons []string
	for _, gate := range rule.Eligibility {
		switch gate.Kind {
		case "platform_matches":
			matched := len(ev.Takes) > 0
			for _, tr := range ev.Takes {
				if tr.Take.Platform != req.Platform {
					matched = false
				}
			}
			if !matched {
				reasons = append(reasons, "platform_mismatch")
			}
		case "has_readings":
			count := 0
			for _, tr := range ev.Takes {
				count += len(tr.Readings)
			}
			if count < gate.Min {
				reasons = append(reasons, "unmeasured:no_readings")
			}
		case "all_defect_floors_pass":
			missing := slices.ContainsFunc(ev.Takes, func(tr TakeWithReadings) bool {
				return !slices.ContainsFunc(tr.Readings, func(r Reading) bool { return r.Kind == "defect_floor" })
			})
			if len(ev.Takes) == 0 || missing {
				reasons = append(reasons, "defect_floor_unmeasured")
			}
			if !ev.DefectPassed {
				reasons = append(reasons, "defect_floor_failed:"+strings.Join(ev.DefectFailures, ","))
			}
		}
	}
	return reasons
}

type DictationCounts struct {
	Words    int64 `json:"ref_words"`
	Edits    int64 `json:"edits"`
	Positive int64 `json:"positive_attempts"`
	Exact    int64 `json:"exact_matches"`
	Controls int64 `json:"no_target_attempts"`
}

// Reconstruct the corpus denominator from the sensor's integer counts.
// Missing or contradictory evidence must not become a zero-error result.
func dictationTotals(takes []TakeWithReadings) (DictationCounts, error) {
	var total DictationCounts
	for _, tr := range takes {
		var words, edits, substituted, inserted, deleted, hypWords int64
		var hasWER, hasExact, hasControl bool
		var exact float64
		invalid := fmt.Errorf("invalid_dictation_readings:%s", tr.Take.ID)
		for _, r := range tr.Readings {
			switch r.Metric {
			case "false_insertion":
				if hasControl || r.SensorID != "dictate_accuracy" || r.Kind != "defect_floor" || !r.Passed || r.Value != 0 {
					return total, invalid
				}
				hasControl = true
			case "wer":
				if hasWER || r.Kind != "quality" || r.SensorID != "dictate_accuracy" {
					return total, invalid
				}
				hasWER = true
				for _, key := range []string{"ref_words", "hyp_words", "substitutions", "insertions", "deletions"} {
					n, ok := r.Detail[key].(float64)
					if !ok || n < 0 || n > math.MaxInt32 || n != math.Trunc(n) {
						return total, invalid
					}
					switch key {
					case "ref_words":
						words = int64(n)
					case "hyp_words":
						hypWords = int64(n)
					case "substitutions":
						substituted = int64(n)
					case "insertions":
						inserted = int64(n)
					case "deletions":
						deleted = int64(n)
					}
				}
				edits = substituted + inserted + deleted
				if words == 0 || substituted+deleted > words || hypWords != words-deleted+inserted || round6(float64(edits)/float64(words)) != r.Value {
					return total, invalid
				}
			case "zero_edit_rate":
				if hasExact || r.Kind != "quality" || r.SensorID != "dictate_accuracy" {
					return total, invalid
				}
				hasExact = true
				exact = r.Value
			}
		}
		if hasControl {
			total.Controls++
			if hasWER || hasExact {
				return total, invalid
			}
			continue
		}
		if !hasWER || !hasExact || hasControl || (exact != 0 && exact != 1) || (edits == 0) != (exact == 1) {
			return total, invalid
		}
		total.Positive++
		total.Words += words
		total.Edits += edits
		total.Exact += int64(exact)
	}
	if total.Words == 0 {
		return total, errors.New("missing_positive_dictation_cases")
	}
	return total, nil
}

func aggregate(mode string, values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	copied := append([]float64(nil), values...)
	sort.Float64s(copied)
	switch mode {
	case "min":
		return copied[0]
	case "max":
		return copied[len(copied)-1]
	default:
		mid := len(copied) / 2
		if len(copied)%2 == 1 {
			return copied[mid]
		}
		return (copied[mid-1] + copied[mid]) / 2
	}
}

func rankBefore(rule SelectionRule, criteria []RankCriterion, netA int, valsA []float64, routeA string, netB int, valsB []float64, routeB string) bool {
	if rule.OperatorPicks.Position == "before_readings" {
		if netA != netB {
			return netA > netB
		}
	}
	for i, c := range criteria {
		a, b := valsA[i], valsB[i]
		if a == b {
			continue
		}
		switch c.Direction {
		case "asc":
			return a < b
		case "desc":
			return a > b
		}
	}
	if rule.OperatorPicks.Position == "after_readings" && netA != netB {
		return netA > netB
	}
	// route_id_asc tie break
	return routeA < routeB
}

func describeOrdering(rule SelectionRule, criteria []RankCriterion) []string {
	out := []string{}
	if rule.OperatorPicks.Position == "before_readings" {
		out = append(out, "operator_pick_net_wins desc")
	}
	for _, c := range criteria {
		criterion := c.Metric + " " + c.Direction
		if c.Aggregation != "" {
			criterion += " (" + c.Aggregation + ")"
		}
		out = append(out, criterion)
	}
	if rule.OperatorPicks.Position == "after_readings" {
		out = append(out, "operator_pick_net_wins desc")
	}
	out = append(out, "route_id asc")
	return out
}

// ExplainChoice returns the rule, evidence rows and trace behind the live
// choice for a cell.
func ExplainChoice(ctx context.Context, store *Store, rule SelectionRule, req ChoiceRequest) (Explanation, error) {
	choice, err := Select(ctx, store, rule, req)
	if err != nil {
		return Explanation{}, err
	}
	criteria := rule.Ranking[string(req.Job)]
	summary := fmt.Sprintf("Rule %s (%s, arithmetic=%s, default aggregation=%s) chose route %s for job %s on %s/%s.",
		rule.ID, choice.RuleSHA256[:12], rule.Arithmetic, rule.Aggregation, choice.RouteID, req.Job, req.Platform, req.Condition)
	if choice.Degraded {
		summary += " DEGRADED fallback: " + choice.Reason
	} else {
		summary += " Ordering: " + strings.Join(choice.Ordering, " > ") + "."
	}
	var evidenceLines []string
	for _, c := range choice.Candidates {
		status := "eligible"
		if !c.Eligible {
			status = "rejected(" + strings.Join(c.RejectionReasons, ";") + ")"
		}
		values := make([]string, 0, len(criteria))
		for _, criterion := range criteria {
			if v, ok := c.Values[criterion.Metric]; ok {
				values = append(values, fmt.Sprintf("%s=%g", criterion.Metric, v))
			}
		}
		sort.Strings(values)
		line := fmt.Sprintf("route=%s status=%s operator_net_wins=%d takes=%s readings=[%s]",
			c.RouteID, status, c.OperatorNetWins, strings.Join(c.TakeIDs, ","), strings.Join(values, ", "))
		if c.RouteID == choice.RouteID && !choice.Degraded {
			line += " selected=true"
		}
		if len(c.DefectFailures) > 0 {
			line += " defect_failures=" + strings.Join(c.DefectFailures, ",")
		}
		evidenceLines = append(evidenceLines, line)
	}
	if len(evidenceLines) == 0 {
		evidenceLines = append(evidenceLines, "no takes or readings exist for this cell")
	}
	return Explanation{
		Choice: choice, Summary: summary, Evidence: evidenceLines,
		Rule: RuleSummary{
			ID: rule.ID, SHA256: choice.RuleSHA256, Arithmetic: rule.Arithmetic, Aggregation: rule.Aggregation,
			Dictation: rule.Dictation, Eligibility: rule.Eligibility, Operator: rule.OperatorPicks, Ranking: criteria,
			TieBreak: rule.TieBreak, Fallback: rule.Fallback,
		},
	}, nil
}

// SelectionTable evaluates choices for several conditions using the same
// rule and store.
func SelectionTable(ctx context.Context, store *Store, rule SelectionRule, job Job, platform string, conditions []string) (map[string]map[string]any, error) {
	table := map[string]map[string]any{}
	for _, condition := range conditions {
		choice, err := Select(ctx, store, rule, ChoiceRequest{Job: job, Platform: platform, Condition: condition})
		if err != nil {
			return nil, err
		}
		table[condition] = map[string]any{
			"route_id": choice.RouteID,
			"degraded": choice.Degraded,
			"reason":   choice.Reason,
		}
	}
	return table, nil
}

func maxAbsFloat(v float64) float64 { return math.Abs(v) }
