package firstjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
)

const (
	// longest is how long one job may take in all.
	longest = 90 * time.Minute
	// told is how much of the tests' output an agent gets to read.
	told = 12000
	// silent is how often in a row the agent's app may fail to answer.
	silent = 20
)

// work takes a run from its stage to its end. Every step is saved before the next
// begins.
func (s *Service) work(ctx context.Context, run Run) {
	fail := func(sentence, next string, cause error) {
		if cause != nil {
			slog.Default().Warn("a first job failed", "run", run.ID, "stage", run.Stage, "error", cause)
		}
		if run.AgentRun != "" {
			s.throwAway(context.WithoutCancel(ctx), run)
		}
		run.end(Failed, s.Now())
		run.Error, run.Next = sentence, next
		s.save(run)
	}
	job, _ := jobByID(run.Job)
	project, err := s.Projects.Open(run.Choices["project"])
	if err != nil {
		fail("The project is not there any more.", "Choose another project.", err)
		return
	}
	for run.State == Working {
		var err error
		switch run.Stage {
		case stageCheck:
			err = s.check(ctx, &run, project)
		case stageFix:
			err = s.fix(ctx, &run, job, project)
		case stageProve:
			err = s.prove(ctx, &run, project)
		}
		if ctx.Err() == context.Canceled {
			return // Somebody stops it, and writes the end.
		}
		if ctx.Err() != nil {
			if run.AgentRun != "" {
				_ = s.Agents.Stop(context.WithoutCancel(ctx), run.AgentRun)
			}
			fail("It took too long, so we stopped it. Your project was not touched.", "Try a smaller project.", ctx.Err())
			return
		}
		if err != nil {
			var said *trouble
			if errors.As(err, &said) {
				fail(said.Sentence, said.Next, said.Cause)
			} else {
				fail("It stopped before it was done. Your project was not touched.", "Try again.", err)
			}
			return
		}
		s.save(run)
	}
}

func (s *Service) save(run Run) {
	if err := s.Store.Save(run); err != nil {
		slog.Default().Error("a first job could not be saved", "run", run.ID, "error", err)
	}
}

// check runs the project's own tests on a copy, before anything is changed.
func (s *Service) check(ctx context.Context, run *Run, project Project) error {
	run.say(s.Now(), "Copied "+project.Name+". Yours is not touched.")
	run.say(s.Now(), "Running its tests.")
	s.save(*run)
	said, err := s.Copies.Try(ctx, project.path, project.kit.Command, project.kit.Env)
	if err != nil {
		return &trouble{Sentence: "We could not run the tests on a copy.", Next: "Try again. If it happens twice, run the tests yourself once: something they need may be missing.", Cause: err}
	}
	checks := project.kit.count(said)
	run.Before, run.Told = &checks, project.kit.tail(said, told)
	run.say(s.Now(), result(checks))
	switch {
	case checks.Failed == 0:
		run.end(Ready, s.Now())
		run.Summary = result(checks) + " There is nothing to fix."
	case run.Choices["what"] == "tell":
		for _, name := range checks.Failing[:min(20, len(checks.Failing))] {
			run.say(s.Now(), "Fails: "+name)
		}
		run.end(Ready, s.Now())
		run.Summary = result(checks) + " Nothing was changed."
	default:
		run.Stage = stageFix
	}
	return nil
}

// result says a count in words.
func result(checks Checks) string {
	switch {
	case !checks.Counted && checks.Failed > 0:
		return "The tests do not pass."
	case !checks.Counted:
		return "The tests pass."
	case checks.Failed == 0 && checks.Passed == 1:
		return "The one test passes."
	case checks.Failed == 0:
		return fmt.Sprintf("All %d tests pass.", checks.Passed)
	default:
		return fmt.Sprintf("%d of %d tests fail.", checks.Failed, checks.all())
	}
}

