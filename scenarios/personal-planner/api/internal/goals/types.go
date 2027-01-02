package goals

import (
	"fmt"
	"time"
)

const (
	StatusActive       = "active"
	StatusComplete     = "complete"
	ProgressManual     = "manual"
	ProgressMilestones = "milestones"
	// ProgressHours measures effective actual minutes on goal-linked work
	// against the sum of that work's original estimates.
	ProgressHours = "hours"
	// MaxPaceMinutesPerWeek is every minute of a week.
	MaxPaceMinutesPerWeek = 7 * 24 * 60
	MilestoneOpen         = "open"
	MilestoneDone         = "complete"
)

type (
	Measure struct {
		Unit              string `json:"unit"`
		TargetAmountMinor int64  `json:"target_amount_minor"`
		CurrencyCode      string `json:"currency_code"`
		Basis             string `json:"basis"`
		Recurrence        string `json:"recurrence"`
		Period            string `json:"period"`
	}
	Goal struct {
		ID, Title, Purpose, Status, ProgressMethod       string
		ProgressBasisPoints, TargetBasisPoints, Revision int64
		TargetDate, CompletedDate                        string
		Measure                                          *Measure
		PaceMinutesPerWeek                               int64
		ColorToken, Lesson                               string
		// DoneMinutes and TotalMinutes are derived for the hours method.
		DoneMinutes, TotalMinutes int64
		CreatedAt, UpdatedAt      int64
	}
	TargetDateHistory struct {
		GoalID             string `json:"goal_id"`
		PreviousTargetDate string `json:"previous_target_date"`
		TargetDate         string `json:"target_date"`
		Reason             string `json:"reason"`
		ChangedAt          string `json:"changed_at"`
		Revision           int64  `json:"revision"`
	}
	CreateInput struct {
		Title, Purpose, ProgressMethod string
		TargetBasisPoints              int64
		TargetDate                     string
		Measure                        *Measure
		PaceMinutesPerWeek             int64
		ColorToken                     string
	}
	// UpdateInput changes only the fields that are non-nil.
	UpdateInput struct {
		ID                 string
		ExpectedRevision   int64
		Title, Purpose     *string
		PaceMinutesPerWeek *int64
		ColorToken         *string
	}
	ErrInvalidGoal struct{ Field, Reason string }
	Milestone      struct {
		ID, GoalID, Title, Criteria, DueDate, Status, LinkedWorkItemID string
		PrerequisiteMilestoneIDs                                       []string
		Revision                                                       int64
	}
	CreateMilestoneInput struct {
		GoalID, Title, Criteria, DueDate, LinkedWorkItemID string
		PrerequisiteMilestoneIDs                           []string
	}
)

// FinishVarianceDays is completed minus target in days for finished goals
// with a target; ok is false otherwise.
func (g Goal) FinishVarianceDays() (int64, bool) {
	if g.CompletedDate == "" || g.TargetDate == "" {
		return 0, false
	}
	target, err := time.Parse(time.DateOnly, g.TargetDate)
	if err != nil {
		return 0, false
	}
	done, err := time.Parse(time.DateOnly, g.CompletedDate)
	if err != nil {
		return 0, false
	}
	return int64(done.Sub(target).Hours() / 24), true
}

func (e ErrInvalidGoal) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrGoalNotFound struct{ ID string }

func (e ErrGoalNotFound) Error() string { return fmt.Sprintf("goal %q not found", e.ID) }

type ErrRevisionConflict struct{ ID string }

func (e ErrRevisionConflict) Error() string {
	return fmt.Sprintf("goal %q changed; reload before updating", e.ID)
}

type ErrMilestoneNotFound struct{ ID string }

func (e ErrMilestoneNotFound) Error() string { return fmt.Sprintf("milestone %q not found", e.ID) }

type ErrUnverifiedGoalPrincipal struct{}

func (ErrUnverifiedGoalPrincipal) Error() string { return "verified goal principal required" }

type ErrPrerequisitesIncomplete struct{ ID string }

func (e ErrPrerequisitesIncomplete) Error() string {
	return fmt.Sprintf("milestone %q has incomplete prerequisites", e.ID)
}
