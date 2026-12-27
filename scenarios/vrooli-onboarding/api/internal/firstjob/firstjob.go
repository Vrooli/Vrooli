// Package firstjob runs a ready-made job on a copy of a person's project, shows
// the work, and offers keep and undo. The project itself is touched only by keep
// and undo. What the jobs are is data.
package firstjob

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Task is work for a coding agent, on a copy of Folder.
type Task struct {
	// Key makes asking twice the same as asking once.
	Key, Title, Prompt, Folder string
	// Role picks the coding agent. Without one the house rule decides.
	Role string
}

// Progress is how far the agent is.
type Progress struct {
	Ended, Failed bool
	// Copy is the copy it works on.
	Copy string
	Acts []Act
	// Next is where to read on.
	Next int64
	// Why is the agent's own reason, for the log.
	Why string
}

// Act is one thing the agent did.
type Act struct {
	Kind Kind
	// Subject is a file or a command.
	Subject string
	At      time.Time
}

// Kind is what sort of thing was done.
type Kind string

const (
	Reads  Kind = "reads"
	Writes Kind = "writes"
	Runs   Kind = "runs"
)

// File is one changed file.
type File struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Diff    string `json:"diff"`
}

// Agents gives work to coding agents, on copies.
type Agents interface {
	Ready(ctx context.Context) error
	Start(ctx context.Context, task Task) (string, error)
	Progress(ctx context.Context, run string, after int64) (Progress, error)
	Files(ctx context.Context, run string) ([]File, error)
	Keep(ctx context.Context, run string) error
	Discard(ctx context.Context, run string) error
	// Decided says whether the person answered in the app itself. Keep and Discard
	// return ErrAskThere when the app wants that.
	Decided(ctx context.Context, run string) (Decision, error)
	Stop(ctx context.Context, run string) error
}

// Copies runs commands on copies of a folder.
type Copies interface {
	Ready(ctx context.Context) error
	// Try runs a command on a fresh copy and throws the copy away.
	Try(ctx context.Context, folder string, command []string, env map[string]string) (Said, error)
	// Again runs a command on the copy an agent worked on, and leaves the agent's
	// changes as they were.
	Again(ctx context.Context, copy, folder string, command []string, env map[string]string) (Said, error)
	// CanUndo says whether what was kept can be taken back.
	CanUndo(ctx context.Context, copy string) (bool, error)
	// Undo takes it back. It returns a *ChangedSince when somebody worked on.
	Undo(ctx context.Context, copy string) error
}

// Decision is a person's answer about finished work.
type Decision int

const (
	Undecided Decision = iota
	SaidYes
	SaidNo
)

// ErrAskThere says that the app with the coding agents wants the answer from the
// person itself, because it cannot see from here who asks.
var ErrAskThere = errors.New("the app that gives work to coding agents wants your answer itself")

// ChangedSince says which files were changed after the work was kept.
type ChangedSince struct{ Files []string }

func (e *ChangedSince) Error() string {
	return "you changed " + strings.Join(e.Files, ", ") + " after keeping this, so it cannot be undone without losing that"
}

// Clock is the shared clock.
type Clock interface {
	Jobs(ctx context.Context) ([]controlplane.JobStatus, error)
	SaveJob(ctx context.Context, id string, job controlplane.Job) error
	RemoveJob(ctx context.Context, id string) error
}

// Config is what the jobs work with.
type Config struct {
	Projects Projects
	Agents   Agents
	Copies   Copies
	Clock    Clock
	Helpers  func(ctx context.Context) []setup.Helper
	// Preferred is the coding agent of the house rule, empty when not known.
	Preferred func(ctx context.Context) string
	// Page is where a person sees an agent's work in the app itself, empty when it
	// is not running.
	Page  func(ctx context.Context, agentRun string) string
	Store *Store
	Now   func() time.Time
}

// Service runs first jobs. One process drives a run at a time.
type Service struct {
	Config
	every time.Duration

	mu sync.Mutex
	// driving holds how to stop each run that is being worked on here.
	driving map[string]*drive
}

type drive struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// New returns a service. It starts nothing.
func New(config Config) *Service {
	if config.Now == nil {
		config.Now = time.Now
	}
	config.Projects.Now = config.Now
	return &Service{Config: config, every: 3 * time.Second, driving: map[string]*drive{}}
}

// Errors a caller can tell apart. Their text is for a person.
var (
	ErrNoJob  = errors.New("there is no such job")
	ErrNoRun  = errors.New("there is no such run")
	ErrState  = errors.New("this cannot be done now")
	ErrChoice = errors.New("choose something from the list")
)

// Blocked says what is missing before a job can start.
type Blocked struct{ Reasons []string }

func (b *Blocked) Error() string { return strings.Join(b.Reasons, " ") }

func newID(prefix string) string {
	data := make([]byte, 6)
	_, _ = rand.Read(data)
	return prefix + hex.EncodeToString(data)
}

