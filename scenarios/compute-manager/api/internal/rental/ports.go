package rental

import (
	"cmp"
	"context"
	"errors"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/meter"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// The engine reaches everything it does not own through the small interfaces
// here. A missing one is said in the review. It is never assumed to work.

// Watch keeps a second eye on end times from another computer.
type Watch interface {
	// Changed hands over the current list (Engine.List) and reports whether the
	// watcher answered with that list's number. The engine calls it after every
	// change of the list.
	Changed(ctx context.Context) (confirmed bool, err error)
	Watching(ctx context.Context) (Watching, error)
}

// Watching says what keeps watch now.
type Watching struct {
	// A person chose a watcher.
	Chosen bool
	// It answered in the last five minutes and its clock is right.
	Awake bool
	// The computer it runs on, as ComputersService names it.
	ComputerID string
}

// List is what a watcher holds. A higher version replaces a lower one.
type List struct {
	Version int64
	Entries []Entry
}

// Entry is one rental that must end. Kept rentals are not on the list.
type Entry struct {
	RentalID, Provider, Mark, Account string
	Resources                         []provider.Resource
	EndsAt                            time.Time
}

// Result is what a watcher did about one entry.
type Result struct {
	ID, RentalID, Outcome, Reason string
	Gone                          []GoneResource
	TriedAt                       time.Time
}
type GoneResource struct {
	provider.Resource
	At time.Time
}

// Task is what the engine needs to know about work on a rental.
type Task struct {
	// Title may be kept, shown and sent on. A task nobody named has a plain one.
	ID, Title string
	// Command is what was typed for such a task. It may hold a password, so only
	// a review says it, and nothing keeps it.
	Command string
	// Nothing of it runs any more, whether it worked or not.
	Finished bool
	// Its files are back, or it has none to bring back.
	FilesHome bool
	// none, copied, waiting or lost, and where they wait.
	FilesState, FilesPlace string
	FilesBytes             int64
	Running, AlwaysOn      bool
	EndsAt                 time.Time
	// At is the time somebody chose for its start or its next round. Zero when
	// it starts whenever there is room.
	At time.Time
	// Itself says that it was planned on the computer itself, so no other
	// computer can take it back.
	Itself bool
	// Outside says that another app runs it, such as a website. It is in no
	// computer's queue.
	Outside bool
	// DoneOn is the computer its last round is over on, files included. A
	// repeating task is never finished, but it is done with that computer.
	DoneOn string
}

// typed is what to call it for somebody who may see the command.
func (t Task) typed() string { return cmp.Or(t.Command, t.Title) }

// planned says that it waits for its time and nothing of it is lost.
func (t Task) planned() bool { return !t.Finished && !t.Running && !t.AlwaysOn }

// Spot is a computer and a time on it.
type Spot struct {
	Name string
	At   time.Time
}

// Tasks reads System Monitor's records. An error means "not known", and then
// the clock is the only limit.
type Tasks interface {
	Get(ctx context.Context, ids []string) ([]Task, error)
	// On may answer both: the tasks it knows, and an error because there may be
	// more. Then nothing may end or move for them, and they can still be named.
	// A computer that joined has a queue of its own, which has to have answered.
	// ErrNotHeard says that only this answer is missing.
	On(ctx context.Context, computerID string, joined bool) ([]Task, error)
	// NextPlace is where a planned task goes when it has to leave a computer: a
	// free one where it fits, and when it starts there. Without a name there is
	// none, and it goes back to waiting.
	NextPlace(ctx context.Context, taskID, leaving string) (Spot, error)
	// GoOn is the change that lets a repeating task rent for its next month,
	// or nil when it does not rent each round.
	GoOn(ctx context.Context, taskID string) (*rentalv1.Change, error)
	// Rest takes the tasks sent to a computer out of its queue, and names those
	// that are not out yet. They stay with the computer and go on when it is
	// back. An image saved with them in it would run them twice. Asking again
	// changes nothing more.
	Rest(ctx context.Context, computerID string) (ending []Task, err error)
}

// ErrNotHeard is a computer whose own queue did not answer.
var ErrNotHeard = plain.New("Its own tasks could not be read")

// Place names one end of a copy.
type Place struct {
	// rental, kept or leftover.
	Kind string
	// The rental's id, or the leftover's.
	ID string
}

// Copy is one copy that was asked for.
type Copy struct {
	Done bool
	// Read back and found the same. Nothing is deleted before this is true.
	Verified bool
	// Away means that the files were read back somewhere else, so they are
	// safe whatever happens to the computer. Place says where.
	Away bool
	// Left is how much longer they need to get that far.
	Left      time.Duration
	Place     string
	Bytes     int64
	KeptUntil time.Time
	// Home means that the folders of tasks were left out: their files are home
	// already and have not changed since. Empty means that nothing else was
	// there, so there is no copy.
	Home, Empty bool
}

// Copier copies a computer's files. Copy starts the copy with this key, or
// reads it when it was started before. It never starts it twice.
type Copier interface {
	// Plan says how big a copy is and how long it takes, or why it cannot work.
	Plan(ctx context.Context, from, to Place) (bytes int64, takes time.Duration, err error)
	Copy(ctx context.Context, key string, from, to Place) (Copy, error)
	// Prepare orders a copy that leaves at a time by itself, also while this
	// computer is off, and says how much there is by now. Called again, it
	// moves that time. Copy with the same key starts it at once.
	Prepare(ctx context.Context, key string, from, to Place, at time.Time) (Prepared, error)
	// Drop calls off a copy that is not done.
	Drop(ctx context.Context, key string) error
	// Outlook says before anything is rented or copied where this many bytes
	// would go.
	Outlook(ctx context.Context, providerID string, bytes int64) (Outlook, error)
}

// Prepared is an order for later. MeasuredAt is zero until the computer has
// said how much it holds.
type Prepared struct {
	Bytes      int64
	MeasuredAt time.Time
	Takes      time.Duration
}

// Outlook is where files would go.
type Outlook struct {
	// Place keeps the copy.
	Place string `json:"place,omitempty"`
	// Cannot is why no copy can be kept.
	Cannot string   `json:"cannot,omitempty"`
	Off    WhileOff `json:"off"`
}

// WhileOff is where files go when a rental ends while this computer is off.
type WhileOff struct {
	// watcher, provider or lost.
	Where string `json:"where,omitempty"`
	Place string `json:"place,omitempty"`
	// PerDay is what waiting costs, at a provider.
	PerDay *sharedv1.Money `json:"per_day,omitempty"`
	// Why they would be lost.
	Why string `json:"why,omitempty"`
}

// Account is what the stored key for one provider may be used for.
type Account struct {
	Name       string
	Permission accountsv1.Permission
	KeyRefused bool
	Payer      sharedv1.Payer
	// No smaller key exists there, so the watcher would hold a full one.
	FullKeyOnly bool
}

type Accounts interface {
	Account(ctx context.Context, providerID string) (Account, error)
}

// Verdict is Treasury's answer to an agent that wants to spend.
type Verdict struct {
	Allowed bool
	// A person has to answer first. Approval is where Treasury holds that ask.
	Ask      bool
	Reason   string
	Approval string
	// Until is when Treasury stops waiting for that answer.
	Until time.Time
}

// Spend is one amount an agent wants to commit.
type Spend struct {
	// The operation it pays for. A second call with it never spends twice.
	OperationID string
	Agent       Agent
	Amount      *sharedv1.Money
	Provider    string
	// Digest is the review the amount comes from.
	Digest  string
	Summary string
}

// Answer is what became of an ask.
type Answer int

const (
	Waiting Answer = iota
	Yes
	No
	TooLate
)

// PersonNeeded means only the person's own sign-in gets further.
type PersonNeeded struct{ Reason string }

func (p *PersonNeeded) Error() string { return p.Reason }

// Agent is a verified agent run. Its proof stays in the request's context.
type Agent struct{ ID, Name, RunID string }

// Allowance is Treasury, which keeps what agents may spend and what they spent.
// An error means nobody can say yes.
type Allowance interface {
	Spend(ctx context.Context, s Spend) (Verdict, error)
	Check(ctx context.Context, approval string) (Answer, error)
	Answer(ctx context.Context, signIn, approval string, approve bool) error
}

// Bridge joins a rented computer.
type Bridge interface {
	// JoinsRented says that the Bridge running now would join a rented server.
	// Not knowing is no.
	JoinsRented(ctx context.Context) bool
	// FirstBoot is the start-up script that lets Bridge in.
	FirstBoot(ctx context.Context) (string, error)
	// OnboardingKey is the canonical authorized-key line for the key Bridge uses
	// to first-touch a rented server. It is handed to a provider at create time,
	// so the server accepts Bridge from its first boot.
	OnboardingKey(ctx context.Context) (string, error)
	// RegisterRental finds or makes Bridge's entry for this address, and
	// refuses one that belonged to an earlier computer there.
	RegisterRental(ctx context.Context, host string, port int, since time.Time) (string, error)
	FindOnboarding(ctx context.Context, host, machineID string) (Onboarding, bool, error)
	StartOnboarding(ctx context.Context, computer enroll.Computer) (string, error)
	GetOnboarding(ctx context.Context, operationID string) (Onboarding, error)
	// Delivery says whether the apps a rented computer is sent arrived there, as
	// the latest join of it tells.
	Delivery(ctx context.Context, host, machineID string) (Delivery, error)
	// Leave takes a computer that no longer exists out of Bridge: its node is
	// revoked and its entry removed. Asking again after it is done succeeds.
	Leave(ctx context.Context, machineID string) error
}

// Programs puts System Monitor on a joined computer, which is what runs tasks
// there.
type Programs interface {
	// TakesTasks says whether a new computer with this system could run tasks
	// once it has joined. It is asked before anything is rented for a task.
	TakesTasks(ctx context.Context, os, arch string) (can bool, why string)
	// Monitor starts it, or says how far that is. It is asked again until it is
	// done, and never starts a second one beside one at work. What happened
	// before since was about an earlier server.
	Monitor(ctx context.Context, computerID, machineID string, since time.Time) (Program, error)
	// HasMonitor asks a joined computer whether it is there, whoever put it
	// there. An error means that the computer did not say.
	HasMonitor(ctx context.Context, computerID, machineID string) (bool, error)
}

// Program is how far that is: working, done, failed (and tried again), limited,
// when a person keeps that computer from being changed, or none, when nothing
// can put it there.
type Program struct{ State, Reason string }

const (
	ProgramWorking = "working"
	ProgramDone    = "done"
	ProgramFailed  = "failed"
	ProgramLimited = "limited"
	ProgramNone    = "none"
)

// Onboarding is what Bridge says about one join.
type Onboarding struct{ OperationID, MachineID, Host, User, State string }

// Delivery is what the latest join of a computer did with its apps. Running
// means it is not over, Missing that it is and they are not there. Ended says
// when it was over.
type Delivery struct {
	Running, Missing bool
	Ended            time.Time
}

// Credits holds and settles Vrooli credit. Only rentals marked with that
// payer use it.
type Credits interface {
	meter.Credits
	Payer(owner string) (string, error)
}

// Effects says whether changes at a provider are switched on.
type Effects interface {
	AllowsMutation(providerID string) bool
}

// Refusal is an answer a person can act on. It is not a fault.
type Refusal struct {
	Gate Gate
	Why
}

func (r *Refusal) Error() string { return r.Reason }

var (
	ErrNotFound = errors.New("no such rental or operation")
	// ErrRefused is Bridge saying that it started nothing.
	ErrRefused = errors.New("Bridge refused to start")
	// ErrReviewChanged means what was shown is no longer what would happen, or
	// that it happened already.
	ErrReviewChanged = errors.New("something changed since you looked, or this was already done. Look again before you decide")
	ErrKeyReused     = errors.New("this request was already used for something else")
	ErrForbidden     = errors.New("this belongs to someone else")
	errChanged       = errors.New("the rental or its change was written at the same moment")
)