// fix gives the work to a coding agent and follows it until it ends.
func (s *Service) fix(ctx context.Context, run *Run, job jobData, project Project) error {
	if run.AgentRun == "" {
		role, name := "", "a coding agent"
		for _, helper := range s.Helpers(ctx) {
			if helper.ID == run.Choices["who"] {
				role, name = helper.Role, helper.Name
			}
		}
		started, err := s.Agents.Start(ctx, Task{
			Key: run.ID, Title: fill("Fix the tests of {project}", map[string]string{"project": project.Name}), Folder: project.path, Role: role,
			Prompt: fill(job.Prompt, map[string]string{"command": project.kit.shown(), "result": result(*run.Before), "output": run.Told}),
		})
		if errors.Is(err, ErrAskThere) {
			return &trouble{Sentence: "The app that gives work to coding agents does not let us start one. Your project was not touched.", Next: "Start one in that app, or choose \"tell me what fails\".", Cause: err}
		}
		if err != nil {
			return &trouble{Sentence: "The work could not be given to " + name + ".", Next: "Look whether you are signed in to it, then try again.", Cause: err}
		}
		run.AgentRun = started
		run.say(s.Now(), name+" looks for the cause.")
		s.save(*run)
	}
	failures := 0
	for {
		now, err := s.Agents.Progress(ctx, run.AgentRun, run.ReadTo)
		if err != nil {
			if failures++; failures > silent {
				return err
			}
		} else {
			failures = 0
			for _, act := range now.Acts {
				if text := act.words(project); text != "" {
					run.say(act.At, text)
				}
			}
			run.ReadTo = now.Next
			if now.Copy != "" {
				run.Copy = now.Copy
			}
			if now.Failed {
				return &trouble{Sentence: "The coding agent stopped before it was done. Your project was not touched.", Next: "Look whether you are signed in to it, or choose another one, then try again.", Cause: fmt.Errorf("agent run %s: %s", run.AgentRun, now.Why)}
			}
			if now.Ended {
				run.Stage = stageProve
				return nil
			}
			s.save(*run)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.every):
		}
	}
}

// words says one act the way a person would.
func (a Act) words(project Project) string {
	switch a.Kind {
	case Runs:
		words := strings.Fields(a.Subject)
		for _, shown := range [][]string{strings.Fields(project.kit.shown()), project.kit.Command} {
			if len(shown) > 1 && strings.Contains(strings.Join(words, " "), shown[0]+" "+shown[1]) {
				return "Runs the tests again."
			}
		}
		return ""
	case Reads, Writes:
		name := a.Subject
		if at := strings.Index(name, project.path+string(filepath.Separator)); at >= 0 {
			name = name[at+len(project.path)+1:]
		}
		if name == "" || filepath.IsAbs(name) {
			return ""
		}
		if a.Kind == Reads {
			return "Reads " + name + "."
		}
		return "Changes " + name + "."
	}
	return ""
}

// prove runs the same tests on the agent's copy. What the agent says about them
// is not evidence.
func (s *Service) prove(ctx context.Context, run *Run, project Project) error {
	files, err := s.Agents.Files(ctx, run.AgentRun)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return &trouble{Sentence: "The coding agent found no fix, so nothing was changed.", Next: "Try another coding agent, or look at the failing tests yourself."}
	}
	run.say(s.Now(), "Checking the result ourselves.")
	s.save(*run)
	said, err := s.Copies.Again(ctx, run.Copy, project.path, project.kit.Command, project.kit.Env)
	if err != nil {
		return err
	}
	checks := project.kit.count(said)
	run.Files, run.After = files, &checks
	run.say(s.Now(), result(checks))
	run.end(Ready, s.Now())
	run.Summary = "Before: " + result(*run.Before) + " Now: " + result(checks)
	if run.Choices["ask"] == "save" && checks.Failed == 0 {
		if err := s.keep(ctx, run); err != nil {
			run.Next = "It was not saved by itself. Look at it, then keep it or throw it away."
			slog.Default().Warn("a first job was not saved by itself", "run", run.ID, "error", err)
		}
	}
	return nil
}

// trouble is a failure with words for a person.
type trouble struct {
	Sentence, Next string
	Cause          error
}

func (t *trouble) Error() string { return t.Sentence }
