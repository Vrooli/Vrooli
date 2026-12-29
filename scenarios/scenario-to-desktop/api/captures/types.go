package captures

import "time"

// CaptureType identifies what a durable capture record contains.
type CaptureType string

const (
	CaptureScreenshot CaptureType = "screenshot"
	CaptureRecording  CaptureType = "recording"
	CaptureJourney    CaptureType = "journey"
	// CaptureWindowsEvidence is a path-free manifest summary for an imported
	// Windows lifecycle evidence pack. It is deliberately distinct from a
	// desktop validation journey so it cannot be read as a validation verdict.
	CaptureWindowsEvidence CaptureType = "windows_evidence"
)

// Capture holds metadata for a single persisted capture file.
type Capture struct {
	ID            string      `json:"id"`
	ScenarioName  string      `json:"scenario_name"`
	Type          CaptureType `json:"type"`
	Filename      string      `json:"filename"`
	FileSizeBytes int64       `json:"file_size_bytes"`
	Width         int         `json:"width,omitempty"`
	Height        int         `json:"height,omitempty"`
	DurationMs    int64       `json:"duration_ms,omitempty"`
	Checksum      string      `json:"checksum"`
	SourceSession string      `json:"source_session"`
	PipelineID    string      `json:"pipeline_id,omitempty"`
	VoidReason    string      `json:"void_reason,omitempty"`
	VoidedAt      *time.Time  `json:"voided_at,omitempty"`
	SupersededBy  string      `json:"superseded_by,omitempty"`
	CreatedAt     time.Time   `json:"created_at"`
	// CapturedAt is the observation time supplied by the producing run. It is
	// distinct from metadata persistence time for audit and run-window checks.
	CapturedAt time.Time `json:"captured_at"`
}

// CapturesSummary provides aggregate statistics for a scenario's captures.
type CapturesSummary struct {
	Count      int   `json:"count"`
	TotalBytes int64 `json:"total_bytes"`
}
