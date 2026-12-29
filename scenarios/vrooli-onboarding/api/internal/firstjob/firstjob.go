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
	// ID is the task the agent service registered for this run.
	ID string
	// Key makes asking twice the same as asking once.
	Key, Title, Prompt, Folder string
	// Role pins the coding agent that was chosen for this job.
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

// Review pairs the files shown to the person with the digest of the
// complete unified diff. File order and summaries are not its identity.
type Review struct {
	Files       []File
	PatchSHA256 string
}

func (r Review) matches(files []File, digest string) bool {
	return digest != "" && r.PatchSHA256 == digest && slices.Equal(r.Files, files)
}

// Agents gives work to coding agents, on copies.
type Agents interface {
	Ready(ctx context.Context) error
	Register(ctx context.Context, task Task) (string, error)
	Start(ctx context.Context, task Task) (string, error)
	Progress(ctx context.Context, run string, after int64) (Progress, error)
	Review(ctx context.Context, run string) (Review, error)
	Keep(ctx context.Context, run, expectedPatchSHA256 string) error
	Discard(ctx context.Context, run, expectedPatchSHA256 string) error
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

// ErrReviewUnavailable means this manager cannot apply a decision to the
// reviewed patch. No request was sent to its unconditional procedure.
var ErrReviewUnavailable = errors.New("this coding agent service cannot confirm the exact changes")

// ErrReviewChanged means the decision needs a new review. Waiting for
// another person to answer the previous one cannot resolve it.
var ErrReviewChanged = errors.New("the copy changed since the tests ran")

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
	// Preferred is the role set in the house rules, empty when not known.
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
	ErrNoJob    = errors.New("there is no such job")
	ErrNoRun    = errors.New("there is no such run")
	ErrState    = errors.New("this cannot be done now")
	ErrChoice   = errors.New("choose something from the list")
	ErrNoDriver = errors.New("the app that makes safe copies has no available driver")
	ErrTestTool = errors.New("the test command is not installed")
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
	if strings.TrimSpace(key) == "" {
		return Run{}, fmt.Errorf("%w: give this request a unique key", ErrChoice)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	runs, err := s.Store.List()
	if err != nil {
		return Run{}, err
	}
	if at := slices.IndexFunc(runs, func(run Run) bool { return run.Key == key }); at >= 0 {
		run := runs[at]
		if run.Job != jobID || choices["project"] != run.Choices["project"] {
			return Run{}, fmt.Errorf("%w: that key was already used for another job", ErrChoice)
		}
		for name, value := range choices {
			if run.Choices["what"] == "tell" && name == "who" {
				continue
			}
			if prior, ok := run.Choices[name]; !ok || value != "" && prior != value {
				return Run{}, fmt.Errorf("%w: that key was already used for another job", ErrChoice)
			}
		}
		return run, nil
	}
	chosen, project, helper, err := s.settle(ctx, job, choices)
	if err != nil {
		return Run{}, err
	}
	if slices.ContainsFunc(runs, func(run Run) bool { return run.State == Working && run.Choices["project"] == project.ID }) {
		return Run{}, fmt.Errorf("%w: a job is already working on %s", ErrState, project.Name)
	}
	if reasons := s.requirements(ctx, chosen["what"] == "fix").missing(chosen["what"], helper); len(reasons) > 0 {
		return Run{}, &Blocked{Reasons: reasons}
	}
	run := Run{ID: s.Now().UTC().Format("20060102T150405") + "-" + newID(""), Key: key, Job: job.ID, Choices: chosen, Role: helper.Role, CostsExtra: helper.Extra, State: Working, Stage: stageCheck, StartedAt: s.Now()}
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
			if choices["what"] == "tell" {
				continue // A free report never needs a helper or a sign-in.
			}
			helper = s.helper(ctx, s.Helpers(ctx), value)
			if value != "" && helper.ID == "" {
				return nil, Project{}, helper, fmt.Errorf("%w: %q is no longer available. Choose another coding agent or ask for a free test report", ErrChoice, value)
			}
			if value == "" && helper.Extra && helper.Missing == "" {
				return nil, Project{}, helper, &Blocked{Reasons: []string{helper.Name + " may cost extra. Choose it explicitly or choose \"tell me what fails\" for free."}}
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
	if expected, ok := choices[repeatTerms]; ok {
		if helper.ID == "" || helper.Role == "" || choices["who"] != helper.ID || terms(helper) != expected {
			return nil, Project{}, helper, &Blocked{Reasons: []string{"The coding agent or its cost has changed. Review the repeat and choose a coding agent again."}}
		}
		chosen[repeatTerms] = expected
	}
	for name := range choices {
		if name == repeatTerms {
			continue
		}
		if !slices.ContainsFunc(job.Rules, func(rule ruleData) bool { return rule.ID == name }) {
			return nil, Project{}, helper, fmt.Errorf("%w: this job does not ask about %q", ErrChoice, name)
		}
	}
	return chosen, project, helper, nil
}

// helperReady says whether a coding agent can take a first job here. A
// supported worker is on this computer, signed in or keyed, and has a role for
// the job.
func helperReady(helper setup.Helper) bool {
	return helper.ID != "" && helper.Here && helper.Missing == "" && helper.Role != ""
}

// helperWhy says why a coding agent cannot take this job, empty when it can.
func helperWhy(helper setup.Helper) string {
	switch {
	case helper.Missing != "":
		return helper.Missing
	case !helper.Here:
		return "It is not on this computer yet."
	case helper.Role == "":
		return "This coding agent has no role for this job."
	}
	return ""
}

// helper finds a coding agent. Without a name it is the one of the house rule when
// that one works, and else the first that does. When none works it is one that is
// here at least.
func (s *Service) helper(ctx context.Context, helpers []setup.Helper, id string) setup.Helper {
	if id == "" {
		if len(helpers) == 0 {
			return setup.Helper{}
		}
		preferred := ""
		if s.Preferred != nil {
			preferred = s.Preferred(ctx)
		}
		if preferred != "" {
			for _, helper := range helpers {
				if helperReady(helper) && helper.Role == preferred {
					return helper
				}
			}
		}
		for _, helper := range helpers {
			if helperReady(helper) {
				return helper
			}
		}
		// The one that needs the least comes first.
		if helpers[0].Missing == "" || helpers[0].Here {
			return helpers[0]
		}
		return setup.Helper{}
	}
	if at := slices.IndexFunc(helpers, func(helper setup.Helper) bool { return helper.ID == id }); at >= 0 {
		return helpers[at]
	}
	return setup.Helper{}
}

// Both choices need a copy. A report can run even when agents are unavailable.
type requirements struct {
	common []string
	agent  string
}

func (s *Service) requirements(ctx context.Context, fix bool) requirements {
	var needs requirements
	if err := s.Copies.Ready(ctx); errors.Is(err, ErrNoDriver) {
		needs.common = append(needs.common, "The app that makes safe copies needs a driver for protected, offline tests. Open its settings and choose one, then try again.")
	} else if err != nil {
		needs.common = append(needs.common, "The app that makes safe copies does not answer. Start it, then try again.")
	}
	if fix && s.Agents.Ready(ctx) != nil {
		needs.agent = "The app that gives work to coding agents does not answer or is still starting. Check it and try again."
	}
	return needs
}

func (r requirements) forChoice(what string) []string {
	if what == "fix" && r.agent != "" {
		return append(slices.Clone(r.common), r.agent)
	}
	return r.common
}

func (r requirements) missing(what string, helper setup.Helper) []string {
	reasons := r.forChoice(what)
	if what != "fix" {
		return reasons
	}
	const free = "Choose \"tell me what fails\" to go on without one. That is free."
	switch {
	case helper.ID == "":
		reasons = append(reasons, "No coding agent works on this computer yet. "+free+" Or add one and sign in.")
	case helperWhy(helper) != "":
		name := helper.Name
		if name == "" {
			name = "This coding agent"
		}
		reasons = append(reasons, name+" cannot work yet. "+helperWhy(helper)+" "+free)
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
	err = s.answeredThere(ctx, &run)
	return run, err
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
		if s.driving[run.ID] == now {
			delete(s.driving, run.ID)
		}
		s.mu.Unlock()
		cancel()
		close(now.done)
	}()
}

// halt ends the work on a run and waits until nothing is written any more.
func (s *Service) halt(id string) error {
	s.mu.Lock()
	now := s.driving[id]
	if now != nil && now.cancel == nil {
		s.mu.Unlock()
		return fmt.Errorf("%w: the job is already stopping", ErrState)
	}
	// Reserve the run before releasing the lock. Neither a poll nor a
	// concurrent stop can take over while we wait for the writer to exit.
	s.driving[id] = &drive{}
	s.mu.Unlock()
	if now != nil {
		now.cancel()
		<-now.done
	}
	return nil
}

// Stop ends a run and throws its copy away.
func (s *Service) Stop(ctx context.Context, id string) (Run, error) {
	if run, err := s.Store.Load(id); err != nil || run.State != Working {
		if err == nil {
			err = fmt.Errorf("%w: it is not working", ErrState)
		}
		return Run{}, err
	}
	if err := s.halt(id); err != nil {
		return Run{}, err
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.driving, id)
	}()
	run, err := s.Store.Load(id)
	if err != nil || run.State != Working {
		return run, err // It ended just before.
	}
	if run.AgentTask != "" && run.AgentRun == "" {
		run.end(Failed, s.Now())
		run.Error = "We stopped waiting, but could not confirm whether the coding agent started."
		run.Next = "Check the task in the app that runs your coding agent before starting another job."
		return run, s.Store.Save(run)
	}
	if run.AgentRun != "" && run.Stage != stageProve {
		if err := s.Agents.Stop(ctx, run.AgentRun); err != nil {
			slog.Default().Warn("a first job's agent did not stop", "run", id, "error", err)
			run.end(Failed, s.Now())
			run.Error = "We could not confirm that the coding agent stopped."
			run.Next = "It may still be working on the copy." + s.there(ctx, run) + " to check and stop it there."
			return run, s.Store.Save(run)
		}
	}
	if run.AgentRun != "" && !s.throwAway(ctx, run) {
		run.Next = "A copy of the work may still be there." + s.there(ctx, run) + " to check and discard it."
	}
	run.end(Stopped, s.Now())
	run.Summary = "You stopped it. Your project was not touched."
	return run, s.Store.Save(run)
}

// throwAway cleans up unfinished work after cancellation or failure. A
// completed review goes through Discard, where refusal remains visible.
func (s *Service) throwAway(ctx context.Context, run Run) bool {
	digest := run.PatchSHA256
	if digest == "" {
		// A stopped worker may have left a copy before review began.
		if run.State != Working {
			return false
		}
		review, err := s.Agents.Review(ctx, run.AgentRun)
		if err != nil || review.PatchSHA256 == "" {
			return false
		}
		digest = review.PatchSHA256
	}
	err := s.Agents.Discard(ctx, run.AgentRun, digest)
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

func (s *Service) checkReviewed(ctx context.Context, run *Run) error {
	// The copy can change while a person is reading it. A different patch
	// needs another test run and a new decision.
	if run.PatchSHA256 == "" {
		return fmt.Errorf("%w: %w. Review the job in the app that runs your coding agent or start again", ErrState, ErrReviewUnavailable)
	}
	now, err := s.Agents.Review(ctx, run.AgentRun)
	if err != nil {
		return fmt.Errorf("%w: we cannot verify the changes right now. Check the app that runs your coding agent and try again", ErrState)
	}
	if !now.matches(run.Files, run.PatchSHA256) {
		return fmt.Errorf("%w: %w. Review the new changes in the app that runs your coding agent or start again", ErrState, ErrReviewChanged)
	}
	return nil
}

func (s *Service) keep(ctx context.Context, run *Run) error {
	if err := s.checkReviewed(ctx, run); err != nil {
		return err
	}
	if err := s.Agents.Keep(ctx, run.AgentRun, run.PatchSHA256); err != nil {
		return s.reviewFailure(ctx, run, Kept, err)
	}
	run.State, run.Next = Kept, ""
	return nil
}

// Discard throws the changes away.
func (s *Service) Discard(ctx context.Context, id string) (Run, error) {
	return s.decide(ctx, id, Ready, Discarded, func(run *Run) error {
		if run.AgentRun != "" {
			if err := s.checkReviewed(ctx, run); err != nil {
				return err
			}
			if err := s.Agents.Discard(ctx, run.AgentRun, run.PatchSHA256); err != nil {
				return s.reviewFailure(ctx, run, Discarded, err)
			}
		}
		run.State, run.Next = Discarded, ""
		return nil
	})
}

// A refusal after the last read may mean the copy changed between that
// read and the owner's atomic decision. Diagnose it without retrying the
// decision or treating an unconfirmed result as an approval.
func (s *Service) reviewFailure(ctx context.Context, run *Run, want State, cause error) error {
	slog.Default().Warn("a first job decision could not be confirmed", "run", run.ID, "decision", want, "error", cause)
	if errors.Is(cause, ErrReviewUnavailable) {
		return fmt.Errorf("%w: %w. Update the app that runs your coding agent or review the job there", ErrState, ErrReviewUnavailable)
	}
	if errors.Is(cause, ErrAskThere) {
		if want == Kept {
			return fmt.Errorf("%w: %w.%s and say yes there. This page then shows it as kept", ErrState, ErrAskThere, s.there(ctx, *run))
		}
		return fmt.Errorf("%w: %w.%s to review the copy and discard it there", ErrState, ErrAskThere, s.there(ctx, *run))
	}
	if ctx.Err() == nil {
		if err := s.checkReviewed(ctx, run); errors.Is(err, ErrReviewChanged) {
			return err
		}
	}
	if want == Kept {
		return fmt.Errorf("%w: we could not confirm that the changes were saved. Check the project and review the job again", ErrState)
	}
	return fmt.Errorf("%w: we could not confirm that the copy was discarded. Check the job in the app that runs your coding agent", ErrState)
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
	if err != nil || (said != SaidYes && said != SaidNo) {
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
