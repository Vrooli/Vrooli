package strategy

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"seo-optimizer-api/internal/workspace"
)

// ValidateRecord applies the same contracts to UI, CLI and agent writes.
// Preview is read-only, so acceptance there does not authorize a later write.
func ValidateRecord(p workspace.Project, kind, key string, data json.RawMessage) error {
	goal := starter(p.Goal).Goal
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	switch kind {
	case "roadmap":
		var plan Plan
		if key != "current" || d.Decode(&plan) != nil || plan.Goal != goal {
			return errors.New("supply a current journey for this goal")
		}
		return plan.Validate()
	case "trial":
		var proposal struct {
			Rule   Rule    `json:"rule"`
			Probes []Probe `json:"probes"`
		}
		if key != "current" || d.Decode(&proposal) != nil {
			return errors.New("supply a private rule and its examples")
		}
		replay, err := Test(proposal.Rule, proposal.Probes)
		if err != nil {
			return err
		}
		if !replay.OK {
			return errors.New("the trial must match both positive and negative examples")
		}
	case "evidence":
		var o Observation
		if d.Decode(&o) != nil || o.Goal != goal || o.PlanRevision < 0 || !validSignal(o.Signal) || !validID.MatchString(o.ID) || strings.HasPrefix(o.ID, "capture-") || strings.TrimSpace(o.Source) == "" || strings.TrimSpace(o.Seen) == "" || o.TTL < 1 || o.TTL > 365 {
			return errors.New("supply dated, sourced evidence for a check in this journey")
		}
		if o.State != "pass" && o.State != "fail" && o.State != "unknown" {
			return errors.New("choose pass, fail or unknown")
		}
		t, err := time.Parse(time.RFC3339Nano, o.At)
		if err != nil {
			t, err = time.Parse(time.DateOnly, o.At)
		}
		if err != nil || t.After(time.Now()) {
			return errors.New("choose a valid observation date up to today")
		}
	}
	return nil
}