// Start begins a job. The same key gives the same run.
func (s *Service) Start(ctx context.Context, jobID string, choices map[string]string, key string) (Run, error) {
	job, ok := jobByID(jobID)
	if !ok {
		return Run{}, ErrNoJob
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	runs, err := s.Store.List()
	if err != nil {
		return Run{}, err
	}
	if at := slices.IndexFunc(runs, func(run Run) bool { return run.Key == key }); at >= 0 {
		return runs[at], nil
	}
	chosen, project, helper, err := s.settle(ctx, job, choices)
	if err != nil {
		return Run{}, err
	}
	if slices.ContainsFunc(runs, func(run Run) bool { return run.State == Working && run.Choices["project"] == project.ID }) {
		return Run{}, fmt.Errorf("%w: a job is already working on %s", ErrState, project.Name)
	}
	if reasons := s.missing(ctx, chosen, helper); len(reasons) > 0 {
		return Run{}, &Blocked{Reasons: reasons}
	}
	run := Run{ID: s.Now().UTC().Format("20060102T150405") + "-" + newID(""), Key: key, Job: job.ID, Choices: chosen, State: Working, Stage: stageCheck, StartedAt: s.Now()}
	if err := s.Store.Save(run); err != nil {
		return Run{}, err
	}
	s.driveLocked(run)
	return run, nil
}

// settle fills in what was not chosen, and refuses what is not a choice.
func (s *Service) settle(ctx context.Context, job jobData, choices map[string]string) (map[string]string, Project, setup.Helper, error) {
	project, err := s.Projects.Open(choices["project"])
	if err != nil {
		return nil, Project{}, setup.Helper{}, err
	}
	chosen := map[string]string{"project": project.ID}
	var helper setup.Helper
	for _, rule := range job.Rules {
		value := choices[rule.ID]
		switch {
		case rule.ID == "project":
		case rule.ID == "who":
			helper = s.helper(ctx, value)
			if value != "" && helper.ID == "" {
				return nil, Project{}, helper, fmt.Errorf("%w: %q is not a coding agent that does this", ErrChoice, value)
			}
			chosen["who"] = helper.ID
		case value == "":
			chosen[rule.ID] = rule.Choices[0].Value
		case !slices.ContainsFunc(rule.Choices, func(choice choiceData) bool { return choice.Value == value }):
			return nil, Project{}, helper, fmt.Errorf("%w: %q is not an answer to %q", ErrChoice, value, rule.Question)
		default:
			chosen[rule.ID] = value
		}
	}
	for name := range choices {
		if !slices.ContainsFunc(job.Rules, func(rule ruleData) bool { return rule.ID == name }) {
			return nil, Project{}, helper, fmt.Errorf("%w: this job does not ask about %q", ErrChoice, name)
		}
	}
	return chosen, project, helper, nil
}

// helper finds a coding agent. Without a name it is the one of the house rule when
// that one works, and else the first that does. When none works it is one that is
// here at least.
func (s *Service) helper(ctx context.Context, id string) setup.Helper {
	helpers := s.Helpers(ctx)
	if id == "" {
		preferred := s.Preferred(ctx)
		for _, helper := range helpers {
			if helper.ID == preferred && helper.Missing == "" {
				return helper
			}
		}
		// The one that needs the least comes first.
		if len(helpers) > 0 && (helpers[0].Missing == "" || helpers[0].Here) {
			return helpers[0]
		}
		return setup.Helper{}
	}
	if at := slices.IndexFunc(helpers, func(helper setup.Helper) bool { return helper.ID == id }); at >= 0 {
		return helpers[at]
	}
	return setup.Helper{}
}

// missing says what stands in the way, with what costs nothing first.
func (s *Service) missing(ctx context.Context, chosen map[string]string, helper setup.Helper) []string {
	var reasons []string
	if s.Copies.Ready(ctx) != nil {
		reasons = append(reasons, "The app that makes safe copies does not answer. Start it, then try again.")
	}
	if chosen["what"] != "fix" {
		return reasons
	}
	const free = "Choose \"tell me what fails\" to go on without one. That is free."
	switch {
	case helper.ID == "":
		reasons = append(reasons, "No coding agent works on this computer yet. "+free+" Or add one: with a plan you already pay for it costs nothing extra.")
	case helper.Missing != "":
		reasons = append(reasons, helper.Name+" cannot work yet. "+helper.Missing+" "+free)
	}
	if s.Agents.Ready(ctx) != nil {
		reasons = append(reasons, "The app that gives work to coding agents does not answer. Start it, then try again.")
	}
	return reasons
}

// Get reads one run. A run that nobody works on any more, because this program
// was started again, goes on from where it was.
func (s *Service) Get(ctx context.Context, id string) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, err := s.Store.Load(id)
	if err != nil {
		return Run{}, err
	}
	if run.State == Working {
		s.driveLocked(run)
	}
	return run, s.answeredThere(ctx, &run)
}

func (s *Service) driveLocked(run Run) {
	if s.driving[run.ID] != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), longest)
	now := &drive{cancel: cancel, done: make(chan struct{})}
	s.driving[run.ID] = now
	go func() {
		s.work(ctx, run)
		s.mu.Lock()
		delete(s.driving, run.ID)
		s.mu.Unlock()
		cancel()
		close(now.done)
	}()
}

