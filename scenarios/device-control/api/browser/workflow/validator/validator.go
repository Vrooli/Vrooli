// Package validator checks typed V2 workflows and serves published authoring metadata.
package validator

import "time"

// Validator runs semantic checks directly on a typed graph. Its zero value is ready for use.
type Validator struct{}

// IssueSeverity conveys validation severity.
type IssueSeverity string

const (
	// SeverityError indicates a blocking issue.
	SeverityError IssueSeverity = "error"
	// SeverityWarning indicates a non-blocking issue.
	SeverityWarning IssueSeverity = "warning"
)

// Issue represents a validation finding.
type Issue struct {
	Severity IssueSeverity `json:"severity"`
	Code     string        `json:"code"`
	Message  string        `json:"message"`
	NodeID   string        `json:"node_id,omitempty"`
	NodeType string        `json:"node_type,omitempty"`
	Field    string        `json:"field,omitempty"`
	Pointer  string        `json:"pointer,omitempty"`
	Hint     string        `json:"hint,omitempty"`
}

// Stats describe the validated workflow.
type Stats struct {
	NodeCount            int    `json:"node_count"`
	EdgeCount            int    `json:"edge_count"`
	SelectorCount        int    `json:"selector_count"`
	UniqueSelectorCount  int    `json:"unique_selector_count"`
	ElementWaitCount     int    `json:"element_wait_count"`
	HasMetadata          bool   `json:"has_metadata"`
	HasExecutionViewport bool   `json:"has_execution_viewport"`
	HasExecutionMode     bool   `json:"has_execution_mode"`
	ExecutionMode        string `json:"execution_mode,omitempty"`
}

// Result is returned after validation.
type Result struct {
	Valid         bool      `json:"valid"`
	Errors        []Issue   `json:"errors"`
	Warnings      []Issue   `json:"warnings"`
	Stats         Stats     `json:"stats"`
	SchemaVersion string    `json:"schema_version"`
	CheckedAt     time.Time `json:"checked_at"`
	DurationMs    int64     `json:"duration_ms"`
}
