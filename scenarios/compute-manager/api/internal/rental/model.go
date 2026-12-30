// Package rental owns every computer rented from a provider: its record, its
// price, when it ends and the proof that it is gone. It is the only code that
// asks a provider to create or delete anything.
package rental

import (
	"cmp"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

type State string

const (
	// Held until its start. The provider has heard nothing.
	Held     State = "held"
	Starting State = "starting"
	On       State = "on"
	// On, takes no new tasks, and ends or parks after its last one.
	Leaving State = "leaving"
	Ending  State = "ending"
	// The end was due and the provider has not confirmed it.
	StillCharging State = "still_charging"
	Parking       State = "parking"
	Parked        State = "parked"
	// A parked computer on its way back.
	Returning    State = "returning"
	NeverStarted State = "never_started"
	Ended        State = "ended"
)

// Over reports a rental nothing can happen to any more.
func (s State) Over() bool { return s == Ended || s == NeverStarted }

// Running reports a computer that can be used.
func (s State) Running() bool { return s == On || s == Leaving }

type Purpose string

const (
	ForPerson     Purpose = "person"
	ForDeployment Purpose = "deployment"
	// Asked for by another app or a test, through InstanceService.
	ForService Purpose = "service"
)

// What ended a rental, as a receipt says it.
const (
	ByPerson    = "person"
	ByEndTime   = "end_time"
	ByTasksDone = "tasks_done"
	// ByNoTasks is the end of a computer that was rented for tasks and cannot
	// run any.
	ByNoTasks = "cannot_take_tasks"
	ByWatcher = "watcher"
	ByOutside = "outside"

	byThisComputer = "this_computer"
)

const (
	thenEnd  = "end"
	thenPark = "park"
	thenCopy = "copy"
)

type Rental struct {
	ID         string
	RequestKey string
	Owner      string
	Name       string
	Purpose    Purpose
	Provider   string
	Payer      sharedv1.Payer
	State      State
	// Mark is the binding its server carries at the provider.
	Mark         string
	ServerID     string
	Region, Size string
	// Image is the system it starts with.
	Image         string
	Address       string
	MachineID     string
	ReservationID string
	StartsAt      time.Time
	StartedAt     time.Time
	// EndsAt is the latest it may run. It is zero only when Kept.
	EndsAt    time.Time
	Kept      bool
	EndedAt   time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
	Version   int64
	Detail
	Resources []Owned
}

// Detail is what only the engine reads.
type Detail struct {
	// What runs here, when it was rented for a deployment.
	Deployment string        `json:"deployment,omitempty"`
	Spec       provider.Spec `json:"spec"`
	// The offer as it was when it was rented, hardware included.
	Offer provider.Offer `json:"offer"`
	Price limit.Price    `json:"price"`
	// The provider's own name for the account the server was made in.
	Account string          `json:"account,omitempty"`
	AtMost  *sharedv1.Money `json:"at_most,omitempty"`
	// AboutEndAt is when it should end, for a rental that waits for tasks.
	AboutEndAt time.Time   `json:"about_end_at,omitzero"`
	Pending    *PendingEnd `json:"pending,omitempty"`
	TaskIDs    []string    `json:"task_ids,omitempty"`
	TaskTitles []string    `json:"task_titles,omitempty"`
	// Then is what follows once a leaving computer's tasks are done.
	Then string `json:"then,omitempty"`
	// RentedBy is the agent that asked for it, when one did.
	RentedBy string `json:"rented_by,omitempty"`
	// Run counts the servers this computer has had. Parking ends one and
	// bringing it back starts the next.
	Run int `json:"run"`
	// EarlierMicros is what the servers before this one cost.
	EarlierMicros int64 `json:"earlier_micros,omitempty"`
	// AskedAt is set before the provider is asked for a server. From then on
	// the engine only looks for that server and never asks again.
	AskedAt        time.Time `json:"asked_at,omitzero"`
	ResourcesKnown bool      `json:"resources_known,omitempty"`

	EndedBy     string    `json:"ended_by,omitempty"`
	EndingSince time.Time `json:"ending_since,omitzero"`
	LastTryAt   time.Time `json:"last_try_at,omitzero"`
	NextTryAt   time.Time `json:"next_try_at,omitzero"`
	Tries       int       `json:"tries,omitempty"`
	// AskedEnd is true once our own delete may have ended the server, and
	// FoundGoneAt is when it was found gone without one.
	AskedEnd    bool      `json:"asked_end,omitempty"`
	FoundGoneAt time.Time `json:"found_gone_at,omitzero"`
	Failure     string    `json:"failure,omitempty"`
	FailureCode string    `json:"failure_code,omitempty"`
	// Dismissed is set when a rental that never started was taken back, so its
	// record stops asking for a person's attention. Nothing was made and nothing
	// was charged.
	Dismissed bool `json:"dismissed,omitempty"`
	// CopyFirst holds the end back until a copy was read back.
	CopyFirst bool   `json:"copy_first,omitempty"`
	Saved     *Image `json:"saved,omitempty"`
	Files     Files  `json:"files"`
	// Copying is the copy that is made before the end time.
	Copying Copying `json:"copying"`
	// Theirs is what a person attached. It stays at the provider, and charges.
	Theirs []Theirs `json:"theirs,omitempty"`
	// ParkPrice is the most an image of this computer costs, as it was agreed.
	ParkPrice limit.Price `json:"park_price"`
	// FilesFrom is the ended rental whose kept files come back here.
	FilesFrom string `json:"files_from,omitempty"`
	// FilesBackAt is when all of them were read back here.
	FilesBackAt time.Time `json:"files_back_at,omitzero"`
	// MoveTo is the computer that takes over from this one.
	MoveTo string `json:"move_to,omitempty"`
	// RestBy is how long parking waits for tasks to leave the queue.
	RestBy time.Time `json:"rest_by,omitzero"`
	// MovedTo is the computer that took over, for good.
	MovedTo string `json:"moved_to,omitempty"`
	// MoveBy is how long both computers were priced for.
	MoveBy    time.Time `json:"move_by,omitzero"`
	MovedFrom string    `json:"moved_from,omitempty"`

	CreditMinutes int64 `json:"credit_minutes,omitempty"`
	// The end the provider itself was last told, where it can end a rental.
	ToldEnd time.Time       `json:"told_end,omitzero"`
	SeenAt  time.Time       `json:"seen_at,omitzero"`
	Cost    *sharedv1.Money `json:"cost,omitempty"`
	Basis   sharedv1.Basis  `json:"basis,omitempty"`
}

// PendingEnd is a later end that does not count until the watcher has it.
type PendingEnd struct {
	EndsAt      time.Time `json:"ends_at,omitzero"`
	AboutEndAt  time.Time `json:"about_end_at,omitzero"`
	Kept        bool      `json:"kept,omitempty"`
	OperationID string    `json:"operation_id"`
	// State and Then apply together with the new end.
	State State  `json:"state,omitempty"`
	Then  string `json:"then,omitempty"`
}

// Image is the copy a parked computer comes back from.
type Image struct {
	Name      string      `json:"name"`
	ID        string      `json:"id,omitempty"`
	Bytes     int64       `json:"bytes,omitempty"`
	Ready     bool        `json:"ready,omitempty"`
	AskedAt   time.Time   `json:"asked_at"`
	Price     limit.Price `json:"price"`
	NextTryAt time.Time   `json:"next_try_at,omitzero"`
	// Dropping is set once the image is no longer needed.
	Dropping bool `json:"dropping,omitempty"`
}

// Theirs is a disk or an address that a person attached on the provider's own
// site.
type Theirs struct {
	provider.Resource
	Name    string          `json:"name,omitempty"`
	Bytes   int64           `json:"bytes,omitempty"`
	Monthly *sharedv1.Money `json:"monthly,omitempty"`
}

func (t Theirs) called() string { return cmp.Or(t.Name, t.ID) }

// Files says where a computer's files are after it.
type Files struct {
	State     string    `json:"state,omitempty"`
	Place     string    `json:"place,omitempty"`
	Bytes     int64     `json:"bytes,omitempty"`
	KeptUntil time.Time `json:"kept_until,omitzero"`
	// Reason is why files were lost, or where they are looked for. The codes say
	// the same to a page: what is the matter, and what caused it.
	Reason string `json:"reason,omitempty"`
	Code   string `json:"code,omitempty"`
	Cause  string `json:"cause,omitempty"`
	// MadeAt is when an older copy was made, when that is all there is.
	MadeAt time.Time `json:"made_at,omitzero"`
}

// Owned is one thing the provider gave this rental.
type Owned struct {
	provider.Resource
	GoneAt      time.Time
	ConfirmedBy string
}

// runID names the server this computer has now. It is the intent in the mark
// at the provider, and the row its cost is counted under.
func (r *Rental) runID() string {
	if r.Run <= 1 {
		return r.ID
	}
	return r.ID + "-" + itoa(r.Run)
}

func (r *Rental) imageID() string { return "image:" + r.ID }

func (r *Rental) from() time.Time {
	if !r.StartedAt.IsZero() {
		return r.StartedAt
	}
	return r.StartsAt
}

// commitment is what this rental costs while its server exists, with the time
// an end takes included. It is the only place a start and an end become money:
// the review, "at most", the limit and the receipt all ask it.
func (r *Rental) commitment() limit.Commitment {
	c := limit.Commitment{ID: r.runID(), RentalID: r.ID, Price: r.Price, From: r.from(), Open: true}
	end, kept := r.EndsAt, r.Kept
	if !r.MoveBy.IsZero() && (kept || r.MoveBy.Before(end)) {
		end, kept = r.MoveBy, false
	}
	if !kept {
		c.Until = end.Add(endMargin)
	}
	return c
}

type outlook struct {
	about, most, monthly int64
	kept                 bool
}

// outlook is what this rental is expected to cost from its start, as its
// record stands.
func (r *Rental) outlook(now time.Time) outlook {
	next := *r
	if r.Pending != nil {
		next.AboutEndAt, next.EndsAt, next.Kept = r.Pending.AboutEndAt, r.Pending.EndsAt, r.Pending.Kept
	}
	about := next.AboutEndAt
	if about.IsZero() {
		about = next.EndsAt
	}
	switch {
	case r.State == Parked:
		return outlook{}
	case r.State == Parking || r.State == Ending || r.State == StillCharging || r.Pending != nil && r.Pending.State == Parking:
		about = now
		if next.Kept {
			next.EndsAt, next.Kept = now.Add(parkTime), false
		}
	case !r.MoveBy.IsZero():
		about = r.MoveBy
	}
	count := next.commitment()
	from := count.From
	var image int64
	if r.Then == thenPark || r.State == Parking || r.Pending != nil && (r.Pending.State == Parking || r.Pending.Then == thenPark) {
		image = r.ParkPrice.Cost(monthStart, monthEnd)
	}
	if count.Until.IsZero() {
		return outlook{about: r.Price.Cost(from, limit.MonthOf(now).End), monthly: r.Price.Cost(monthStart, monthEnd) + image, kept: true}
	}
	return outlook{about: r.Price.Cost(from, about), most: count.Whole().Micros, monthly: image}
}

func (r *Rental) owns(res provider.Resource) *Owned {
	for i := range r.Resources {
		if r.Resources[i].Resource == res {
			return &r.Resources[i]
		}
	}
	return nil
}

// remaining is what still has to be confirmed gone. The image of a parked
// computer is meant to stay.
func (r *Rental) remaining() []provider.Resource {
	var out []provider.Resource
	for _, o := range r.Resources {
		if o.GoneAt.IsZero() && (o.Kind != provider.ResourceImage || r.Saved == nil || r.Saved.Dropping || r.Saved.ID != o.Resource.ID) {
			out = append(out, o.Resource)
		}
	}
	return out
}

// Remaining names the kinds not confirmed gone, for the "still charging" text.
func (r *Rental) Remaining() []string {
	var out []string
	for _, res := range r.remaining() {
		out = append(out, string(res.Kind))
	}
	return out
}

// ComputerID is how every other domain names this computer.
func (r *Rental) ComputerID() string { return ComputerID(r.ID) }

const computerPrefix = "rental:"

func ComputerID(rentalID string) string { return computerPrefix + rentalID }

// Operation is one change and how far it got.
type Operation struct {
	ID         string
	RequestKey string
	Digest     string
	Owner      string
	RentalID   string
	Kind       string
	State      rentalv1.OperationState
	Why
	AskedBy   string
	CreatedAt time.Time
	UpdatedAt time.Time
	Change    *rentalv1.Change
	Steps     []Step
	NextBest  *rentalv1.Offer
	AtMost    *sharedv1.Money
	Agent     *Agent
	// Approved means a person answered the agent that asked.
	Approved bool
	// Approval is where Treasury holds the ask.
	Approval string
	// AnswerBy is until when a person can answer.
	AnswerBy time.Time
	// Round is set for a later round of a repeating task.
	Round *Round
}

type Step struct {
	Kind   string    `json:"kind"`
	State  string    `json:"state"`
	At     time.Time `json:"at,omitzero"`
	Detail string    `json:"detail,omitempty"`
}

const (
	stepTodo    = "todo"
	stepWorking = "working"
	stepDone    = "done"
	stepFailed  = "failed"
	// stepSkipped is for a step the change can do without. Its detail says why.
	stepSkipped = "skipped"

	stepCreate      = "create"
	stepJoin        = "join"
	stepMonitor     = "start_monitor"
	stepRest        = "rest_tasks"
	stepCopy        = "copy_files"
	stepSaveImage   = "save_image"
	stepRestore     = "restore"
	stepCheck       = "check"
	stepAskProvider = "ask_provider"
	stepConfirmGone = "confirm_gone"
	stepTellWatcher = "tell_watcher"
)

func (o *Operation) Open() bool {
	switch o.State {
	case rentalv1.OperationState_OPERATION_STATE_DONE, rentalv1.OperationState_OPERATION_STATE_REFUSED, rentalv1.OperationState_OPERATION_STATE_CANCELLED:
		return false
	}
	return true
}

func plan(kinds ...string) []Step {
	out := make([]Step, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, Step{Kind: kind, State: stepTodo})
	}
	return out
}

func (o *Operation) mark(kind, state string, why Why, at time.Time) {
	for i := range o.Steps {
		if o.Steps[i].Kind == kind {
			if o.Steps[i].State == state && o.Steps[i].Detail == why.Reason {
				return
			}
			o.Steps[i].State, o.Steps[i].Detail, o.Steps[i].At = state, why.Reason, at
			return
		}
	}
}

// shows reports that a step already says this.
func (o *Operation) shows(kind, state string, why Why) bool {
	return slices.ContainsFunc(o.Steps, func(s Step) bool { return s.Kind == kind && s.State == state && s.Detail == why.Reason })
}

// done reports that nothing more is waited for in a step.
func (o *Operation) done(kind string) bool {
	for _, s := range o.Steps {
		if s.Kind == kind {
			return s.State == stepDone || s.State == stepSkipped
		}
	}
	return true
}
func (o *Operation) has(kind string) bool {
	for _, s := range o.Steps {
		if s.Kind == kind {
			return true
		}
	}
	return false
}
