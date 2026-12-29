package ops

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"audio-tools/internal/evidence"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/quality"
	"audio-tools/internal/transcriptmetrics"
)

// A cohort is independently supplied. An absent recording or route cannot
// silently disappear from every arm. This command never publishes a winner.
type cohort struct {
	TransferCohorts map[string]string `json:"transfer_cohorts,omitempty"`
	Platform        string            `json:"platform,omitempty"`
	RoutePlatforms  map[string]string `json:"route_platforms,omitempty"`
	Baseline        string            `json:"baseline"`
	Routes          map[string]string `json:"routes"`
	Cases           []struct {
		Background string `json:"background_text,omitempty"`
		Key        string `json:"case_key"`
		Source     string `json:"source_id,omitempty"`
		Condition  string `json:"condition"`
		Audio      string `json:"audio_sha256"`
		Reference  string `json:"reference_text"`
		NoTarget   bool   `json:"no_target"`
	} `json:"cases"`
}

// SourceComparison keeps wins and regressions visible even when their edit
// deltas cancel across acoustic variants of one original recording.
type SourceComparison struct {
	Regressions *RegressionCost `json:"regression_cost,omitempty"`
	NoTarget    bool            `json:"no_target"`
	Variants    int             `json:"variants"`
	Better      int             `json:"fewer_errors"`
	Worse       int             `json:"more_errors"`
	ErrorDelta  int             `json:"error_delta"`
}

// RegressionCost counts only additional errors, before offsets from gains.
type RegressionCost struct {
	Total        int `json:"total"`
	WorstVariant int `json:"worst_variant"`
}

type ComparisonReport struct {
	AfterTextPolicy *ComparisonReport                       `json:"after_default_unary_text_policy,omitempty"`
	Influence       map[string]SpeechInfluence              `json:"speech_source_influence,omitempty"`
	Transfer        *TransferReport                         `json:"transfer,omitempty"`
	BySource        map[string]map[string]*SourceComparison `json:"by_source,omitempty"`
	Scope           string                                  `json:"scope"`
	Baseline        string                                  `json:"baseline"`
	Platform        string                                  `json:"platform"`
	RoutePlatforms  map[string]string                       `json:"route_platforms,omitempty"`
	Routes          map[string]string                       `json:"routes"`
	Conditions      map[string]map[string]*comparison       `json:"conditions"`
}

// CaseDifference carries no transcript or audio. Errors are word edits for
// speech and the binary false-insertion reading for a no-target control.
type CaseDifference struct {
	TextChange     string                               `json:"text_change,omitempty"`
	Background     *transcriptmetrics.BackgroundOverlap `json:"background_overlap,omitempty"`
	Substitutions  int                                  `json:"substitutions,omitempty"`
	WordInsertions int                                  `json:"word_insertions,omitempty"`
	Deletions      int                                  `json:"deletions,omitempty"`
	Rule           string                               `json:"suppression_rule,omitempty"`
	PolicyDelta    *int                                 `json:"policy_error_delta,omitempty"`
	FilterFloor    *int                                 `json:"filter_floor,omitempty"`
	Repetition     *transcriptmetrics.Repetition        `json:"repetition,omitempty"`
	Key            string                               `json:"case_key"`
	NoTarget       bool                                 `json:"no_target"`
	Words          int                                  `json:"words"`
	Errors         int                                  `json:"errors"`
	ErrorDelta     int                                  `json:"error_delta"`
	LatencyDeltaMs *float64                             `json:"latency_delta_ms,omitempty"`
}

// SuppressionImpact compares the same route before and after suppression.
// Control events and speech word edits have different units.
type SuppressionImpact struct {
	Speech    int `json:"speech_dropped"`
	ExactLost int `json:"exact_lost"`
	Added     int `json:"edits_added"`
	Removed   int `json:"edits_removed"`
	Prevented int `json:"false_insertions_prevented"`
}

// TextDrift counts changes even when the error total stays the same.
type TextDrift struct {
	Changed           int `json:"changed"`
	NormalizedChanged int `json:"normalized_changed"`
	EqualErrors       int `json:"changed_at_equal_errors"`
}

