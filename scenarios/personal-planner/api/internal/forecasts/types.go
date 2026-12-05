package forecasts

import (
	"context"
	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
	"personal-planner/internal/workdeps"
)

const (
	AlgorithmVersion    = "deterministic-capacity-v4"
	FreshnessCurrent    = "current"
	FreshnessStale      = "stale_inputs"
	StateNoKnownWork    = "no_known_work"
	StateFeasible       = "feasible_in_scenario"
	StateBeyondHorizon  = "beyond_horizon"
	StateBlockedRelease = "blocked_unknown_release"
	RiskUnknown         = "unknown"
	RiskOnTrack         = "on_track"
	RiskElevated        = "elevated"
)

type Forecast struct {
	workOutlooks          []WorkOutlook
	GeneratedAt           string
	Freshness             string
	InputFingerprint      string
	HorizonStart          string
	HorizonEnd            string
	AlgorithmVersion      string
	CentralFinish         string
	CautiousFinish        string
	ResultState           string
	RiskState             string
	Explanation           string
	KnownWorkMinutes      int64
	CoveredWorkMinutes    int64
	UnassignedWorkMinutes int64
	UnplacedWorkMinutes   int64
	AvailableMinutes      int64
	ReserveMinutes        int64
	UnresolvedWorkCount   int64
	BlockedWorkCount      int64
	CommitmentOutlooks    []CommitmentOutlook
	InitiativeOutlooks    []InitiativeOutlook
	SnapshotID            string
	PreviousSnapshotID    string
	ChangeExplanation     string
}

type CommitmentInput struct {
	ID               string
	Result           string
	PromisedBoundary string
	ScenarioBoundary string
}

type CommitmentOutlook struct {
	ID               string
	Result           string
	PromisedBoundary string
	ScenarioBoundary string
	ForecastFinish   string
	RiskState        string
	Explanation      string
}

type SnapshotSummary struct {
	ID                 string
	GeneratedAt        string
	InputFingerprint   string
	HorizonStart       string
	HorizonEnd         string
	CentralFinish      string
	CautiousFinish     string
	ResultState        string
	RiskState          string
	Explanation        string
	PreviousSnapshotID string
	ChangeExplanation  string
}

type WorkDemand struct {
	Title                   string
	ID                      string
	Remaining               int64
	Known                   bool
	SourceManaged           bool
	CurrentSourceAllocation string
}

type Snapshot struct {
	StartDate         string
	Timezone          string
	Days              []calendar.ForecastDay
	LaterReservations map[string]int64
	Dependencies      workdeps.Graph
	Work              []WorkDemand
	Commitments       []CommitmentInput
	InitiativeLinks   []goals.ForecastLink
}

type WhatIf struct {
	AddWorkMinutes       *int64
	RemainingEffort      *EffortDraft
	Target               *TargetDraft
	Availability         *AvailabilityDraft
	PrioritizeInitiative *string
}

type InitiativeOutlook struct {
	ID, Title, ThroughDate string
	KnownMinutes           int64
	CoveredMinutes         int64
	ShortfallMinutes       int64
	UnknownWorkCount       int64
}

type EffortDraft struct {
	WorkItemID       string
	RemainingMinutes int64
}

type TargetDraft struct {
	CommitmentID, Boundary string
}

type AvailabilityDraft struct {
	Date                   string
	StartMinute, EndMinute int
	Protected              bool
}

type WorkOutlook struct {
	WorkItemID, Title, Finish         string
	RemainingMinutes, UnplacedMinutes int64
	Known                             bool
}

type WorkImpact struct {
	Baseline, Scenario WorkOutlook
}

type Comparison struct {
	Baseline, Scenario Forecast
	WorkImpacts        []WorkImpact
}

type Service interface {
	Get(context.Context, string, string, int) (Forecast, error)
	Preview(context.Context, string, string, int, WhatIf) (Comparison, error)
	List(context.Context, int) ([]SnapshotSummary, error)
}
