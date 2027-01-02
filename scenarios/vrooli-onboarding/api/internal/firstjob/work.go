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
		if run.AgentRun != "" && !s.throwAway(context.WithoutCancel(ctx), run) {
			next += " A copy of the work may still be there." + s.there(context.WithoutCancel(ctx), run) + " to check."
		}
		run.end(Failed, s.Now())
		run.Error, run.Next = sentence, next
		s.save(run)
	}
	job, ok := jobByID(run.Job)
	if !ok {
		fail("This job is no longer available.", "Choose a new job.", nil)
		return
	}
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
		default:
			err = errors.New("unknown job stage")
		}
		// A save accepted just before a stop still happened. Leave a record
		// of it so Stop reports that outcome and Undo stays possible.
		if run.State == Kept {
			s.save(run)
			return
		}
		if ctx.Err() == context.Canceled {
			return // Somebody stops it, and writes the end.
		}
		if ctx.Err() != nil {
			if run.AgentRun != "" && run.Stage != stageProve {
				if err := s.Agents.Stop(context.WithoutCancel(ctx), run.AgentRun); err != nil {
					fail("Time ran out and we could not confirm that the coding agent stopped.", "It may still be working on the copy."+s.there(context.WithoutCancel(ctx), run)+" to check.", err)
					return
				}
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
		if err := s.save(run); err != nil {
			return // Do not take another step before this one is recorded.
		}
	}
}

func (s *Service) save(run Run) error {
	err := s.Store.Save(run)
	if err != nil {
		slog.Default().Error("a first job could not be saved", "run", run.ID, "error", err)
	}
	return err
}

// check runs the project's own tests on a copy, before anything is changed.
func (s *Service) check(ctx context.Context, run *Run, project Project) error {
	run.say(s.Now(), "Running tests on a copy of "+project.Name+".")
	if err := s.save(*run); err != nil {
		return err
	}
	said, err := s.Copies.Try(ctx, project.path, project.kit.Command, project.kit.Env)
	checks, err := project.checked(said, err)
	if err != nil {
		return err
	}
	run.Before = &checks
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
		if len(checks.Failing) > 0 {
			run.Next = "Check " + strings.Join(checks.Failing[:min(5, len(checks.Failing))], ", ") + "."
		} else {
			run.Next = "For the full report, run " + project.kit.shown() + " in " + project.ID + "."
		}
	default:
		run.Told = project.kit.tail(said, told)
		run.Stage = stageFix
	}
	return nil
}

func (p Project) checked(said Said, err error) (Checks, error) {
	next := "Check that " + p.kit.shown() + " runs tests offline in " + p.ID + ", then try again."
	switch {
	case errors.Is(err, ErrNoDriver):
		return Checks{}, &trouble{Sentence: "The copy cannot run tests in a protected process.", Next: "Choose a driver that supports offline tests in the copy app's settings.", Cause: err}
	case errors.Is(err, ErrTestTool):
		return Checks{}, &trouble{Sentence: "The test command was not found on the copy.", Next: next, Cause: err}
	case err != nil:
		return Checks{}, &trouble{Sentence: "We could not run the tests on a copy.", Next: next, Cause: err}
	case said.TimedOut:
		return Checks{}, &trouble{Sentence: "The tests took too long to finish.", Next: next}
	}
	// A missing compiler or dependency is not a failing test. Don't send
	// the project to an agent to repair an incomplete offline environment.
	if p.kit.ID == "go" && said.ExitCode != 0 {
		switch {
		case strings.Contains(said.Output, "requires go >=") && strings.Contains(said.Output, "GOTOOLCHAIN=local"):
			return Checks{}, &trouble{Sentence: "The copy has an older version of Go than this project needs.", Next: "Make the Go version named in go.mod available to the protected workspace, then try again."}
		case strings.Contains(said.Output, "module lookup disabled by GOPROXY=off"):
			return Checks{}, &trouble{Sentence: "A Go dependency is missing from the offline copy.", Next: "Include the project's dependencies in its vendor folder or the protected workspace's module cache, then try again."}
		}
	}
	checks := p.kit.count(said)
	if !checks.Counted {
		return Checks{}, &trouble{Sentence: "We could not confirm which tests ran on the copy.", Next: next}
	}
	return checks, nil
}

// result says a count in words.
func result(checks Checks) string {
	switch {
	case !checks.Counted:
		return "The test result could not be verified."
	case checks.Failed == 0 && checks.Passed == 1:
		return "The one test passes."
	case checks.Failed == 0:
		return fmt.Sprintf("All %d tests pass.", checks.Passed)
	case checks.Failed == 1 && checks.Passed == 0:
		return "The one test fails."
	case checks.Failed == 1:
		return fmt.Sprintf("1 of %d tests fails.", checks.all())
	default:
		return fmt.Sprintf("%d of %d tests fail.", checks.Failed, checks.all())
	}
}

