// Package job is the terminal's side of ready-made first jobs. The clock uses the
// same commands to do a job again without a screen.
package job

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"vrooli-onboarding/cli/domains/library"
)

const (
	getJobFormProcedure   = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/GetJobForm"
	startJobProcedure     = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/StartJob"
	getJobRunProcedure    = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/GetJobRun"
	decideJobProcedure    = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/DecideJob"
	stopJobProcedure      = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/StopJob"
	listRepeatsProcedure  = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/ListRepeats"
	saveRepeatProcedure   = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/SaveRepeat"
	removeRepeatProcedure = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/RemoveRepeat"
	name                  = "vrooli-onboarding job"
)

// followEvery is how often a job is asked how far it is.
var followEvery = 2 * time.Second

// ManifestHandlers binds the job commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"FirstJobService.GetJobForm":   cliapp.ProtoList(form, formReport),
		"FirstJobService.StartJob":     cliapp.ProtoMutationOutcome(start, startReport, outcome),
		"FirstJobService.GetJobRun":    cliapp.ProtoList(show, showReport),
		"FirstJobService.DecideJob":    cliapp.ProtoMutation(decide, decideReport),
		"FirstJobService.StopJob":      cliapp.ProtoMutation(stop, stopReport),
		"FirstJobService.ListRepeats":  cliapp.ProtoList(repeats, repeatsReport),
		"FirstJobService.SaveRepeat":   cliapp.ProtoMutation(repeat, repeatReport),
		"FirstJobService.RemoveRepeat": cliapp.ProtoMutation(removeRepeat, removeReport),
	}
}

func form(ctx cliapp.OperationContext) (*firstjobv1.GetJobFormResponse, error) {
	return library.Ask(ctx, getJobFormProcedure, &firstjobv1.GetJobFormRequest{Target: library.Target(ctx), AppId: ctx.Positional("app")}, &firstjobv1.GetJobFormResponse{})
}

func formReport(ctx cliapp.OperationContext, answer *firstjobv1.GetJobFormResponse) cliapp.ListReport {
	if answer.GetJobId() == "" {
		return cliapp.ListReport{Summary: []string{ctx.Positional("app") + " has no ready-made first job."}}
	}
	report := cliapp.ListReport{ResultsHeading: "Choices"}

	for _, rule := range answer.GetRules() {

		for _, choice := range rule.GetChoices() {
			line := rule.GetId() + "=" + choice.GetValue() + ": " + choice.GetLabel() + ". " + choice.GetDetail()
			if !choice.GetAvailable() {
				line = "Unavailable: " + line
			}
			report.Results = append(report.Results, strings.TrimSpace(line))
		}
	}
	if text := library.Paragraph(answer.GetParagraph(), answer.GetRules()); text != "" {
		report.Summary = append(report.Summary, text)
	}
	if helper := selectedHelper(answer); helper != nil && helper.GetCostsExtra() && helper.GetMissing() == "" {
		report.Summary = append(report.Summary, helper.GetCost()+" To use it, choose who="+helper.GetId()+" explicitly. The test report is free.")
	}
	for _, blocker := range answer.GetBlockers() {
		report.Summary = append(report.Summary, "In the way: "+blocker)
	}
	if line := StartLine(answer); line != "" {
		report.RetrievalHints = []string{line + library.TargetFlag(ctx)}
	}
	return report
}

func selectedHelper(form *firstjobv1.GetJobFormResponse) *setupv1.Helper {
	for _, rule := range form.GetRules() {
		if rule.GetId() != "who" {
			continue
		}
		for _, helper := range form.GetHelpers() {
			if rule.GetValue() == helper.GetId() {
				return helper
			}
		}
	}
	return nil
}

// StartLine never preselects an agent who might add to a bill. If the fix is
// unavailable, offer the free report when it can run on this project.
func StartLine(form *firstjobv1.GetJobFormResponse) string {
	helper := selectedHelper(form)
	report := len(form.GetBlockers()) > 0 || helper.GetCostsExtra() || helper.GetMissing() != ""
	if report && !slices.ContainsFunc(form.GetRules(), func(rule *setupv1.Rule) bool {
		return rule.GetId() == "what" && slices.ContainsFunc(rule.GetChoices(), func(choice *setupv1.Choice) bool { return choice.GetValue() == "tell" && choice.GetAvailable() })
	}) {
		return ""
	}
	typed := name + " start --job " + library.Quote(form.GetJobId())
	for _, rule := range form.GetRules() {
		id, value := rule.GetId(), rule.GetValue()
		if report {
			switch id {
			case "who", "ask":
				continue
			case "what":
				value = "tell"
			}
		}
		if value != "" {
			typed += " --choice " + library.Quote(id+"="+value)
		}
	}
	return typed
}