type comparison struct {
	TextDrift      *TextDrift                     `json:"text_drift,omitempty"`
	WordOverlap    *transcriptmetrics.WordOverlap `json:"word_overlap,omitempty"`
	Suppression    map[string]*SuppressionImpact  `json:"suppression,omitempty"`
	FilterFloor    *int                           `json:"filter_floor,omitempty"`
	Cases          []CaseDifference               `json:"paired_cases,omitempty"`
	P95Ms          *float64                       `json:"p95_latency_ms,omitempty"`
	latencies      []float64
	Words          int      `json:"words"`
	Substitutions  int      `json:"substitutions"`
	WordInsertions int      `json:"word_insertions"`
	Deletions      int      `json:"deletions"`
	Empty          []string `json:"no_recognized_words,omitempty"`
	Edits          int      `json:"edits"`
	WER            *float64 `json:"wer,omitempty"`
	Positive       int      `json:"positive"`
	Exact          int      `json:"normalized_exact"`
	Controls       int      `json:"controls"`
	Insertions     int      `json:"false_insertions"`
	Better         int      `json:"fewer_errors"`
	Worse          []string `json:"more_errors,omitempty"`
}

func (a *comparison) addSuppression(row outcome, noTarget bool) {
	if row.rule == "" {
		return
	}
	if a.Suppression == nil {
		a.Suppression = make(map[string]*SuppressionImpact)
	}
	if a.Suppression[row.rule] == nil {
		a.Suppression[row.rule] = &SuppressionImpact{}
	}
	impact := a.Suppression[row.rule]
	if noTarget {
		impact.Prevented += row.rawErrors - row.errors
	} else {
		impact.Speech++
		if row.rawErrors == 0 && row.errors > 0 {
			impact.ExactLost++
		}
		impact.Added += max(0, row.errors-row.rawErrors)
		impact.Removed += max(0, row.rawErrors-row.errors)
	}
}

type pairKey struct{ condition, key string }

func CompareDictation(planPath, recordsPath string) (*ComparisonReport, error) {
	return ComparisonOptions{}.CompareDictation(planPath, recordsPath)
}

type ComparisonOptions struct {
	TextDrift       bool
	WordOverlap     bool
	TextPolicy      bool
	SourceInfluence bool
	TransferSHA256  string
	PairedCases     bool
	PhraseDeltas    bool
	FilterBound     bool
}

