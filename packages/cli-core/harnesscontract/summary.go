package harnesscontract

import (
	"sort"
	"strings"
)

// CategorySummary is one row of an error measurement.
type CategorySummary struct {
	Category  string   `json:"category"`
	Owner     string   `json:"owner"`
	Count     int      `json:"count"`
	Retryable bool     `json:"retryable"`
	Signal    string   `json:"signal"`
	Samples   []string `json:"samples,omitempty"`
}

// ErrorSummary is the aggregate signal feedback for a batch of observations.
// It answers which layer is failing, how often, how much retry budget the
// failures would consume, and which raw messages still fall through.
type ErrorSummary struct {
	Total          int               `json:"total"`
	Categories     []CategorySummary `json:"categories"`
	Owners         map[string]int    `json:"owners"`
	RetryableCount int               `json:"retryable_count"`
	RetryBudget    int               `json:"retry_budget"`
}

// maxSamplesPerCategory keeps a summary small while making an unclassified
// category actionable: an operator sees the raw message that needs a signal.
const maxSamplesPerCategory = 3

// Summarize classifies every observation and aggregates by category and owner.
// Categories are sorted by count, then id, so output is deterministic.
func (c *Contract) Summarize(observations []Observation) ErrorSummary {
	summary := ErrorSummary{Owners: map[string]int{}}
	counts := map[string]int{}
	classifications := map[string]Classification{}
	samples := map[string][]string{}
	sampled := map[string]map[string]bool{}
	for _, observation := range observations {
		got := c.Classify(observation)
		counts[got.Category]++
		classifications[got.Category] = got
		summary.Total++
		summary.Owners[got.Owner]++
		if got.Retryable {
			summary.RetryableCount++
		}
		summary.RetryBudget += got.RetryAttempts
		if label := observationLabel(observation); label != "" {
			if sampled[got.Category] == nil {
				sampled[got.Category] = map[string]bool{}
			}
			if !sampled[got.Category][label] && len(samples[got.Category]) < maxSamplesPerCategory {
				sampled[got.Category][label] = true
				samples[got.Category] = append(samples[got.Category], label)
			}
		}
	}
	categories := make([]string, 0, len(counts))
	for category := range counts {
		categories = append(categories, category)
	}
	sort.Slice(categories, func(i, j int) bool {
		if counts[categories[i]] != counts[categories[j]] {
			return counts[categories[i]] > counts[categories[j]]
		}
		return categories[i] < categories[j]
	})
	for _, category := range categories {
		got := classifications[category]
		summary.Categories = append(summary.Categories, CategorySummary{
			Category: category, Owner: got.Owner, Count: counts[category],
			Retryable: got.Retryable, Signal: got.Signal, Samples: samples[category],
		})
	}
	return summary
}

// observationLabel is the shortest raw text that explains one observation.
func observationLabel(observation Observation) string {
	for _, candidate := range []string{observation.Error, observation.ErrorType, observation.FinishReason} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return truncate(strings.Join(strings.Fields(trimmed), " "), 160)
		}
	}
	if observation.Cancelled {
		return "cancelled"
	}
	if observation.Empty {
		return "empty assistant turn"
	}
	return ""
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}
