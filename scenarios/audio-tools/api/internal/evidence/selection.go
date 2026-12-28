package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	Schema        string                     `json:"schema"`
	ID            string                     `json:"id"`
	Description   string                     `json:"description"`
	Arithmetic    string                     `json:"arithmetic"`
	Aggregation   string                     `json:"aggregation"`
	Eligibility   []EligibilityRule          `json:"eligibility"`
	OperatorPicks OperatorPicksRule          `json:"operator_picks"`
	Ranking       map[string][]RankCriterion `json:"ranking"`
	TieBreak      string                     `json:"tie_break"`
	Fallback      FallbackRule               `json:"fallback"`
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
	if err := json.Unmarshal(raw, &rule); err != nil {
		return SelectionRule{}, fmt.Errorf("parse selection rule: %w", err)
	}
	return rule, nil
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
	sum := sha256.Sum256(RuleJSON())
	return hex.EncodeToString(sum[:])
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
	seenGate := map[string]bool{}
	for _, gate := range rule.Eligibility {
		if strings.TrimSpace(gate.ID) == "" || strings.TrimSpace(gate.Kind) == "" {
			return errors.New("eligibility gate requires id and kind")
		}
		if seenGate[gate.ID] {
			return fmt.Errorf("duplicate eligibility gate %q", gate.ID)
		}
		seenGate[gate.ID] = true
		switch gate.Kind {
		case "platform_matches", "has_readings", "all_defect_floors_pass":
		default:
			return fmt.Errorf("unknown eligibility gate %q", gate.Kind)
		}
		if gate.Kind == "has_readings" && gate.Min < 1 {
			return errors.New("has_readings gate requires min >= 1")
		}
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
			if job == JobDictate {
				switch metric {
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
		if job == JobDictate && (!seenMetric["wer"] || !seenMetric["zero_edit_rate"]) {
			return fmt.Errorf("dictation requires WER and exact matches")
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
	Job        Job                   `json:"job"`
	Platform   string                `json:"platform"`
	Condition  string                `json:"condition"`
	RouteID    string                `json:"route_id"`
	Degraded   bool                  `json:"degraded"`
	Fallback   bool                  `json:"fallback"`
	Reason     string                `json:"reason"`
	RuleID     string                `json:"rule_id"`
	RuleSHA256 string                `json:"rule_sha256"`
	Ordering   []string              `json:"ordering"`
	Candidates []CandidateEvaluation `json:"candidates"`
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
	criteria, ok := rule.Ranking[string(req.Job)]
	if !ok {
		return Choice{}, fmt.Errorf("selection rule declares no ranking for job %q", req.Job)
	}
	evidenceRows, err := store.RouteEvidence(ctx, req.Job, req.Platform, req.Condition)
	if err != nil {
		return Choice{}, err
	}
	vetoes, err := store.ListRouteRejections(ctx, req.Job)
	if err != nil {
		return Choice{}, err
	}
	blocked := map[string][]string{}
	for _, v := range vetoes {
		blocked[v.RouteID] = append(blocked[v.RouteID], "rejected:"+v.Version+":"+v.Reason+" ("+v.ResultSHA256+")")
	}
	// Each route contributes at most one take per case. Include cases
	// from rejected candidates so a veto cannot shrink the comparison set.
	cases := map[string]bool{}
	noTarget := map[string]bool{}
	if req.Job == JobDictate {
		for _, ev := range evidenceRows {
			for _, tr := range ev.Takes {
				cases[tr.Take.CaseID] = true
				for _, r := range tr.Readings {
					if r.Metric == "false_insertion" {
						noTarget[tr.Take.CaseID] = true
					}
				}
			}
		}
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
	rejections := make([]string, 0)
	for i, ev := range evidenceRows {
		eval := CandidateEvaluation{
			RouteID: ev.RouteID, OperatorNetWins: ev.OperatorNet, DefectFailures: ev.DefectFailures,
			Values: map[string]float64{},
		}
		for _, tr := range ev.Takes {
			eval.TakeIDs = append(eval.TakeIDs, tr.Take.ID)
		}
		reasons := evaluateEligibility(rule, req, ev)
		if req.Condition == "unobserved" {
			reasons = append(reasons, "placement_unobserved")
		}
		if req.Job == JobDictate && len(ev.Takes) != len(cases) {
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
			stats, err := dictationTotals(ev.Takes, noTarget)
			if err != nil {
				reasons = append(reasons, err.Error())
			} else {
				eval.Values["wer"] = round6(float64(stats.edits) / float64(stats.words))
				eval.Values["zero_edit_rate"] = round6(float64(stats.exact) / float64(stats.positive))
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
			ranked = append(ranked, rankable{index: i, route: ev.RouteID, net: ev.OperatorNet, vals: vals})
		} else {
			rejections = append(rejections, ev.RouteID+": "+strings.Join(reasons, ","))
		}
		evals = append(evals, eval)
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
		Job: req.Job, Platform: req.Platform, Condition: req.Condition,
		RuleID: rule.ID, RuleSHA256: RuleSHA256(), Ordering: ordering, Candidates: evals,
	}
	if chosenIndex >= 0 {
		choice.RouteID = evals[chosenIndex].RouteID
		choice.Degraded = false
		choice.Fallback = false
		choice.Reason = fmt.Sprintf("selected %s by rule %s (%s)", choice.RouteID, rule.ID, strings.Join(ordering, " then "))
		return choice, nil
	}

	fallbackRoute := rule.Fallback.RouteByJob[string(req.Job)]
	if len(rejections) == 0 {
		rejections = append(rejections, "no measured takes for this cell")
	}
	reason := strings.NewReplacer(
		"{job}", string(req.Job),
		"{platform}", req.Platform,
		"{condition}", req.Condition,
		"{rejections}", strings.Join(rejections, "; "),
	).Replace(rule.Fallback.ReasonTemplate)
	reason += "; degraded fallback route " + fallbackRoute + " is not promoted by evidence"
	choice.RouteID = fallbackRoute
	choice.Degraded = true
	choice.Fallback = true
	choice.Reason = reason
	if req.WriteFallback {
		if _, err := store.RecordFallback(ctx, Fallback{
			Job: req.Job, Platform: req.Platform, Condition: req.Condition,
			RequestedRouteID: "", FallbackRouteID: fallbackRoute,
			Cause: reason, Source: "selection",
			SourceRef: fmt.Sprintf("%s/%s/%s", req.Job, req.Platform, req.Condition),
		}); err != nil {
			return Choice{}, fmt.Errorf("record degraded fallback: %w", err)
		}
	}
	return choice, nil
}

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

type dictationCounts struct{ words, edits, positive, exact int }

// Reconstruct the corpus denominator from the sensor's integer counts.
// Missing or contradictory evidence must not become a zero-error result.
func dictationTotals(takes []TakeWithReadings, noTarget map[string]bool) (dictationCounts, error) {
	var total dictationCounts
	for _, tr := range takes {
		var words, edits int
		var hasWER, hasExact, hasControl bool
		var exact float64
		invalid := fmt.Errorf("invalid_dictation_readings:%s", tr.Take.ID)
		for _, r := range tr.Readings {
			switch r.Metric {
			case "false_insertion":
				if hasControl || r.Kind != "defect_floor" || !r.Passed || r.Value != 0 {
					return total, invalid
				}
				hasControl = true
			case "wer":
				if hasWER {
					return total, invalid
				}
				hasWER = true
				for _, key := range []string{"ref_words", "substitutions", "insertions", "deletions"} {
					n, ok := r.Detail[key].(float64)
					if !ok || n < 0 || n > math.MaxInt32 || n != math.Trunc(n) {
						return total, invalid
					}
					if key == "ref_words" {
						words = int(n)
					} else {
						edits += int(n)
					}
				}
				if words == 0 || round6(float64(edits)/float64(words)) != r.Value {
					return total, invalid
				}
			case "zero_edit_rate":
				if hasExact {
					return total, invalid
				}
				hasExact = true
				exact = r.Value
			}
		}
		if noTarget[tr.Take.CaseID] {
			if !hasControl || hasWER || hasExact {
				return total, invalid
			}
			continue
		}
		if !hasWER || !hasExact || hasControl || (exact != 0 && exact != 1) || (edits == 0) != (exact == 1) {
			return total, invalid
		}
		total.positive++
		total.words += words
		total.edits += edits
		total.exact += int(exact)
	}
	if total.words == 0 {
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
		rule.ID, RuleSHA256()[:12], rule.Arithmetic, rule.Aggregation, choice.RouteID, req.Job, req.Platform, req.Condition)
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
			ID: rule.ID, SHA256: RuleSHA256(), Arithmetic: rule.Arithmetic, Aggregation: rule.Aggregation,
			Eligibility: rule.Eligibility, Operator: rule.OperatorPicks, Ranking: criteria,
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
