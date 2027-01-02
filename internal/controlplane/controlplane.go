// Package controlplane is the one door to what runs on this computer: which
// apps and engines there are, how each app runs, waking an app, and the shared
// clock. Reads come from what the runtime supervisor last recorded and take
// milliseconds. Nothing here asks an engine or an app how it is.
//
// It is for programs other than the vrooli command, such as the onboarding API.
// They must not start, stop or signal processes themselves.
package controlplane

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Mode is how an app runs. See operatorstate for the values.
type Mode = operatorstate.Mode

// Job is one entry of the shared clock.
type Job = operatorstate.ClockJob

// Errors a caller can tell apart. Their text is written for a person.
var (
	ErrNotFound  = errors.New("there is no app or engine with that name on this computer")
	ErrPutAway   = operatorstate.ErrPutAway
	ErrLocked    = errors.New("Vrooli cannot run without it, so it stays on")
	ErrTurnedOff = errors.New("this engine was turned off")
	ErrInUse     = errors.New("apps on this computer cannot work without it")
	ErrSilent    = errors.New("it was started, but it does not answer")
)

// State is where an app or an engine is right now, in one word.
type State string

const (
	StateRunning  State = "running"
	StateStarting State = "starting"
	// StateAsleep is off because nothing needs it. It comes back by itself.
	StateAsleep State = "asleep"
	// StateStopped should be running and is not.
	StateStopped State = "stopped"
	// StateTrouble runs but does not answer as it should.
	StateTrouble State = "trouble"
	// StateOff was put away or turned off by a person.
	StateOff State = "off"
	// StateNotInstalled has never been set up here. For an app: it has no mode.
	StateNotInstalled State = "not_installed"
	// StateUnknown means nobody has looked yet.
	StateUnknown State = "unknown"
)

// Engine is a program that runs in the background for the apps.
type Engine struct {
	ID string `json:"id"`
	// Name says what it is for: "Records". Product is its own name: "PostgreSQL".
	Name    string `json:"name"`
	Product string `json:"product"`
	// Job is one id from the job list in resource.schema.json, such as "store".
	Job   string `json:"job"`
	State State  `json:"state"`
	// Slow is true when it runs below what it asked for, for example on the
	// processor instead of the graphics card. SlowReason says why.
	Slow       bool   `json:"slow"`
	SlowReason string `json:"slow_reason,omitempty"`
	// Trouble is one sentence, only when State is trouble or stopped.
	Trouble string `json:"trouble,omitempty"`
	// NeededBy are the apps whose own file asks for it. HeldBy are the running
	// ones that keep it awake now.
	NeededBy []Need   `json:"needed_by"`
	HeldBy   []string `json:"held_by"`
	// ObservedAt is when the supervisor last looked. Zero: never.
	ObservedAt time.Time `json:"observed_at,omitzero"`
}

// Need is one app that uses an engine.
type Need struct {
	App string `json:"app"`
	// Required: the app cannot work without it.
	Required bool `json:"required"`
}

// App is one app and how it runs here.
type App struct {
	ID     string `json:"id"`
	Mode   Mode   `json:"mode,omitempty"`
	Locked bool   `json:"locked"`
	State  State  `json:"state"`
	// EverRan: it was started here at least once, whatever its mode.
	EverRan bool `json:"ever_ran"`
	// URL opens the app. Empty unless it is running and has a screen.
	URL     string `json:"url,omitempty"`
	Trouble string `json:"trouble,omitempty"`
	Use     Use    `json:"use"`
}

// Use is what was seen of an app over the last seven days.
type Use struct {
	// LastOpenedAt is when somebody was last connected to it. Zero: not seen.
	LastOpenedAt time.Time `json:"last_opened_at,omitzero"`
	// DaysWatched is how many of the last seven days it was running and watched.
	DaysWatched int `json:"days_watched"`
	// OpenMinutes: somebody was connected. HeldMinutes: another app or a job
	// needed it. BusyAloneMinutes: it worked while neither was true.
	OpenMinutes      int `json:"open_minutes"`
	HeldMinutes      int `json:"held_minutes"`
	BusyAloneMinutes int `json:"busy_alone_minutes"`
	// Suggested is when_needed after a full week in which it did nothing alone,
	// else empty. It is never applied without a person.
	Suggested       Mode   `json:"suggested,omitempty"`
	SuggestedReason string `json:"suggested_reason,omitempty"`
}

// Woken is the answer of the wake door.
type Woken struct {
	App   string `json:"app"`
	State State  `json:"state"`
	URL   string `json:"url,omitempty"`
	// WasAsleep is false when it was already running.
	WasAsleep bool  `json:"was_asleep"`
	TookMS    int64 `json:"took_ms"`
}

// JobRun is one time the shared clock ran a job.
type JobRun struct {
	ID  string `json:"id"`
	Job string `json:"job"`
	App string `json:"app"`
	// Asked is true when a person ran it, false when the clock did.
	Asked      bool      `json:"asked"`
	DueAt      time.Time `json:"due_at,omitzero"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	// Outcome is running, done, failed or missed.
	Outcome string `json:"outcome"`
	// Message is the end of what the command said, at most 4 KB.
	Message string `json:"message,omitempty"`
}

// JobStatus is a job with when it runs next and how it went last.
type JobStatus struct {
	ID     string    `json:"id"`
	Job    Job       `json:"job"`
	NextAt time.Time `json:"next_at,omitzero"`
	Last   *JobRun   `json:"last,omitempty"`
}

// Config configures a Door for an embedded caller or an isolated test.
// Zero fields keep the defaults of Open.
type Config struct {
	DBPath string
	Now    func() time.Time
	State  *operatorstate.Service
	// RunEmbeddedJob dispatches an already hosted app's approved command in
	// process. When omitted, the clock wakes the app and runs its CLI.
	RunEmbeddedJob func(ctx context.Context, app string, command []string) ([]byte, error)
}

// Door answers for one installation. The zero value is not usable; call Open.
type Door struct {
	root, home     string
	now            func() time.Time
	runEmbeddedJob func(context.Context, string, []string) ([]byte, error)
	dbPath         string
	state          *operatorstate.Service
	command        func(ctx context.Context, args ...string) ([]byte, error)
}

// Open names the installation: the repository root and the user's home folder.
// It touches nothing; a computer where nothing was recorded yet reads as empty.
func Open(root, home string) *Door {
	return OpenWith(root, home, Config{})
}

// OpenWith is Open with an explicit runtime record, clock, settings service and
// embedded job runner. Production uses Open; isolated callers provide their own.
func OpenWith(root, home string, cfg Config) *Door {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Door{
		root: filepath.Clean(root), home: filepath.Clean(home), now: now,
		dbPath: cfg.DBPath, state: cfg.State, runEmbeddedJob: cfg.RunEmbeddedJob,
	}
}
