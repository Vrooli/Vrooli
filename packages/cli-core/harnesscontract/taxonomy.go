package harnesscontract

import (
	"fmt"
	"net/http"
	"strings"
)

// Observation is the structured evidence available when a run fails. Callers
// should fill every field they have; the classifier uses status and empty
// completion before free-text signals, because those are unambiguous.
type Observation struct {
	Error        string `json:"error,omitempty"`
	ErrorType    string `json:"error_type,omitempty"`
	Tool         string `json:"tool,omitempty"`
	Agent        string `json:"agent,omitempty"`
	HTTPStatus   int    `json:"http_status,omitempty"`
	FinishReason string `json:"finish_reason,omitempty"`
	Empty        bool   `json:"empty,omitempty"`
	HasToolCalls bool   `json:"has_tool_calls,omitempty"`
	Cancelled    bool   `json:"cancelled,omitempty"`
}

// Classification is the taxonomy answer. RetryAttempts is the budget the
// behavior model allows for this category.
type Classification struct {
	Category      string `json:"category"`
	Owner         string `json:"owner"`
	Retryable     bool   `json:"retryable"`
	Signal        string `json:"signal"`
	Remediation   string `json:"remediation"`
	Matched       string `json:"matched,omitempty"`
	RetryAttempts int    `json:"retry_attempts"`
}

// Classify applies the ordered taxonomy. Specific HTTP status codes and the
// empty-completion shape take precedence over substring matches so a message
// that happens to contain "timeout" cannot outrank a 401.
func (c *Contract) Classify(observation Observation) Classification {
	categoryID, matched := c.classifyID(observation)
	category, ok := c.Category(categoryID)
	if !ok {
		category, _ = c.Category(c.ErrorTaxonomy.Default)
	}
	return Classification{
		Category:      category.ID,
		Owner:         category.Owner,
		Retryable:     category.Retryable,
		Signal:        category.Signal,
		Remediation:   category.Remediation,
		Matched:       matched,
		RetryAttempts: c.RetryAttempts(category.ID),
	}
}

func (c *Contract) classifyID(observation Observation) (string, string) {
	if observation.Cancelled {
		return "cancelled", "observation.cancelled"
	}
	// A structured error type is the harness's own statement of what happened.
	// It outranks free text because the same words can appear in a log message
	// that means something else.
	errorType := strings.ToLower(strings.TrimSpace(observation.ErrorType))
	if category, ok := c.ErrorTaxonomy.StructuredTypes[errorType]; ok {
		return category, "error_type=" + errorType
	}
	switch {
	case observation.HTTPStatus == http.StatusUnauthorized, observation.HTTPStatus == http.StatusForbidden:
		return "provider_auth", fmt.Sprintf("http_status=%d", observation.HTTPStatus)
	case observation.HTTPStatus == http.StatusTooManyRequests:
		return "rate_limited", "http_status=429"
	case observation.HTTPStatus >= 500:
		return "provider_unavailable", fmt.Sprintf("http_status=%d", observation.HTTPStatus)
	}
	if observation.Empty && !observation.HasToolCalls {
		return "empty_completion", "empty assistant turn"
	}
	text := strings.ToLower(strings.Join([]string{
		firstLine(observation.Error),
		firstLine(observation.Tool),
		firstLine(observation.FinishReason),
	}, " "))
	if strings.TrimSpace(text) == "" {
		return c.ErrorTaxonomy.Default, ""
	}
	for _, category := range c.ErrorTaxonomy.Categories {
		for _, signal := range category.Signals {
			signal = strings.ToLower(strings.TrimSpace(signal))
			if signal != "" && strings.Contains(text, signal) {
				return category.ID, signal
			}
		}
	}
	return c.ErrorTaxonomy.Default, ""
}

// firstLine keeps free-text classification on the error's summary line. A tool
// error often embeds the model's arguments on later lines; treating that text as
// a signal is how "Add probe timeout…" once classified an invalid-argument error
// as a timeout.
func firstLine(value string) string {
	if index := strings.IndexByte(value, '\n'); index >= 0 {
		return value[:index]
	}
	return value
}

// RetryAttempts returns the budget for one category, falling back to the
// overall model maximum when the category has no explicit entry.
func (c *Contract) RetryAttempts(category string) int {
	if attempts, ok := c.Behavior.Retry.MaxAttemptsByCategory[category]; ok {
		return attempts
	}
	return c.Behavior.Retry.MaxAttempts
}