// halt ends the work on a run and waits until nothing is written any more.
func (s *Service) halt(id string) {
	s.mu.Lock()
	now := s.driving[id]
	s.mu.Unlock()
	if now != nil {
		now.cancel()
		<-now.done
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Nobody else may take it up again before its end is written.
	s.driving[id] = &drive{cancel: func() {}, done: now.closed()}
}

func (d *drive) closed() chan struct{} {
	if d != nil {
		return d.done
	}
	done := make(chan struct{})
	close(done)
	return done
}

// Stop ends a run and throws its copy away.
func (s *Service) Stop(ctx context.Context, id string) (Run, error) {
	if run, err := s.Store.Load(id); err != nil || run.State != Working {
		if err == nil {
			err = fmt.Errorf("%w: it is not working", ErrState)
		}
		return Run{}, err
	}
	s.halt(id)
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.driving, id)
	}()
	run, err := s.Store.Load(id)
	if err != nil || run.State != Working {
		return run, err // It ended just before.
	}
	if run.AgentRun != "" {
		if err := s.Agents.Stop(ctx, run.AgentRun); err != nil {
			slog.Default().Warn("a first job's agent did not stop", "run", id, "error", err)
		}
		s.throwAway(ctx, run)
	}
	run.end(Stopped, s.Now())
	run.Summary = "You stopped it. Your project was not touched."
	return run, s.Store.Save(run)
}

// throwAway says whether the copy is gone.
func (s *Service) throwAway(ctx context.Context, run Run) bool {
	err := s.Agents.Discard(ctx, run.AgentRun)
	if err != nil {
		slog.Default().Warn("a first job's copy was not thrown away", "run", run.ID, "error", err)
	}
	return err == nil
}

// there names the page where the person answers.
func (s *Service) there(ctx context.Context, run Run) string {
	if s.Page != nil {
		if page := s.Page(ctx, run.AgentRun); page != "" {
			return " Open " + page
		}
	}
	return " Open it"
}

// Keep puts the changes into the project.
func (s *Service) Keep(ctx context.Context, id string) (Run, error) {
	return s.decide(ctx, id, Ready, Kept, func(run *Run) error {
		if len(run.Files) == 0 {
			return fmt.Errorf("%w: nothing was changed", ErrState)
		}
		return s.keep(ctx, run)
	})
}

func (s *Service) keep(ctx context.Context, run *Run) error {
	if err := s.Agents.Keep(ctx, run.AgentRun); err != nil {
		slog.Default().Warn("a first job could not be kept", "run", run.ID, "error", err)
		if errors.Is(err, ErrAskThere) {
			return fmt.Errorf("%w: %w.%s and say yes there. This page then shows it as kept", ErrState, ErrAskThere, s.there(ctx, *run))
		}
		return fmt.Errorf("%w: the changes do not fit your project any more, because it changed in the meantime. Throw them away and start again", ErrState)
	}
	run.State = Kept
	return nil
}

// Discard throws the changes away.
func (s *Service) Discard(ctx context.Context, id string) (Run, error) {
	return s.decide(ctx, id, Ready, Discarded, func(run *Run) error {
		if run.AgentRun != "" && !s.throwAway(ctx, *run) {
			run.Next = "Your project was not touched. A copy of the work is still there." + s.there(ctx, *run) + " to throw that away too."
		}
		run.State = Discarded
		return nil
	})
}

// Undo takes back what was kept.
func (s *Service) Undo(ctx context.Context, id string) (Run, error) {
	return s.decide(ctx, id, Kept, Undone, func(run *Run) error {
		if err := s.Copies.Undo(ctx, run.Copy); err != nil {
			return err
		}
		run.State = Undone
		return nil
	})
}

// decide moves a run on. An answer that was given already is not an error.
func (s *Service) decide(ctx context.Context, id string, from, to State, change func(*Run) error) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, err := s.Store.Load(id)
	if err != nil {
		return Run{}, err
	}
	if err := s.answeredThere(ctx, &run); err != nil {
		return Run{}, err
	}
	if run.State == to {
		return run, nil
	}
	if run.State != from {
		return Run{}, fmt.Errorf("%w: it is %s", ErrState, run.State)
	}
	if err := change(&run); err != nil {
		return Run{}, err
	}
	return run, s.Store.Save(run)
}

// answeredThere takes over what the person answered in the app itself.
func (s *Service) answeredThere(ctx context.Context, run *Run) error {
	if run.State != Ready || run.AgentRun == "" {
		return nil
	}
	said, err := s.Agents.Decided(ctx, run.AgentRun)
	if err != nil || said == Undecided {
		return nil // Not known now. The next look asks again.
	}
	run.State, run.Next = Kept, ""
	if said == SaidNo {
		run.State = Discarded
	}
	return s.Store.Save(*run)
}

// CanUndo says whether undo would work now.
func (s *Service) CanUndo(ctx context.Context, run Run) bool {
	if run.State != Kept || run.Copy == "" {
		return false
	}
	can, err := s.Copies.CanUndo(ctx, run.Copy)
	return err == nil && can
}

func sortedKeys(choices map[string]string) []string {
	return slices.Sorted(maps.Keys(choices))
}
