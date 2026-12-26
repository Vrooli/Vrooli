package ops

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"audio-tools/internal/evidence"
	"audio-tools/internal/transcriptmetrics"
)

// A cohort is independently supplied. An absent recording or route cannot
// silently disappear from every arm. This command never publishes a winner.
type cohort struct {
	Platform       string            `json:"platform,omitempty"`
	RoutePlatforms map[string]string `json:"route_platforms,omitempty"`
	Baseline       string            `json:"baseline"`
	Routes         map[string]string `json:"routes"`
	Cases          []struct {
		Key       string `json:"case_key"`
		Source    string `json:"source_id,omitempty"`
		Condition string `json:"condition"`
		Audio     string `json:"audio_sha256"`
		Reference string `json:"reference_text"`
		NoTarget  bool   `json:"no_target"`
	} `json:"cases"`
}

// SourceComparison keeps wins and regressions visible even when their edit
// deltas cancel across acoustic variants of one original recording.
type SourceComparison struct {
	NoTarget   bool `json:"no_target"`
	Variants   int  `json:"variants"`
	Better     int  `json:"fewer_errors"`
	Worse      int  `json:"more_errors"`
	ErrorDelta int  `json:"error_delta"`
}

type ComparisonReport struct {
	BySource       map[string]map[string]*SourceComparison `json:"by_source,omitempty"`
	Scope          string                                  `json:"scope"`
	Baseline       string                                  `json:"baseline"`
	Platform       string                                  `json:"platform"`
	RoutePlatforms map[string]string                       `json:"route_platforms,omitempty"`
	Routes         map[string]string                       `json:"routes"`
	Conditions     map[string]map[string]*comparison       `json:"conditions"`
}

// CaseDifference carries no transcript or audio. Errors are word edits for
// speech and the binary false-insertion reading for a no-target control.
type CaseDifference struct {
	Key            string   `json:"case_key"`
	NoTarget       bool     `json:"no_target"`
	Words          int      `json:"words"`
	Errors         int      `json:"errors"`
	ErrorDelta     int      `json:"error_delta"`
	LatencyDeltaMs *float64 `json:"latency_delta_ms,omitempty"`
}

type comparison struct {
	Cases          []CaseDifference `json:"paired_cases,omitempty"`
	P95Ms          *float64         `json:"p95_latency_ms,omitempty"`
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

type pairKey struct{ condition, key string }

func CompareDictation(planPath, recordsPath string) (*ComparisonReport, error) {
	return ComparisonOptions{}.CompareDictation(planPath, recordsPath)
}

type ComparisonOptions struct {
	PairedCases bool
}

func (opts ComparisonOptions) CompareDictation(planPath, recordsPath string) (*ComparisonReport, error) {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return nil, err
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
	type outcome struct {
		alignment transcriptmetrics.WERResult
		errors    int
		latency   float64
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
		i, ok := cases[pairKey{rec.Condition, rec.CaseKey}]
		id := [2]string{rec.Producer, rec.RecordID}
		if !ok || rec.Job != evidence.JobDictate || !rec.Completed || rec.Platform != plan.platformFor(rec.RouteID) || rec.Fingerprint == "" || plan.Routes[rec.RouteID] != rec.Fingerprint || rec.RecordID == "" || rec.Producer == "" || seen[id] {
			return nil, fmt.Errorf("record %d: unexpected, duplicate or incomplete attempt", n)
		}
		seen[id] = true
		c := plan.Cases[i]
		if _, exists := results[i][rec.RouteID]; exists || c.Audio != rec.AudioSHA256 || c.Reference != rec.ReferenceText || c.NoTarget != rec.NoTarget {
			return nil, fmt.Errorf("record %d: duplicate or mismatched case", n)
		}
		result, err := EvaluateProducerRecord(sensors, rec)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", n, err)
		}
		var row outcome
		if wer := result.Dictation; wer != nil {
			row.alignment, row.errors = *wer, wer.Total()
		} else {
			idx := slices.IndexFunc(result.Readings, func(r evidence.Reading) bool { return r.Metric == "false_insertion" })
			if !rec.NoTarget || idx < 0 {
				return nil, fmt.Errorf("record %d: missing dictation score", n)
			}
			row.errors = int(result.Readings[idx].Value)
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
			if row.latency > 0 {
				a.latencies = append(a.latencies, row.latency)
			}
			if c.NoTarget {
				a.Controls++
				a.Insertions += row.errors
			} else {
				a.Positive++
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
			if opts.PairedCases {
				detail := CaseDifference{Key: c.Key, NoTarget: c.NoTarget, Words: row.alignment.RefWords, Errors: row.errors, ErrorDelta: row.errors - baseline}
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
				summary.ErrorDelta += row.errors - baseline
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
	return &ComparisonReport{
		Scope: scope, Baseline: plan.Baseline, Platform: plan.Platform, RoutePlatforms: plan.RoutePlatforms,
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