func (opts ComparisonOptions) CompareDictation(planPath, recordsPath string) (*ComparisonReport, error) {
	opts.PairedCases = opts.PairedCases || opts.PhraseDeltas
	data, err := os.ReadFile(planPath)
	if err != nil {
		return nil, err
	}
	if opts.TransferSHA256 != "" && fmt.Sprintf("%x", sha256.Sum256(data)) != opts.TransferSHA256 {
		return nil, fmt.Errorf("speech transfer plan digest mismatch")
	}
	var plan cohort
	if err = json.Unmarshal(data, &plan); err != nil {
		return nil, err
	}
	cases, err := plan.index()
	if err != nil {
		return nil, err
	}
	sensors, err := evidence.LoadSensors()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(recordsPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	var policy quality.Policy
	var filtered []map[string]outcome
	if opts.TextPolicy {
		policy = quality.New(stt.Defaults(), nil, nil)
		filtered = make([]map[string]outcome, len(plan.Cases))
	}
	results := make([]map[string]outcome, len(plan.Cases))
	seen := map[[2]string]bool{}
	for n := 1; ; n++ {
		var rec ProducerRecord
		if err := decoder.Decode(&rec); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("record %d: %w", n, err)
		}
		// A single attempt can serve both the device-specific store and
		// acoustic comparisons. Older exports supplied only condition.
		slice := rec.AcousticCondition
		if slice == "" {
			slice = rec.Condition
		}
		i, ok := cases[pairKey{slice, rec.CaseKey}]
		id := [2]string{rec.Producer, rec.RecordID}
		if !ok || rec.Job != evidence.JobDictate || !rec.Completed || rec.Platform != plan.platformFor(rec.RouteID) || rec.Fingerprint == "" || plan.Routes[rec.RouteID] != rec.Fingerprint || rec.RecordID == "" || rec.Producer == "" || seen[id] {
			return nil, fmt.Errorf("record %d: unexpected, duplicate or incomplete attempt", n)
		}
		seen[id] = true
		c := plan.Cases[i]
		if _, exists := results[i][rec.RouteID]; exists || c.Audio != rec.AudioSHA256 || c.Reference != rec.ReferenceText || c.NoTarget != rec.NoTarget {
			return nil, fmt.Errorf("record %d: duplicate or mismatched case", n)
		}
		row, err := opts.scoreRecord(sensors, rec, c.Background)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", n, err)
		}
		if opts.TextPolicy {
			original := rec.HypothesisText
			decision := policy.Apply(context.Background(), original, "", nil, nil)
			after := row
			if decision.Text != rec.HypothesisText {
				rec.HypothesisText = decision.Text
				after, err = opts.scoreRecord(sensors, rec, c.Background)
				if err != nil {
					return nil, fmt.Errorf("record %d after text policy: %w", n, err)
				}
			}
			if filtered[i] == nil {
				filtered[i] = map[string]outcome{}
			}
			if decision.Filtered && strings.TrimSpace(original) != "" {
				after.rule = decision.FilterReason
				if decision.SuppressionRule != "" {
					after.rule = decision.SuppressionRule
				}
				after.rawErrors = row.errors
			}
			filtered[i][rec.RouteID] = after
		}
		if results[i] == nil {
			results[i] = map[string]outcome{}
		}
		// Different execution backends have no shared latency contract.
		if plan.RoutePlatforms == nil {
			row.latency = rec.LatencyMs
		}
		results[i][rec.RouteID] = row
	}
	report, err := opts.summarize(plan, results)
	if err != nil {
		return nil, err
	}
	if opts.TextPolicy {
		report.AfterTextPolicy, err = opts.summarize(plan, filtered)
		if err != nil {
			return nil, err
		}
	}
	return report, nil
}

type textSignature struct {
	exact, normalized [sha256.Size]byte
}

func signature(text string) *textSignature {
	return &textSignature{
		exact:      sha256.Sum256([]byte(text)),
		normalized: sha256.Sum256([]byte(transcriptmetrics.Normalize(text, transcriptmetrics.DefaultNormalizeOptions()))),
	}
}

func (d *TextDrift) add(base, row outcome) string {
	if base.text.exact == row.text.exact {
		return "unchanged"
	}
	d.Changed++
	if base.errors == row.errors {
		d.EqualErrors++
	}
	if base.text.normalized == row.text.normalized {
		return "same_normalized_text"
	}
	d.NormalizedChanged++
	return "normalized_text_changed"
}

type outcome struct {
	text       *textSignature
	path       transcriptmetrics.WordPath
	background *transcriptmetrics.BackgroundOverlap
	rule       string
	rawErrors  int
	floor      *int
	repetition *transcriptmetrics.Repetition
	alignment  transcriptmetrics.WERResult
	errors     int
	latency    float64
}

