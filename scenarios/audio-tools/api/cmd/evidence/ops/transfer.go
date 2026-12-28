package ops

import (
	"fmt"
	"strings"
)

// TransferReport contains full-precision pooled rates, never averages of
// rounded condition scores. Route IDs join to the parent fingerprint map.
type TransferReport struct {
	ManifestSHA string                        `json:"case_manifest_sha256"`
	Sources     map[string]int                `json:"source_counts"`
	Metrics     map[string]map[string]float64 `json:"metrics_by_route"`
}

func (p cohort) transferReport(groups map[string]map[string]*comparison, pin string) (*TransferReport, error) {
	metrics := map[string]string{"primary": "word_error_rate", "whisper": "word_error_rate.whisper", "ordinary": "word_error_rate.ordinary", "background": "false_insertion_rate.background"}
	if len(p.TransferCohorts) != len(groups) {
		return nil, fmt.Errorf("expected one transfer cohort per condition")
	}
	report := &TransferReport{ManifestSHA: pin, Sources: map[string]int{}, Metrics: map[string]map[string]float64{}}
	seen := map[string]bool{}
	sources := map[string]string{}
	for i, c := range p.Cases {
		group := p.TransferCohorts[c.Condition]
		if metrics[group] == "" || c.NoTarget != (group == "background") {
			return nil, fmt.Errorf("invalid transfer cohort or target status at case %d", i)
		}
		if strings.TrimSpace(c.Source) == "" || seen[c.Audio] {
			return nil, fmt.Errorf("missing source or repeated audio at case %d", i)
		}
		seen[c.Audio] = true
		if prev, ok := sources[c.Source]; ok {
			if prev != group {
				return nil, fmt.Errorf("source crosses transfer cohorts at case %d", i)
			}
		} else {
			sources[c.Source] = group
			report.Sources[group]++
		}
	}
	for route := range p.Routes {
		rates := map[string]float64{}
		for group, metric := range metrics {
			num, den := 0, 0
			for condition, assigned := range p.TransferCohorts {
				if group != assigned {
					continue
				}
				totals := groups[condition][route]
				if group == "background" {
					num += totals.Insertions
					den += totals.Controls
				} else {
					num += totals.Edits
					den += totals.Words
				}
			}
			if den == 0 {
				return nil, fmt.Errorf("no observations for transfer cohort %q", group)
			}
			rates[metric] = float64(num) / float64(den)
		}
		report.Metrics[route] = rates
	}
	return report, nil
}
