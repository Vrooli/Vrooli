package domain

import (
	"time"

	"github.com/google/uuid"
)

const ManagedReviewTimerIntentAwaitingSettlement = "awaiting_settlement"
const ManagedReviewTimerIntentActiveCall = "active_call"
const ManagedReviewTimerIntentSettled = "settled"
const ManagedReviewTimerIntentScheduleRetained = "schedule_retained"
const ManagedReviewTimerIntentParkConfirmed = "park_confirmed"

// ManagedReviewTurnSettlement is retained for exact replay of older post-turn
// callback records. New managed review actions bind an active call instead.
type ManagedReviewTurnSettlement struct {
	OwnerGeneration string    `json:"owner_generation"`
	ThreadID        string    `json:"thread_id"`
	TurnID          string    `json:"turn_id"`
	TurnStatus      string    `json:"turn_status"`
	ThreadStatus    string    `json:"thread_status"`
	GoalObjective   string    `json:"goal_objective"`
	GoalStatus      string    `json:"goal_status"`
	ObservedAt      time.Time `json:"observed_at"`
}

// ManagedReviewSchedule is the retained owner projection from Research Desk.
// A known zero Deadline means there is no pending review; Known false means
// the source could not establish one.
type ManagedReviewSchedule struct {
	CommissionID string
	Known        bool
	Deadline     time.Time
	Subjects     []string
	Reason       string
}

// ManagedReviewTimerIntent durably binds a managed Web Console provider call
// to its run and source commission. ActiveGoalObjective records the in-turn
// action fence; ParkReceipt is the only proof that its timer was armed.
type ManagedReviewTimerIntent struct {
	Key                 string                         `json:"key"`
	State               string                         `json:"state"`
	RunID               uuid.UUID                      `json:"run_id"`
	TaskID              uuid.UUID                      `json:"task_id"`
	CommissionID        string                         `json:"commission_id"`
	ReservationKey      string                         `json:"reservation_key"`
	WebConsoleSessionID string                         `json:"web_console_session_id"`
	OwnerGeneration     string                         `json:"owner_generation"`
	ThreadID            string                         `json:"thread_id"`
	TurnID              string                         `json:"turn_id"`
	CallID              string                         `json:"call_id"`
	ActiveGoalObjective string                         `json:"active_goal_objective,omitempty"`
	RegisteredAt        time.Time                      `json:"registered_at"`
	Settlement          *ManagedReviewTurnSettlement   `json:"settlement,omitempty"`
	Schedule            *ManagedReviewSchedule         `json:"schedule,omitempty"`
	TimerState          string                         `json:"timer_state,omitempty"`
	TimerReason         string                         `json:"timer_reason,omitempty"`
	TimerSubjects       []string                       `json:"timer_subjects,omitempty"`
	ParkKey             string                         `json:"park_key,omitempty"`
	ParkDeadline        *time.Time                     `json:"park_deadline,omitempty"`
	ParkReceipt         *ManagedReviewTimerParkReceipt `json:"park_receipt,omitempty"`
}

// ManagedReviewTimerParkReceipt is a read-back from Agent Manager's durable
// park owner. A schedule alone never proves that a timer was armed.
type ManagedReviewTimerParkReceipt struct {
	Producer     string    `json:"producer"`
	Key          string    `json:"key"`
	Deadline     time.Time `json:"deadline"`
	RegisteredAt time.Time `json:"registered_at"`
}

// ManagedReviewTimerActionOutcome is the typed result returned while the
// provider call remains active. Only park_confirmed carries an await receipt.
type ManagedReviewTimerActionOutcome struct {
	State       string                         `json:"state"`
	IntentKey   string                         `json:"intent_key,omitempty"`
	Reason      string                         `json:"reason,omitempty"`
	ParkReceipt *ManagedReviewTimerParkReceipt `json:"park_receipt,omitempty"`
}