func (opts ComparisonOptions) scoreRecord(sensors evidence.SensorConfig, rec ProducerRecord, background string) (outcome, error) {
	result, err := EvaluateProducerRecord(sensors, rec)
	if err != nil {
		return outcome{}, err
	}
	var row outcome
	if opts.TextDrift {
		row.text = signature(rec.HypothesisText)
	}
	if opts.PairedCases && background != "" {
		overlap := transcriptmetrics.CompareBackground(rec.ReferenceText, background, rec.HypothesisText)
		row.background = &overlap
	}
	if wer := result.Dictation; wer != nil {
		row.alignment, row.errors = *wer, wer.Total()
		if opts.WordOverlap {
			row.path = transcriptmetrics.ReferencePath(rec.ReferenceText, rec.HypothesisText)
		}
		if opts.FilterBound {
			floor := transcriptmetrics.FilterFloor(rec.ReferenceText, rec.HypothesisText)
			row.floor = &floor
		}
		if opts.PairedCases {
			row.repetition = transcriptmetrics.CompareRepetition(rec.ReferenceText, rec.HypothesisText)
			if row.repetition != nil && !opts.PhraseDeltas {
				row.repetition.MaxExtraCopies, row.repetition.MaxMissingCopies = 0, 0
			}
		}
	} else {
		idx := slices.IndexFunc(result.Readings, func(r evidence.Reading) bool { return r.Metric == "false_insertion" })
		if !rec.NoTarget || idx < 0 {
			return outcome{}, fmt.Errorf("missing dictation score")
		}
		row.errors = int(result.Readings[idx].Value)
	}

	return row, nil
}

func (opts ComparisonOptions) summarize(plan cohort, results []map[string]outcome) (*ComparisonReport, error) {
	var err error
	groups := map[string]map[string]*comparison{}
	bySource := map[string]map[string]*SourceComparison{}
	for i, c := range plan.Cases {
		if len(results[i]) != len(plan.Routes) {
			return nil, fmt.Errorf("incomplete pairs for %s/%s", c.Condition, c.Key)
		}
		if groups[c.Condition] == nil {
			groups[c.Condition] = map[string]*comparison{}
		}
		for route, row := range results[i] {
			g := groups[c.Condition]
			if g[route] == nil {
				g[route] = &comparison{}
			}
			a := g[route]
			a.addSuppression(row, c.NoTarget)
			if row.latency > 0 {
				a.latencies = append(a.latencies, row.latency)
			}
			if c.NoTarget {
				a.Controls++
				a.Insertions += row.errors
			} else {
				a.Positive++
				if opts.WordOverlap {
					if a.WordOverlap == nil {
						a.WordOverlap = &transcriptmetrics.WordOverlap{}
					}
					a.WordOverlap.Add(results[i][plan.Baseline].path, row.path)
				}
				if row.floor != nil {
					if a.FilterFloor == nil {
						a.FilterFloor = new(int)
					}
					*a.FilterFloor += *row.floor
				}
				a.Words += row.alignment.RefWords
				a.Substitutions += row.alignment.Substitutions
				a.WordInsertions += row.alignment.Insertions
				a.Deletions += row.alignment.Deletions
				if row.alignment.HypWords == 0 {
					a.Empty = append(a.Empty, c.Key)
				}
				a.Edits += row.errors
				if row.errors == 0 {
					a.Exact++
				}
			}
			base := results[i][plan.Baseline]
			baseline := base.errors
			var change string
			if opts.TextDrift {
				if a.TextDrift == nil {
					a.TextDrift = &TextDrift{}
				}
				change = a.TextDrift.add(base, row)
			}
			if opts.PairedCases {
				detail := CaseDifference{
					TextChange:     change,
					Background:     row.background,
					Substitutions:  row.alignment.Substitutions,
					WordInsertions: row.alignment.Insertions,
					Deletions:      row.alignment.Deletions,
					FilterFloor:    row.floor, Repetition: row.repetition, Key: c.Key, NoTarget: c.NoTarget, Words: row.alignment.RefWords, Errors: row.errors, ErrorDelta: row.errors - baseline}
				if row.rule != "" {
					delta := row.errors - row.rawErrors
					detail.Rule, detail.PolicyDelta = row.rule, &delta
				}
				if base.latency > 0 && row.latency > 0 {
					delta := row.latency - base.latency
					detail.LatencyDeltaMs = &delta
				}
				a.Cases = append(a.Cases, detail)
			}
			if c.Source != "" {
				if bySource[c.Source] == nil {
					bySource[c.Source] = map[string]*SourceComparison{}
				}
				routes := bySource[c.Source]
				if routes[route] == nil {
					routes[route] = &SourceComparison{NoTarget: c.NoTarget}
				}
				summary := routes[route]
				summary.Variants++
				delta := row.errors - baseline
				summary.ErrorDelta += delta
				if opts.PairedCases {
					if summary.Regressions == nil {
						summary.Regressions = &RegressionCost{}
					}
					cost := summary.Regressions
					cost.Total += max(0, delta)
					cost.WorstVariant = max(cost.WorstVariant, delta)
				}
				if row.errors < baseline {
					summary.Better++
				} else if row.errors > baseline {
					summary.Worse++
				}
			}
			if row.errors < baseline {
				a.Better++
			} else if row.errors > baseline {
				a.Worse = append(a.Worse, c.Key)
			}
		}
	}
	for _, routes := range groups {
		for _, a := range routes {
			if a.Words > 0 {
				rate := round6(float64(a.Edits) / float64(a.Words))
				a.WER = &rate
			}
			sort.Strings(a.Worse)
			sort.Strings(a.Empty)
			// Only report a nearest-rank percentile for complete timings.
			if n := len(a.latencies); n == a.Positive+a.Controls {
				sort.Float64s(a.latencies)
				p95 := a.latencies[(95*n-1)/100]
				a.P95Ms = &p95
			}
			a.latencies = nil
		}
	}
	scope := "paired_diagnostic"
	if plan.RoutePlatforms != nil {
		scope = "cross_platform_accuracy"
	}
	var transfer *TransferReport
	if opts.TransferSHA256 != "" {
		transfer, err = plan.transferReport(groups, opts.TransferSHA256)
		if err != nil {
			return nil, err
		}
	}
	var influence map[string]SpeechInfluence
	if opts.SourceInfluence {
		influence, err = plan.speechInfluence(bySource)
		if err != nil {
			return nil, err
		}
	}
	return &ComparisonReport{
		Influence: influence,
		Transfer:  transfer,
		Scope:     scope, Baseline: plan.Baseline, Platform: plan.Platform, RoutePlatforms: plan.RoutePlatforms,
		Routes: plan.Routes, Conditions: groups, BySource: bySource,
	}, nil
}

