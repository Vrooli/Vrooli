package learningruns

import "errors"

var (
	ErrInvalid  = errors.New("invalid learning run")
	ErrConflict = errors.New("request id reused with different intent")
	ErrNotFound = errors.New("learning report not found")
	ErrPending  = errors.New("learning run outcome is still being reconciled")
)

type Input struct {
	RequestID       string `json:"request_id"`
	Target          string `json:"target"`
	WorkflowID      string `json:"workflow_id"`
	WorkflowVersion int64  `json:"workflow_version"`
	DeviceID        string `json:"device_id"`
	ContextKey      string `json:"context_key"`
	FlowID          string `json:"flow_id"`
	FlowVersion     int64  `json:"flow_version"`
}

type OwnerReceipt struct {
	Reference string         `json:"reference,omitempty"`
	Identity  map[string]any `json:"identity,omitempty"`
	Status    string         `json:"status"`
}

type Comparison struct {
	Status      string         `json:"status"`
	From        string         `json:"from"`
	To          string         `json:"to"`
	Rows        []any          `json:"rows,omitempty"`
	Reliability map[string]any `json:"reliability,omitempty"`
	Unknown     string         `json:"unknown,omitempty"`
}

// Report is deliberately an honest projection. A field is null or explicitly
// unknown when the declared owner contract did not provide it.
type Report struct {
	Run          map[string]any `json:"run"`
	Measurements map[string]any `json:"measurements"`
	Comparison   map[string]any `json:"comparison"`
	Unknown      []string       `json:"unknown"`
}

type Envelope struct {
	ReportID string `json:"report_id"`
	Status   string `json:"status"`
	Report   Report `json:"report"`
}

type Record struct {
	ID, Actor, RequestID, IntentDigest, IntentJSON                 string
	Status, ProgramID, ProgramDigest, ComparisonDigest, ReportJSON string
	CreatedAt, UpdatedAt                                           string
}
