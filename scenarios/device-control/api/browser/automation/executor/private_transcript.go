package executor

import "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"

// Keep typed failure checks (including an uncertain dispatch) effective
// without persisting a vendor message that can quote form input.
type privateStepError struct{ cause error }

func (privateStepError) Error() string   { return "The step failed. Private input details were omitted." }
func (e privateStepError) Unwrap() error { return e.cause }

// An allowlist protects the file writer and the live completion event alike.
// A result can reflect typed input via a URL, selector, assertion, screenshot
// or DOM label long after the original field has gone out of view.
func privateTranscript(o contracts.StepOutcome) contracts.StepOutcome {
	safe := contracts.StepOutcome{
		SchemaVersion: o.SchemaVersion, PayloadVersion: o.PayloadVersion, ExecutionID: o.ExecutionID,
		StepIndex: o.StepIndex, Attempt: o.Attempt, NodeID: o.NodeID, StepType: o.StepType,
		StartedAt: o.StartedAt, CompletedAt: o.CompletedAt, DurationMs: o.DurationMs, Success: o.Success,
		SelectorAttempted: o.SelectorAttempted, ElementBoundingBox: o.ElementBoundingBox, ClickPosition: o.ClickPosition,
	}
	if a := o.Assertion; a != nil {
		safe.Assertion = &contracts.AssertionOutcome{Success: a.Success, Negated: a.Negated, CaseSensitive: a.CaseSensitive}
	}
	if f := o.Failure; f != nil {
		safe.Failure = &contracts.StepFailure{Kind: f.Kind, Fatal: f.Fatal, Source: f.Source,
			OccurredAt: f.OccurredAt, Message: privateStepError{}.Error()}
		if f.Code == contracts.FailureCodeInstructionOutcomeUncertain {
			safe.Failure.Code = f.Code
		}
	}
	return safe
}