func (plan cohort) platformFor(route string) string {
	if plan.RoutePlatforms != nil {
		return plan.RoutePlatforms[route]
	}
	return plan.Platform
}

func (plan cohort) index() (map[pairKey]int, error) {
	if len(plan.Routes) < 2 || plan.Routes[plan.Baseline] == "" || len(plan.Cases) == 0 {
		return nil, fmt.Errorf("expected baseline, at least two routes and one case")
	}
	if plan.RoutePlatforms != nil && (plan.Platform != "" || len(plan.RoutePlatforms) != len(plan.Routes)) {
		return nil, fmt.Errorf("provide either one platform or one platform per route")
	}
	fingerprints := map[string]bool{}
	for route, fp := range plan.Routes {
		if strings.TrimSpace(plan.platformFor(route)) == "" {
			return nil, fmt.Errorf("missing platform for route %q", route)
		}
		if strings.TrimSpace(route) == "" || strings.TrimSpace(fp) == "" || fingerprints[fp] {
			return nil, fmt.Errorf("missing or repeated route identity")
		}
		fingerprints[fp] = true
	}
	cases := map[pairKey]int{}
	sourceIndex := map[string]int{}
	for i, c := range plan.Cases {
		key := pairKey{c.Condition, c.Key}
		if _, ok := cases[key]; ok || c.Key == "" || c.Condition == "" || len(c.Audio) != 64 {
			return nil, fmt.Errorf("duplicate or incomplete case %d", i)
		}
		if c.Source != "" {
			if strings.TrimSpace(c.Source) != c.Source {
				return nil, fmt.Errorf("invalid source ID at case %d", i)
			}
			if previous, ok := sourceIndex[c.Source]; ok {
				first := plan.Cases[previous]
				if first.NoTarget != c.NoTarget || first.Reference != c.Reference {
					return nil, fmt.Errorf("inconsistent reference or target for source at case %d", i)
				}
			}
			sourceIndex[c.Source] = i
		}
		cases[key] = i
	}
	return cases, nil
}