// fix gives the work to a coding agent and follows it until it ends.
func (s *Service) fix(ctx context.Context, run *Run, job jobData, project Project) error {
	if run.AgentRun == "" {
		// Tests can take minutes. Never substitute a different agent or a
		// newly metered account between the person's yes and dispatch.
		id := run.Choices["who"]
		helper := s.helper(ctx, s.Helpers(ctx), id)
		if id == "" || helper.ID != id || helper.Missing != "" || helper.Role == "" || helper.Role != run.Role || helper.Extra != run.CostsExtra {
			return &trouble{Sentence: "The coding agent you chose changed or is no longer available.", Next: "Choose your coding agent again or choose \"tell me what fails\" for free."}
		}
		if run.Before == nil || !run.Before.Counted || run.Before.Failed == 0 || run.Choices["what"] != "fix" {
			return &trouble{Sentence: "There is no confirmed test failure to fix.", Next: "Run the tests again."}
		}
		task := Task{
			ID:  run.AgentTask,
			Key: run.ID, Title: fill("Fix the tests of {project}", map[string]string{"project": project.Name}), Folder: project.path, Role: helper.Role,
			Prompt: fill(job.Prompt, map[string]string{"command": project.kit.shown(), "result": result(*run.Before), "output": run.Told}),
		}
		// Agent Manager binds its retry key to the entire request, including
		// the task ID. Persist that ID before asking it to launch a worker.
		var err error
		if task.ID == "" {
			task.ID, err = s.Agents.Register(ctx, task)
			if err == nil {
				if task.ID == "" {
					return &trouble{Sentence: "The app did not register this task.", Next: "Check the app that runs your coding agent and try again."}
				}
				run.AgentTask = task.ID
				if err := s.save(*run); err != nil {
					return err
				}
			}
		}
		var started string
		if err == nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			started, err = s.Agents.Start(ctx, task)
		}
		if errors.Is(err, ErrAskThere) {
			return &trouble{Sentence: "The app that gives work to coding agents does not let us start one. Your project was not touched.", Next: "Start one in that app, or choose \"tell me what fails\".", Cause: err}
		}
		if err != nil || started == "" {
			return &trouble{Sentence: "We could not confirm that " + helper.Name + " started.", Next: "Check the app that runs your coding agent before starting another job, or choose \"tell me what fails\".", Cause: err}
		}
		run.AgentRun = started
		run.Told = ""
		run.say(s.Now(), helper.Name+" looks for the cause.")
		if err := s.save(*run); err != nil {
			return err
		}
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
				return &trouble{Sentence: "The coding agent stopped before it was done. Your project was not touched.", Next: "Check your sign-in or choose another coding agent, then try again."}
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
	if run.Copy == "" || run.AgentRun == "" || run.Before == nil || !run.Before.Counted {
		return &trouble{Sentence: "We could not verify this job’s copy or its original test result.", Next: "Run the tests again on a new copy."}
	}
	review, err := s.Agents.Review(ctx, run.AgentRun)
	if err != nil || review.PatchSHA256 == "" {
		return &trouble{Sentence: "We could not verify the complete list of changed files.", Next: "Review the job in the app that runs your coding agent and try again.", Cause: err}
	}
	if run.PatchSHA256 != "" && run.PatchSHA256 != review.PatchSHA256 {
		return &trouble{Sentence: "The changes no longer match the copy we started testing.", Next: "Review the job in the app that runs your coding agent or start again."}
	}
	// Bind failed-test cleanup too. A test can edit the copy.
	run.PatchSHA256 = review.PatchSHA256
	if len(review.Files) == 0 {
		return &trouble{Sentence: "The coding agent found no fix, so nothing was changed.", Next: "Try another coding agent, or look at the failing tests yourself."}
	}
	run.say(s.Now(), "Checking the result ourselves.")
	if err := s.save(*run); err != nil {
		return err
	}
	said, err := s.Copies.Again(ctx, run.Copy, project.path, project.kit.Command, project.kit.Env)
	checks, err := project.checked(said, err)
	if err != nil {
		return err
	}
	if checks.all() < run.Before.all() {
		return &trouble{Sentence: "Fewer tests ran after the change. We could not verify the fix.", Next: "Check that the same tests run before trying again."}
	}
	if after, err := s.Agents.Review(ctx, run.AgentRun); err != nil || !after.matches(review.Files, review.PatchSHA256) {
		return &trouble{Sentence: "We could not verify that the changes stayed the same during testing.", Next: "Check the project for tests that edit files and try again.", Cause: err}
	}
	run.Files, run.After = review.Files, &checks
	run.say(s.Now(), result(checks))
	run.end(Ready, s.Now())
	run.Summary = "Before: " + result(*run.Before) + " Now: " + result(checks)
	if run.Choices["ask"] == "save" && checks.Failed == 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.keep(ctx, run); err != nil {
			run.Next = "It was not saved by itself. Look at it, then keep it or throw it away."
			if errors.Is(err, ErrReviewChanged) {
				run.Next = "The changes no longer match the tests. Check the project and start another review."
			}
			if errors.Is(err, ErrReviewUnavailable) {
				run.Next = "This app cannot confirm the exact changes. Update the app that runs your coding agent or review the job there."
			}
			if errors.Is(err, ErrAskThere) {
				run.Next = "The app that runs your coding agent needs your approval." + s.there(ctx, *run) + " and review the changes there."
			}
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