func choices(ctx cliapp.OperationContext) (map[string]string, error) {
	chosen := map[string]string{}
	for _, given := range ctx.FlagValues("choice") {
		id, value, paired := strings.Cut(given, "=")
		if id == "" || !paired || value == "" {
			return nil, fmt.Errorf("--choice takes <name>=<answer>, not %q", given)
		}
		if _, ok := chosen[id]; ok {
			return nil, fmt.Errorf("choose one answer for %q", id)
		}
		chosen[id] = value
	}
	return chosen, nil
}

func start(ctx cliapp.OperationContext) (*firstjobv1.GetJobRunResponse, error) {
	chosen, err := choices(ctx)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	started, err := library.Ask(ctx, startJobProcedure, &firstjobv1.StartJobRequest{
		Target: library.Target(ctx), JobId: ctx.Flag("job"), Choices: chosen, IdempotencyKey: "terminal-" + hex.EncodeToString(key),
	}, &firstjobv1.StartJobResponse{})
	if err != nil {
		return nil, err
	}
	return follow(ctx, started.GetRunId(), ctx.BoolFlag("wait"))
}

func follow(ctx cliapp.OperationContext, id string, wait bool) (*firstjobv1.GetJobRunResponse, error) {
	for {
		run, err := library.Ask(ctx, getJobRunProcedure, &firstjobv1.GetJobRunRequest{Target: library.Target(ctx), RunId: id}, &firstjobv1.GetJobRunResponse{})
		if err != nil || !wait || run.GetState() != firstjobv1.JobState_JOB_STATE_WORKING {
			return run, err
		}
		time.Sleep(followEvery)
	}
}

func state(run *firstjobv1.GetJobRunResponse) string {
	return strings.ToLower(strings.TrimPrefix(run.GetState().String(), "JOB_STATE_"))
}

// lines says in short how a run is, and next is what can be done with it.
func lines(ctx cliapp.OperationContext, run *firstjobv1.GetJobRunResponse) (said, next []string) {
	said = []string{run.GetRunId() + ": " + state(run)}
	for _, text := range []string{run.GetSummary(), run.GetError(), run.GetNextAction()} {
		if text != "" {
			said = append(said, text)
		}
	}
	for _, file := range run.GetFiles() {
		said = append(said, fmt.Sprintf("%s: %d lines added, %d removed", file.GetPath(), file.GetLinesAdded(), file.GetLinesRemoved()))
	}
	switch {
	case run.GetState() == firstjobv1.JobState_JOB_STATE_WORKING:
		next = []string{name + " show " + library.Quote(run.GetRunId()) + " --wait"}
	case run.GetCanKeep():
		next = []string{name + " decide " + library.Quote(run.GetRunId()) + " keep", name + " decide " + library.Quote(run.GetRunId()) + " discard"}
	case run.GetCanUndo():
		next = []string{name + " decide " + library.Quote(run.GetRunId()) + " undo"}
	}
	for i := range next {
		next[i] += library.TargetFlag(ctx)
	}
	return said, next
}

func startReport(ctx cliapp.OperationContext, run *firstjobv1.GetJobRunResponse) cliapp.MutationReport {
	said, next := lines(ctx, run)
	return cliapp.MutationReport{Result: said, NextCommand: next}
}

// outcome makes the clock see a job that failed.
func outcome(_ cliapp.OperationContext, run *firstjobv1.GetJobRunResponse) error {
	if run.GetState() == firstjobv1.JobState_JOB_STATE_FAILED {
		return &library.ExitError{Text: run.GetError()}
	}
	return nil
}

func show(ctx cliapp.OperationContext) (*firstjobv1.GetJobRunResponse, error) {
	return follow(ctx, ctx.Positional("run"), ctx.BoolFlag("wait"))
}

