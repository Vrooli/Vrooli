// This file projects managed review timer state into a ParkRun decision.
package orchestration

import (
	"strings"
	"time"

	"agent-manager/internal/domain"
)

const (
	ManagedReviewTimerUnknown       = "unknown"
	ManagedReviewTimerNoPending     = "no_pending_review"
	ManagedReviewTimerNotSettled    = "not_settled"
	ManagedReviewTimerNotApplicable = "not_applicable"
	ManagedReviewTimerReady         = "ready"
)

// ManagedReviewTimerProjection is a pure policy decision. A ready projection
// is an input to Agent Manager's existing ParkRun owner; it does not park or
// record delivery itself.
type ManagedReviewTimerProjection struct {
	State    string
	Reason   string
	Subjects []string
	Park     *ParkRunInput
}

// ProjectManagedReviewTimer joins an exact active-call or legacy settled intent
// with the source-owned Research Desk schedule. It preserves unknown and known-empty
// schedule states and uses the source deadline verbatim as the review timer
// key. The separate park-handle deadline is an Agent Manager owner bound.
func ProjectManagedReviewTimer(intent *domain.ManagedReviewTimerIntent, schedule domain.ManagedReviewSchedule, now time.Time) ManagedReviewTimerProjection {
	if intent == nil || intent.State != domain.ManagedReviewTimerIntentSettled && intent.State != domain.ManagedReviewTimerIntentActiveCall &&
		!(intent.State == domain.ManagedReviewTimerIntentScheduleRetained && intent.TimerState == ManagedReviewTimerUnknown) {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerNotSettled, Reason: "exact managed review call has not been retained"}
	}
	if schedule.CommissionID != intent.CommissionID {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerNotApplicable, Reason: "Research Desk schedule is not bound to the intent's exact commission"}
	}
	goalObjective := intent.ActiveGoalObjective
	if intent.Settlement != nil {
		goalObjective = intent.Settlement.GoalObjective
	}
	if strings.TrimSpace(intent.CommissionID) == "" || intent.RunID == [16]byte{} || intent.TaskID == [16]byte{} ||
		strings.TrimSpace(intent.WebConsoleSessionID) == "" || strings.TrimSpace(intent.OwnerGeneration) == "" ||
		strings.TrimSpace(intent.ThreadID) == "" || strings.TrimSpace(intent.TurnID) == "" || strings.TrimSpace(intent.CallID) == "" ||
		strings.TrimSpace(goalObjective) == "" {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerNotApplicable, Reason: "intent does not carry its exact managed run and native-owner binding"}
	}
	if intent.Settlement != nil && (intent.Settlement.OwnerGeneration != intent.OwnerGeneration || intent.Settlement.ThreadID != intent.ThreadID || intent.Settlement.TurnID != intent.TurnID ||
		intent.Settlement.TurnStatus != "completed" || intent.Settlement.ThreadStatus != "idle" || intent.Settlement.GoalStatus != "paused") {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerNotApplicable, Reason: "settlement does not carry its exact native-owner binding"}
	}
	if !schedule.Known {
		reason := strings.TrimSpace(schedule.Reason)
		if reason == "" {
			reason = "Research Desk could not establish the retained review schedule"
		}
		return ManagedReviewTimerProjection{State: ManagedReviewTimerUnknown, Reason: reason}
	}
	if schedule.Deadline.IsZero() {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerNoPending, Reason: "Research Desk reports no pending review deadline"}
	}
	if len(schedule.Subjects) == 0 {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerUnknown, Reason: "Research Desk deadline has no exact direct-report subjects"}
	}
	deadline := schedule.Deadline.UTC()
	if !deadline.After(now.Add(DefaultParkTurnEndGrace)) {
		return ManagedReviewTimerProjection{State: ManagedReviewTimerUnknown, Reason: "source review deadline is too close or already due for a safe parked turn"}
	}
	parkDeadline := deadline.Add(DefaultParkTTL)
	key := deadline.Format(time.RFC3339Nano)
	return ManagedReviewTimerProjection{
		State: ManagedReviewTimerReady, Subjects: append([]string(nil), schedule.Subjects...),
		Park: &ParkRunInput{
			RunID: intent.RunID, Producer: ProducerReviewTimer, Key: key, Deadline: &parkDeadline,
			ExpectedNativeOwnerGeneration: intent.OwnerGeneration,
			ExpectedNativeGoalObjective:   goalObjective,
		},
	}
}
