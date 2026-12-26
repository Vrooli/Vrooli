package execution

import (
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

type Step struct {
	ID                   string         `json:"id"`
	Kind                 string         `json:"kind"`
	RequiredCapabilities []string       `json:"required_capabilities"`
	Target               string         `json:"target"`
	TimeoutMS            int64          `json:"timeout_ms"`
	Arguments            map[string]any `json:"arguments"`
	Preconditions        []Condition    `json:"preconditions,omitempty"`
	Postconditions       []Condition    `json:"postconditions,omitempty"`
	ObservationRequired  bool           `json:"observation_required,omitempty"`
	RetryBudget          int            `json:"retry_budget,omitempty"`
	IdempotencyKey       string         `json:"idempotency_key,omitempty"`
}

type Condition struct {
	Kind     string `json:"kind"`
	Target   string `json:"target,omitempty"`
	Expected any    `json:"expected,omitempty"`
}

type Flow struct {
	ID                     string `json:"id"`
	Name                   string `json:"name"`
	Steps                  []Step `json:"steps"`
	Transport              string `json:"transport,omitempty"`
	RequireUnlocked        bool   `json:"require_unlocked,omitempty"`
	AuthProfileID          string `json:"auth_profile_id,omitempty"`
	AllowUnredactedCapture bool   `json:"allow_unredacted_capture"`
	RedactSensitiveContent bool   `json:"redact_sensitive_content,omitempty"`
	SuppressActuation      bool   `json:"suppress_actuation,omitempty"`
	MaxDurationMS          int64  `json:"max_duration_ms,omitempty"`
	RetryBudget            int    `json:"retry_budget,omitempty"`
	ApplicationID          string `json:"application_id,omitempty"`
	ApplicationRevision    string `json:"application_revision,omitempty"`
	RestoreInitialState    bool   `json:"-"`
	// RequestStartedAt is supplied by the one-call capture boundary so its
	// request-to-verified timing includes preparation and capture duration. It
	// is ephemeral and must not be persisted with reusable flows.
	RequestStartedAt time.Time `json:"-"`
}
type GapReport struct {
	Runnable bool     `json:"runnable"`
	Gaps     []string `json:"gaps"`
	Warnings []string `json:"warnings"`
}

// OperationOutcome keeps the adapter result, fresh readback and explicit
// postcondition separate. An adapter error is not proof that an effect was
// rejected, and a matching current state does not prove that this operation
// caused it.
type OperationOutcome struct {
	Action              string `json:"action"`
	DispatchStatus      string `json:"dispatch_status"`    // not_attempted | acknowledged | adapter_error | rejected | not_applicable
	ObservationStatus   string `json:"observation_status"` // not_requested | matching | mismatching | unavailable | persisted
	ObservationSource   string `json:"observation_source,omitempty"`
	ObservedState       string `json:"observed_state,omitempty"`
	PostconditionStatus string `json:"postcondition_status"` // not_requested | verified | failed | unavailable
	CausalityStatus     string `json:"causality_status"`     // unproven | not_applicable
}

func NewOperationOutcome(action string) OperationOutcome {
	return OperationOutcome{
		Action:              action,
		DispatchStatus:      "not_attempted",
		ObservationStatus:   "not_requested",
		PostconditionStatus: "not_requested",
		CausalityStatus:     "unproven",
	}
}

type Chapter struct {
	ID              string                `json:"id"`
	Title           string                `json:"title"`
	Disposition     string                `json:"disposition"`
	Message         string                `json:"message"`
	EvidenceIDs     []string              `json:"evidence_ids,omitempty"`
	FailureClass    string                `json:"failure_class,omitempty"`
	FailureCode     string                `json:"failure_code,omitempty"`
	Attempts        int                   `json:"attempts,omitempty"`
	ArtifactInstall *ArtifactInstallProof `json:"artifact_install,omitempty"`
	Outcome         *OperationOutcome     `json:"outcome,omitempty"`
}

type ArtifactInstallProof struct {
	ImmutableRef                      string            `json:"immutable_ref"`
	ArtifactChecksum                  string            `json:"artifact_checksum,omitempty"`
	APKChecksum                       string            `json:"apk_checksum,omitempty"`
	SigningCertificateSHA256          string            `json:"signing_certificate_sha256,omitempty"`
	InstalledSigningCertificateSHA256 string            `json:"installed_signing_certificate_sha256,omitempty"`
	PackageName                       string            `json:"package_name"`
	VersionName                       string            `json:"version_name,omitempty"`
	VersionCode                       int64             `json:"version_code,omitempty"`
	InstalledVersionCode              int64             `json:"installed_version_code,omitempty"`
	InstallAccepted                   bool              `json:"install_accepted"`
	Installed                         bool              `json:"installed"`
	InstalledVersion                  string            `json:"installed_version,omitempty"`
	PostInstallVerified               bool              `json:"post_install_verified"`
	PostErrorReadbackStatus           string            `json:"post_error_readback_status,omitempty"`
	Outcome                           *OperationOutcome `json:"outcome,omitempty"`
}
type Resolution struct {
	Target        string  `json:"target"`
	Rung          string  `json:"rung"`
	Confidence    float64 `json:"confidence"`
	Source        string  `json:"source,omitempty"`
	FreshnessMS   int64   `json:"freshness_ms,omitempty"`
	ObservationMS int64   `json:"observation_ms,omitempty"`
	ObservationUS int64   `json:"observation_us,omitempty"`
}
type RunResult struct {
	RunID            string                      `json:"run_id"`
	Disposition      string                      `json:"disposition"`
	Chapters         []Chapter                   `json:"chapters"`
	Resolutions      []Resolution                `json:"resolutions"`
	Evidence         []evidence.Reference        `json:"evidence"`
	Restoration      []sessions.RestorationEvent `json:"restoration,omitempty"`
	Incomplete       bool                        `json:"incomplete,omitempty"`
	DisconnectReason string                      `json:"disconnect_reason,omitempty"`
	DisconnectStep   string                      `json:"disconnect_step,omitempty"`
	Binding          RunBinding                  `json:"binding"`
	// RouteCapture reports automatic router outcome capture when the run was
	// bound to a persisted benchmark route decision.
	RouteCapture *routecapture.Result `json:"route_capture,omitempty"`
	// NextActions are exact commands that resolve a capability gap or failure.
	NextActions []string `json:"next_actions,omitempty"`
}

type RunBinding struct {
	DeviceID            string `json:"device_id"`
	Transport           string `json:"transport"`
	LeaseID             string `json:"lease_id,omitempty"`
	LeaseEpoch          uint64 `json:"lease_epoch,omitempty"`
	ApplicationID       string `json:"application_id,omitempty"`
	ApplicationRevision string `json:"application_revision,omitempty"`
	SavedFlowID         string `json:"saved_flow_id,omitempty"`
	SavedFlowVersion    int32  `json:"saved_flow_version,omitempty"`
	ContextKey          string `json:"context_key,omitempty"`
}