func showReport(ctx cliapp.OperationContext, run *firstjobv1.GetJobRunResponse) cliapp.ListReport {
	said, next := lines(ctx, run)
	report := cliapp.ListReport{Summary: said, ResultsHeading: "Work", RetrievalHints: next}
	for _, line := range run.GetWork() {
		report.Results = append(report.Results, line.GetAt().AsTime().Local().Format("15:04:05")+" "+line.GetText())
	}
	return report
}

var decisions = map[string]firstjobv1.Decision{
	"keep": firstjobv1.Decision_DECISION_KEEP, "discard": firstjobv1.Decision_DECISION_DISCARD, "undo": firstjobv1.Decision_DECISION_UNDO,
}

func decide(ctx cliapp.OperationContext) (*firstjobv1.DecideJobResponse, error) {
	what := decisions[ctx.Positional("decision")]
	if what == firstjobv1.Decision_DECISION_UNSPECIFIED {
		return nil, errors.New("say keep, discard or undo")
	}
	return library.Ask(ctx, decideJobProcedure, &firstjobv1.DecideJobRequest{Target: library.Target(ctx), RunId: ctx.Positional("run"), Decision: what}, &firstjobv1.DecideJobResponse{})
}

func decideReport(ctx cliapp.OperationContext, answer *firstjobv1.DecideJobResponse) cliapp.MutationReport {
	return startReport(ctx, answer.GetRun())
}

func stop(ctx cliapp.OperationContext) (*firstjobv1.StopJobResponse, error) {
	return library.Ask(ctx, stopJobProcedure, &firstjobv1.StopJobRequest{Target: library.Target(ctx), RunId: ctx.Positional("run")}, &firstjobv1.StopJobResponse{})
}

func stopReport(ctx cliapp.OperationContext, answer *firstjobv1.StopJobResponse) cliapp.MutationReport {
	return startReport(ctx, answer.GetRun())
}

func repeats(ctx cliapp.OperationContext) (*firstjobv1.ListRepeatsResponse, error) {
	return library.Ask(ctx, listRepeatsProcedure, &firstjobv1.ListRepeatsRequest{Target: library.Target(ctx), AppId: ctx.Flag("app")}, &firstjobv1.ListRepeatsResponse{})
}

func repeatLine(one *firstjobv1.Repeat) string {
	line := one.GetId() + ": " + one.GetTitle() + " at " + one.GetAt()
	if len(one.GetDays()) > 0 {
		line += " on " + strings.Join(one.GetDays(), ", ")
	}
	if !one.GetOn() {
		line += ". Off"
	}
	if one.GetLastResult() != "" {
		line += ". Last time: " + one.GetLastResult()
	}
	return line
}

func repeatsReport(_ cliapp.OperationContext, answer *firstjobv1.ListRepeatsResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d jobs repeat by themselves", len(answer.GetRepeats()))}, ResultsHeading: "Repeats", ListShaped: true, ResultCount: len(answer.GetRepeats())}
	for _, one := range answer.GetRepeats() {
		report.Results = append(report.Results, repeatLine(one))
	}
	return report
}

func repeat(ctx cliapp.OperationContext) (*firstjobv1.SaveRepeatResponse, error) {
	chosen, err := choices(ctx)
	if err != nil {
		return nil, err
	}
	return library.Ask(ctx, saveRepeatProcedure, &firstjobv1.SaveRepeatRequest{
		Target: library.Target(ctx), Id: ctx.Flag("id"), JobId: ctx.Flag("job"), Choices: chosen, At: ctx.Flag("at"), Days: ctx.FlagValues("day"), On: !ctx.BoolFlag("off"),
	}, &firstjobv1.SaveRepeatResponse{})
}

func repeatReport(ctx cliapp.OperationContext, answer *firstjobv1.SaveRepeatResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{repeatLine(answer.GetRepeat())}, NextCommand: []string{name + " remove-repeat " + library.Quote(answer.GetRepeat().GetId()) + library.TargetFlag(ctx)}}
}

func removeRepeat(ctx cliapp.OperationContext) (*firstjobv1.RemoveRepeatResponse, error) {
	return library.Ask(ctx, removeRepeatProcedure, &firstjobv1.RemoveRepeatRequest{Target: library.Target(ctx), Id: ctx.Positional("repeat")}, &firstjobv1.RemoveRepeatResponse{})
}

func removeReport(cliapp.OperationContext, *firstjobv1.RemoveRepeatResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"It does not repeat any more."}}
}
