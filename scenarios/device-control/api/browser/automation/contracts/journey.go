package contracts

import (
	"context"

	"github.com/google/uuid"
)

// JourneyReview is private runner wiring. The execution owns completion and
// the driver receives only the capture choices. It never sees verdict policy.
type JourneyReview struct {
	Capture     JourneyCapture
	Observation *JourneyObservation
	Complete    func(ctx context.Context, executionID uuid.UUID, observation *JourneyObservation, succeeded bool) error
}

// JourneyCapture is carried by the existing authenticated session start and
// close protocol. No raw console values, addresses, DOM or keyboard data.
type JourneyCapture struct {
	Console      bool     `json:"console"`
	Network      bool     `json:"network"`
	Interactions bool     `json:"interactions"`
	Checkpoints  []string `json:"checkpoints,omitempty"`
}

type JourneyObservation struct {
	ExecutionID    string         `json:"execution_id"`
	Incomplete     bool           `json:"incomplete,omitempty"`
	PointerMissing bool           `json:"pointer_missing,omitempty"`
	Steps          []JourneyStep  `json:"steps"`
	Clicks         []JourneyClick `json:"clicks,omitempty"`
}

type JourneyStep struct {
	PendingRequests int             `json:"pending_requests,omitempty"`
	Retry           bool            `json:"retry,omitempty"`
	FocusOrder      []int           `json:"focus_order,omitempty"`
	NodeID          string          `json:"node_id"`
	ConsoleErrors   int             `json:"console_errors,omitempty"`
	Warnings        int             `json:"warnings,omitempty"`
	Exceptions      int             `json:"exceptions,omitempty"`
	Requests        int             `json:"requests,omitempty"`
	Failed          int             `json:"failed,omitempty"`
	ExpectedOffline int             `json:"expected_offline,omitempty"`
	HTTP            []int           `json:"http,omitempty"`
	FocusMoves      int             `json:"focus_moves,omitempty"`
	FocusReturns    int             `json:"focus_returns,omitempty"`
	Axe             *AxeObservation `json:"axe,omitempty"`
}

type AxeObservation struct {
	Version    string         `json:"version"`
	Passes     int            `json:"passes"`
	Violations []AxeViolation `json:"violations"`
	Incomplete []string       `json:"incomplete"`
}
type AxeViolation struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

// JourneyClick holds CSS pixels from trusted events on the measured page.
// Segment changes on document, resize, scroll, frame or pointer-type changes.
type JourneyClick struct {
	Overshoot  *float64 `json:"overshoot,omitempty"`
	NodeID     string   `json:"node_id"`
	Segment    int      `json:"segment"`
	Pointer    string   `json:"pointer"`
	Target     int      `json:"target"`
	X          float64  `json:"x"`
	Y          float64  `json:"y"`
	Width      float64  `json:"width"`
	Height     float64  `json:"height"`
	ViewWidth  int      `json:"view_width"`
	ViewHeight int      `json:"view_height"`
	Samples    int      `json:"samples"`
	Travel     float64  `json:"travel"`
}
