package firstjob

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Repeat is a first job on the shared clock.
type Repeat struct {
	ID, App, Title string
	Schedule       operatorstate.ClockTimes
	On             bool
	NextAt, LastAt time.Time
	LastResult     string
	LastWorked     bool
}

// ErrNoRepeat is returned for an id that is not a repeat of a first job.
var ErrNoRepeat = errors.New("there is no such repeat")

const repeatPrefix = "first-job-"

// A clock command runs later, without the person there to notice a new
// charge or a change of role. The extra answer can only restrict a start.
const repeatTerms = "helper-terms"

func terms(helper setup.Helper) string {
	if helper.Extra {
		return helper.Role + "@metered"
	}
	return helper.Role + "@included"
}

// command is the line the clock runs. It starts the job without a screen and
// waits for its end, so that the clock knows how it went.
func command(job string, choices map[string]string) []string {
	line := append(ClockCommand(), "--job", job)
	for _, name := range sortedKeys(choices) {
		line = append(line, "--choice", name+"="+choices[name])
	}
	return append(line, "--wait")
}

// jobOf reads the job back from the clock's line. Only lines written by command
// are repeats of ours.
func jobOf(line []string) (jobData, bool) {
	size := len(jobs.ClockCommand)
	if len(line) < size+2 || !slices.Equal(line[:size], jobs.ClockCommand) || line[size] != "--job" {
		return jobData{}, false
	}
	return jobByID(line[size+1])
}

// Repeats lists the repeats of one app, or of every app when it is empty.
func (s *Service) Repeats(ctx context.Context, app string) ([]Repeat, error) {
	list, err := s.Clock.Jobs(ctx)
	if err != nil {
		return nil, fmt.Errorf("the clock does not answer: %w", err)
	}
	var repeats []Repeat
	for _, status := range list {
		job, ours := jobOf(status.Job.Command)
		if status.Job.App != jobs.ClockApp || !ours || (app != "" && job.App != app) {
			continue
		}
		repeats = append(repeats, repeatOf(status, job))
	}
	return repeats, nil
}

func repeatOf(status controlplane.JobStatus, job jobData) Repeat {
	repeat := Repeat{ID: status.ID, App: job.App, Title: status.Job.Title, Schedule: status.Job.Schedule, On: status.Job.On, NextAt: status.NextAt}
	if status.Last == nil {
		return repeat
	}
	repeat.LastAt = status.Last.StartedAt
	switch status.Last.Outcome {
	case "done":
		repeat.LastWorked, repeat.LastResult = true, "It worked."
	case "running":
		repeat.LastWorked, repeat.LastResult = true, "It is working now."
	case "missed":
		repeat.LastAt, repeat.LastResult = status.Last.DueAt, "It did not run, because this computer was off or asleep."
	default:
		repeat.LastResult = "It did not work."
	}
	return repeat
}

// SaveRepeat puts a job on the clock, or changes one that is there.
func (s *Service) SaveRepeat(ctx context.Context, id, jobID string, choices map[string]string, schedule operatorstate.ClockTimes, on bool) (Repeat, error) {
	if id != "" {
		if err := s.ours(ctx, id); err != nil {
			return Repeat{}, err
		}
		// Stopping a repeat must work even when the project or its apps are
		// unavailable. Do not require a fresh choice to cancel it.
		if !on {
			return s.disableRepeat(ctx, id)
		}
	}
	job, ok := jobByID(jobID)
	if !ok {
		return Repeat{}, ErrNoJob
	}
	chosen, project, helper, err := s.settle(ctx, job, choices)
	if err != nil {
		return Repeat{}, err
	}
	// A repeat is only put on the clock when the same copy and worker are
	// ready now. Work that cannot run tonight will not be promised for tonight.
	if on {
		if reasons := s.requirements(ctx, chosen["what"] == "fix").missing(chosen["what"], helper); len(reasons) > 0 {
			return Repeat{}, &Blocked{Reasons: reasons}
		}
		if chosen["what"] == "fix" {
			chosen[repeatTerms] = terms(helper)
		}
	}
	if err := schedule.Validate(); err != nil {
		return Repeat{}, fmt.Errorf("%w: %w", ErrChoice, err)
	}
	if id == "" {
		id = newID(repeatPrefix)
	}
	labels := map[string]string{"project": filepath.Base(project.ID)}
	for _, rule := range job.Rules {
		for _, choice := range rule.Choices {
			if choice.Value == chosen[rule.ID] {
				labels[rule.ID] = choice.Label
			}
		}
	}
	entry := controlplane.Job{Title: fill(job.Title, labels), App: jobs.ClockApp, Command: command(job.ID, chosen), Schedule: schedule, On: on}
	if err := s.Clock.SaveJob(ctx, id, entry); err != nil {
		return Repeat{}, err
	}
	list, err := s.Repeats(ctx, "")
	if err != nil {
		return Repeat{}, err
	}
	if at := slices.IndexFunc(list, func(repeat Repeat) bool { return repeat.ID == id }); at >= 0 {
		return list[at], nil
	}
	return Repeat{}, ErrNoRepeat
}

// disableRepeat keeps the saved job as it was and turns it off. Its command,
// choices and schedule stay so a person can look at them or turn it on again.
func (s *Service) disableRepeat(ctx context.Context, id string) (Repeat, error) {
	list, err := s.Clock.Jobs(ctx)
	if err != nil {
		return Repeat{}, fmt.Errorf("the clock does not answer: %w", err)
	}
	for _, status := range list {
		if status.ID != id {
			continue
		}
		status.Job.On = false
		if err := s.Clock.SaveJob(ctx, id, status.Job); err != nil {
			return Repeat{}, err
		}
		job, _ := jobOf(status.Job.Command)
		return repeatOf(status, job), nil
	}
	return Repeat{}, ErrNoRepeat
}

// RemoveRepeat takes a repeat off the clock. It never touches another job.
func (s *Service) RemoveRepeat(ctx context.Context, id string) error {
	if err := s.ours(ctx, id); err != nil {
		return err
	}
	return s.Clock.RemoveJob(ctx, id)
}

func (s *Service) ours(ctx context.Context, id string) error {
	list, err := s.Repeats(ctx, "")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(id, repeatPrefix) || !slices.ContainsFunc(list, func(repeat Repeat) bool { return repeat.ID == id }) {
		return ErrNoRepeat
	}
	return nil
}
