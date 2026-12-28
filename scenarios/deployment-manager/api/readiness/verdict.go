package readiness

import (
	"fmt"
	"strings"
	"time"
)

type SignalStatus string

const (
	SignalPassed        SignalStatus = "passed"
	SignalFailed        SignalStatus = "failed"
	SignalUnavailable   SignalStatus = "unavailable"
	SignalUnknown       SignalStatus = "unknown"
	SignalStale         SignalStatus = "stale"
	SignalWaived        SignalStatus = "waived"
	SignalNotApplicable SignalStatus = "not_applicable"
)

type Signal struct {
	ItemID              string       `json:"item_id"`
	Status              SignalStatus `json:"status"`
	Source              string       `json:"source"`
	Commit              string       `json:"commit,omitempty"`
	RunID               string       `json:"run_id,omitempty"`
	ObservedAt          time.Time    `json:"observed_at"`
	Detail              string       `json:"detail,omitempty"`
	ProducerVersion     string       `json:"producer_version,omitempty"`
	ArtifactDigest      string       `json:"artifact_digest,omitempty"`
	Target              string       `json:"target,omitempty"`
	Environment         string       `json:"environment,omitempty"`
	PolicyVersion       int          `json:"policy_version,omitempty"`
	Reference           string       `json:"reference,omitempty"`
	Applicability       string       `json:"applicability,omitempty"`
	ApplicabilityReason string       `json:"applicability_reason,omitempty"`
}

type Finding struct {
	ItemID   string       `json:"item_id"`
	Severity string       `json:"severity"`
	Status   SignalStatus `json:"status"`
	Message  string       `json:"message"`
	Signal   Signal       `json:"signal"`
}

type Verdict struct {
	Scenario  string    `json:"scenario"`
	Commit    string    `json:"commit"`
	Approved  bool      `json:"approved"`
	CheckedAt time.Time `json:"checked_at"`
	Findings  []Finding `json:"findings"`
}

// Aggregate joins producer-owned signals to the declarative checklist. A
// missing signal is a finding, never an implicit pass. Required failures and
// unknowns with required impact withhold approval; advisory failures remain
// visible without blocking; uncheckable checks stay as agent work.
func Aggregate(scenario, commit string, checklist Checklist, signals []Signal, now time.Time) (Verdict, error) {
	if err := checklist.Validate(); err != nil {
		return Verdict{}, err
	}
	return aggregateValidated(scenario, commit, checklist, signals, now)
}

// Preparation validates policy before resolving the candidate or calling any producer.
func aggregateValidated(scenario, commit string, checklist Checklist, signals []Signal, now time.Time) (Verdict, error) {
	if strings.TrimSpace(scenario) == "" || strings.TrimSpace(commit) == "" {
		return Verdict{}, fmt.Errorf("scenario and commit are required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	byItem, err := indexSignals(checklist, signals, commit)
	if err != nil {
		return Verdict{}, err
	}
	verdict := Verdict{Scenario: scenario, Commit: commit, CheckedAt: now.UTC(), Approved: true}
	for _, item := range checklist.Items {
		if finding := item.finding(byItem[item.ID], verdict.CheckedAt); finding != nil {
			verdict.Findings = append(verdict.Findings, *finding)
			if finding.Severity == "error" {
				verdict.Approved = false
			}
		}
	}
	return verdict, nil
}

func indexSignals(checklist Checklist, signals []Signal, commit string) (map[string]Signal, error) {
	byItem := make(map[string]Signal, len(signals))
	knownItems := checklist.ByID()
	for _, signal := range signals {
		if strings.TrimSpace(signal.ItemID) == "" || strings.TrimSpace(signal.Source) == "" || signal.ObservedAt.IsZero() {
			return nil, fmt.Errorf("signal requires item_id, source, and observed_at")
		}
		if _, ok := knownItems[signal.ItemID]; !ok {
			return nil, fmt.Errorf("signal %q does not belong to checklist", signal.ItemID)
		}
		switch signal.Status {
		case SignalPassed, SignalFailed, SignalUnavailable, SignalUnknown, SignalStale, SignalWaived, SignalNotApplicable:
		default:
			return nil, fmt.Errorf("signal %q has invalid status %q", signal.ItemID, signal.Status)
		}
		if _, exists := byItem[signal.ItemID]; exists {
			return nil, fmt.Errorf("duplicate signal for checklist item %q", signal.ItemID)
		}
		if err := signal.bindCommit(commit); err != nil {
			return nil, err
		}
		byItem[signal.ItemID] = signal
	}
	return byItem, nil
}

func (signal *Signal) bindCommit(commit string) error {
	if signal.Commit != "" && signal.Commit != commit {
		signal.Status = SignalStale
		if signal.Detail == "" {
			signal.Detail = fmt.Sprintf("signal belongs to commit %s, evaluated commit is %s", signal.Commit, commit)
		}
	}
	if signal.Status == SignalPassed && strings.TrimSpace(signal.Reference) == "" {
		return fmt.Errorf("passed signal %q requires a producer reference", signal.ItemID)
	}
	if signal.Status == SignalNotApplicable && strings.TrimSpace(signal.ApplicabilityReason) == "" {
		return fmt.Errorf("signal %q is not_applicable without a reason", signal.ItemID)
	}
	return nil
}

func (item Item) finding(signal Signal, now time.Time) *Finding {
	if signal.ItemID == "" {
		signal = Signal{ItemID: item.ID, Status: SignalUnknown, Source: "readiness-aggregator", ObservedAt: now, Detail: "no producer signal was returned"}
	}
	if expiry, ok := item.Expiry(signal.ObservedAt); ok && now.After(expiry) {
		signal.Status = SignalStale
		signal.Detail = fmt.Sprintf("evidence age exceeds %d seconds", item.Freshness.MaxAgeSeconds)
	}
	switch signal.Status {
	case SignalPassed, SignalWaived, SignalNotApplicable:
		return nil
	}
	severity := "error"
	if item.CleanRequirement == Advisory {
		severity = "advisory"
	}
	return &Finding{ItemID: item.ID, Severity: severity, Status: signal.Status, Message: findingMessage(item, signal), Signal: signal}
}

func findingMessage(item Item, signal Signal) string {
	detail := strings.TrimSpace(signal.Detail)
	if detail == "" {
		detail = string(signal.Status)
	}
	return fmt.Sprintf("%s: %s", item.Title, detail)
}
