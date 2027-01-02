// Package evidence owns Audio Tools' single self-assessment store: frozen
// cases, candidate takes, sensor readings, operator picks, fallback records,
// drift canaries and route profile measurements. The selection rule is data
// (rule.json), the sensor thresholds are data (sensors.json), and this
// package contains only the pure evaluators and the SQLite persistence seam.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Job names the user-visible audio job.
type Job string

const (
	JobDictate  Job = "dictate"
	JobSpeak    Job = "speak"
	JobClone    Job = "clone"
	JobConverse Job = "converse"
)

// RequiredJobs are the jobs with sensors proved in AU4. The broader product
// vocabulary (transcribe, direct) routes through the same store and rule.
var RequiredJobs = []Job{JobDictate, JobSpeak, JobClone, JobConverse}

// Case is a frozen input for one job.
type Case struct {
	ID        string `json:"id"`
	Job       Job    `json:"job"`
	CaseKey   string `json:"case_key"`
	SourceRef string `json:"source_ref"`
	Frozen    bool   `json:"frozen"`
	CreatedAt string `json:"created_at"`
}

// Take is one candidate setup's result on one case in one condition.
type Take struct {
	ID          string         `json:"id"`
	CaseID      string         `json:"case_id"`
	Job         Job            `json:"job"`
	RouteID     string         `json:"route_id"`
	Platform    string         `json:"platform"`
	Condition   string         `json:"condition"`
	Fingerprint string         `json:"fingerprint"`
	ProducerRef string         `json:"producer_ref"`
	LatencyMs   float64        `json:"latency_ms"`
	AudioPath   string         `json:"audio_path"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   string         `json:"created_at"`
}

// Reading is one sensor metric on one take. Kind distinguishes ranking
// quality signals from defect floors (including naturalness floors, which
// can reject a take but never rank one).
type Reading struct {
	ID         string         `json:"id"`
	TakeID     string         `json:"take_id"`
	SensorID   string         `json:"sensor_id"`
	Metric     string         `json:"metric"`
	Value      float64        `json:"value"`
	Passed     bool           `json:"passed"`
	Kind       string         `json:"kind"`
	Detail     map[string]any `json:"detail,omitempty"`
	ObservedAt string         `json:"observed_at"`
}

// OperatorPick is one blind-pair preference between two takes.
type OperatorPick struct {
	ID            string `json:"id"`
	Job           Job    `json:"job"`
	WinnerTakeID  string `json:"winner_take_id"`
	LoserTakeID   string `json:"loser_take_id"`
	WinnerRouteID string `json:"winner_route_id"`
	LoserRouteID  string `json:"loser_route_id"`
	Note          string `json:"note"`
	Operator      string `json:"operator"`
	PickedAt      string `json:"picked_at"`
}

// Fallback records every degraded choice or producer fallback with its cause.
type Fallback struct {
	ID               string `json:"id"`
	Job              Job    `json:"job"`
	Platform         string `json:"platform"`
	Condition        string `json:"condition"`
	RequestedRouteID string `json:"requested_route_id"`
	FallbackRouteID  string `json:"fallback_route_id"`
	Cause            string `json:"cause"`
	Source           string `json:"source"`
	SourceRef        string `json:"source_ref"`
	CreatedAt        string `json:"created_at"`
}

// CanaryRun records a drift-triggered canary evaluation and whether the
// selection table changed (or why it did not).
type CanaryRun struct {
	ID                string         `json:"id"`
	Job               Job            `json:"job"`
	Platform          string         `json:"platform"`
	Condition         string         `json:"condition"`
	PreviousCondition string         `json:"previous_condition"`
	DeviceClass       string         `json:"device_class"`
	Trigger           string         `json:"trigger"`
	Status            string         `json:"status"`
	Changed           bool           `json:"changed"`
	Table             map[string]any `json:"table"`
	Reason            string         `json:"reason"`
	RunAt             string         `json:"run_at"`
}

// RouteProfile is a measured cold/warm/peak route fact.
type RouteProfile struct {
	RouteID    string  `json:"route_id"`
	Platform   string  `json:"platform,omitempty"`
	Condition  string  `json:"condition,omitempty"`
	Phase      string  `json:"phase"`
	LatencyMs  float64 `json:"latency_ms"`
	MemoryMB   float64 `json:"memory_mb"`
	DiskMB     float64 `json:"disk_mb"`
	CostMicros int64   `json:"cost_micros"`
	Source     string  `json:"source"`
	MeasuredAt string  `json:"measured_at"`
}

func stableID(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func marshalJSON(value any) string {
	if value == nil {
		return "{}"
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}

func unmarshalJSONObject(raw string) map[string]any {
	var out map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}
