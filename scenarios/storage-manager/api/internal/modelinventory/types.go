package modelinventory

import (
	"encoding/json"
	"time"

	"storage-manager/internal/providers"
)

// Policy describes the authority supported by the evidence for a root or model.
type Policy string

const (
	Automatic        Policy = "automatic"
	ApprovalRequired Policy = "approval_required"
	AlarmOnly        Policy = "alarm_only"
	Protected        Policy = "protected"
	Uncovered        Policy = "uncovered"
	Unknown          Policy = "unknown"
)

type Root struct {
	ID             string   `json:"id"`
	Owner          string   `json:"owner"`
	Entry          string   `json:"entry"`
	Kind           string   `json:"kind"`
	Path           string   `json:"path,omitempty"`
	CanonicalPath  string   `json:"canonical_path,omitempty"`
	Status         string   `json:"status"`
	AllocatedBytes *int64   `json:"allocated_bytes,omitempty"`
	BudgetBytes    *int64   `json:"budget_bytes,omitempty"`
	BudgetMaxAge   string   `json:"budget_max_age,omitempty"`
	SharedWith     []string `json:"shared_with,omitempty"`
	Evidence       string   `json:"evidence,omitempty"`
	Policy         Policy   `json:"policy"`
	PolicyReason   string   `json:"policy_reason"`
	hasFiles       bool
}

type Finding struct {
	Code           string `json:"code"`
	Severity       string `json:"severity"`
	RootID         string `json:"root_id"`
	Owner          string `json:"owner"`
	Path           string `json:"path,omitempty"`
	AllocatedBytes *int64 `json:"allocated_bytes,omitempty"`
	Message        string `json:"message"`
}

type Coverage struct {
	Status         string   `json:"status"`
	Scope          string   `json:"scope"`
	EntriesScanned int      `json:"entries_scanned"`
	MaxEntries     int      `json:"max_entries"`
	Excluded       []string `json:"excluded"`
	Evidence       []string `json:"evidence,omitempty"`
}

type ModelVerdict struct {
	Owner        string `json:"owner"`
	Model        string `json:"model"`
	Policy       Policy `json:"policy"`
	PolicyReason string `json:"policy_reason"`
}

type Runtime struct {
	Status        string                           `json:"status"`
	Evidence      string                           `json:"evidence,omitempty"`
	Decision      *providers.ModelEvictionDecision `json:"decision,omitempty"`
	Approval      string                           `json:"approval,omitempty"`
	Policy        *RuntimePolicy                   `json:"policy,omitempty"`
	ModelVerdicts []ModelVerdict                   `json:"model_verdicts,omitempty"`
}

type RuntimePolicy struct {
	CheckIntervalSeconds             int64    `json:"check_interval_seconds"`
	IdleWindowSeconds                int64    `json:"idle_window_seconds"`
	PressureIdleWindowSeconds        int64    `json:"pressure_idle_window_seconds"`
	PressureIdleMinimumSeconds       int64    `json:"pressure_idle_minimum_seconds,omitempty"`
	PressureIdleMinimumAtFreePercent *float64 `json:"pressure_idle_minimum_at_free_percent,omitempty"`
	BudgetEviction                   bool     `json:"budget_eviction"`
	NotifyBelowFreePercent           float64  `json:"notify_below_free_percent"`
	EvictBelowFreePercent            float64  `json:"evict_below_free_percent"`
	EvictUntilFreePercent            float64  `json:"evict_until_free_percent"`
	RegistryTagRefetchPenalty        float64  `json:"registry_tag_refetch_penalty"`
}

type ImageTools struct {
	Status        string          `json:"status"`
	Evidence      string          `json:"evidence,omitempty"`
	Report        json.RawMessage `json:"report,omitempty"`
	ModelVerdicts []ModelVerdict  `json:"model_verdicts,omitempty"`
}

type Receipt struct {
	ID             string   `json:"id,omitempty"`
	Owner          string   `json:"owner"`
	Model          string   `json:"model"`
	At             string   `json:"at"`
	Outcome        string   `json:"outcome"`
	Bytes          uint64   `json:"bytes"`
	BytesBasis     string   `json:"bytes_basis"`
	Digest         string   `json:"digest,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Error          string   `json:"error,omitempty"`
	Reacquire      []string `json:"reacquire,omitempty"`
	ReacquireExact *bool    `json:"reacquire_exact,omitempty"`
}

type ReceiptSource struct {
	Owner    string `json:"owner"`
	Status   string `json:"status"`
	Evidence string `json:"evidence,omitempty"`
}

type Report struct {
	ObservedAt     time.Time       `json:"observed_at"`
	Coverage       Coverage        `json:"coverage"`
	AllocatedBytes *int64          `json:"allocated_bytes,omitempty"`
	Roots          []Root          `json:"roots"`
	Findings       []Finding       `json:"findings"`
	Runtime        Runtime         `json:"runtime"`
	ImageTools     ImageTools      `json:"image_tools"`
	Receipts       []Receipt       `json:"receipts"`
	ReceiptSources []ReceiptSource `json:"receipt_sources"`
}

type RootChange struct {
	RootID                 string `json:"root_id"`
	PreviousAllocatedBytes *int64 `json:"previous_allocated_bytes,omitempty"`
	AllocatedDeltaBytes    *int64 `json:"allocated_delta_bytes,omitempty"`
	Evidence               string `json:"evidence,omitempty"`
}

type Comparison struct {
	Status          string       `json:"status"`
	PriorObservedAt *time.Time   `json:"prior_observed_at,omitempty"`
	Evidence        string       `json:"evidence,omitempty"`
	Roots           []RootChange `json:"roots"`
}
