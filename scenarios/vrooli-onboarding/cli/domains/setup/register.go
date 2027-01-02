// Package setup is the terminal's side of the one paragraph that describes this
// computer. It reads and writes the same setup as the screen; the API decides.
package setup

import (
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	"vrooli-onboarding/cli/domains/library"
)

const (
	getSetupProcedure             = "/vrooli.vrooli_onboarding.v1.setup.SetupService/GetSetup"
	listWantsProcedure            = "/vrooli.vrooli_onboarding.v1.setup.SetupService/ListWants"
	planSetupProcedure            = "/vrooli.vrooli_onboarding.v1.setup.SetupService/PlanSetup"
	exportSetupProcedure          = "/vrooli.vrooli_onboarding.v1.setup.SetupService/ExportSetup"
	getRecoveryProcedure          = "/vrooli.vrooli_onboarding.v1.setup.SetupService/GetRecovery"
	startPracticeRestoreProcedure = "/vrooli.vrooli_onboarding.v1.setup.SetupService/StartPracticeRestore"
	getLeavingProcedure           = "/vrooli.vrooli_onboarding.v1.setup.SetupService/GetLeaving"
	planProcedure                 = "/vrooli.vrooli_onboarding.v1.library.LibraryService/PlanChange"

	name = "vrooli-onboarding setup"
)

// ManifestHandlers binds the setup commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"setup.start":                       cliapp.ContentAction(start),
		"SetupService.GetSetup":             cliapp.ProtoList(show, showReport),
		"SetupService.ListWants":            cliapp.ProtoList(wants, wantsReport),
		"SetupService.PlanSetup":            cliapp.ProtoListOutcome(plan, library.PlanReport, library.PlanOutcome),
		"SetupService.ExportSetup":          cliapp.ProtoList(export, exportReport),
		"SetupService.GetRecovery":          cliapp.ProtoList(recovery, recoveryReport),
		"SetupService.StartPracticeRestore": cliapp.ProtoMutation(practice, practiceReport),
		"SetupService.GetLeaving":           cliapp.ProtoList(leaving, leavingReport),
		"LibraryService.ApplyChange":        cliapp.ProtoMutationOutcome(updateApps, updateReport, updateOutcome),
	}
}

func show(ctx cliapp.OperationContext) (*setupv1.GetSetupResponse, error) {
	return library.Ask(ctx, getSetupProcedure, &setupv1.GetSetupRequest{Target: library.Target(ctx)}, &setupv1.GetSetupResponse{})
}

func showReport(_ cliapp.OperationContext, answer *setupv1.GetSetupResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Rules", RetrievalHints: []string{name + " export --json", "vrooli-onboarding library plan --rule <rule>=<answer>"}}
	if text := library.Paragraph(answer.GetParagraph(), answer.GetRules()); text != "" {
		report.Summary = append(report.Summary, text)
	}
	if answer.GetStanding() == setupv1.SetupStanding_SETUP_STANDING_INTERRUPTED {
		report.Summary = append(report.Summary, "An earlier change did not end. See vrooli-onboarding library changes.")
	}
	for _, finding := range answer.GetFindings() {
		report.Summary = append(report.Summary, strings.TrimSuffix(finding.GetLabel()+": "+finding.GetDetail(), ": "))
	}
	for _, rule := range append(answer.GetRules(), answer.GetMoreRules()...) {
		line := rule.GetId() + ": " + rule.GetLabel()
		var others []string
		for _, choice := range rule.GetChoices() {
			if choice.GetAvailable() && choice.GetValue() != rule.GetValue() {
				others = append(others, choice.GetValue())
			}
		}
		if len(others) > 0 {
			line += ". Or: " + strings.Join(others, ", ")
		}
		if rule.GetHref() != "" {
			line += ". Change it at " + rule.GetHref()
		}
		report.Results = append(report.Results, line)
	}
	return report
}

func wants(ctx cliapp.OperationContext) (*setupv1.ListWantsResponse, error) {
	return library.Ask(ctx, listWantsProcedure, &setupv1.ListWantsRequest{Target: library.Target(ctx), Refresh: library.Refresh(ctx)}, &setupv1.ListWantsResponse{})
}

func wantsReport(ctx cliapp.OperationContext, answer *setupv1.ListWantsResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{"What do you want?"}, ResultsHeading: "Wishes", ListShaped: true, ResultCount: len(answer.GetWants()), RetrievalHints: []string{name + " plan --want <wish>" + library.TargetFlag(ctx)}}
	for _, want := range answer.GetWants() {
		line := fmt.Sprintf("%s: %s (%s)", want.GetId(), want.GetSentence(), want.GetAppName())
		if check := library.EligibilityLine(want.GetEligibility()); check != "" {
			line += ". " + check
		}
		if !want.GetAvailable() {
			line = fmt.Sprintf("%s: %s. %s", want.GetId(), want.GetSentence(), want.GetWhyNot())
		}
		report.Results = append(report.Results, line)
	}
	return report
}

// plan reads a setup from a file, as export writes it, and adds what was typed.
func plan(ctx cliapp.OperationContext) (*libraryv1.PlanChangeResponse, error) {
	asked := &setupv1.Setup{}
	if file := ctx.Flag("file"); file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if asked, err = read(data); err != nil {
			return nil, fmt.Errorf("%s is not a setup: %w", file, err)
		}
	}
	asked.Wants = append(asked.Wants, ctx.FlagValues("want")...)
	if len(asked.GetApps())+len(asked.GetRules())+len(asked.GetWants()) == 0 {
		return nil, fmt.Errorf("say what you want, for example: %s plan --want <wish>, or --file <setup.json>", name)
	}
	return library.Ask(ctx, planSetupProcedure, &setupv1.PlanSetupRequest{Target: library.Target(ctx), Setup: asked}, &libraryv1.PlanChangeResponse{})
}

// read takes a setup alone, or the whole answer of export. A word it does not know
// is an error: a setup that is half understood is not the one that was meant.
func read(data []byte) (*setupv1.Setup, error) {
	whole := &setupv1.ExportSetupResponse{}
	if err := protojson.Unmarshal(data, whole); err == nil && whole.GetSetup() != nil {
		return whole.GetSetup(), nil
	}
	asked := &setupv1.Setup{}
	return asked, protojson.Unmarshal(data, asked)
}

func export(ctx cliapp.OperationContext) (*setupv1.ExportSetupResponse, error) {
	return library.Ask(ctx, exportSetupProcedure, &setupv1.ExportSetupRequest{Target: library.Target(ctx)}, &setupv1.ExportSetupResponse{})
}

func exportReport(_ cliapp.OperationContext, answer *setupv1.ExportSetupResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d apps and %d rules of %s. No key is in it.", len(answer.GetSetup().GetApps()), len(answer.GetSetup().GetRules()), answer.GetComputer().GetName())},
		ResultsHeading: "Setup", RetrievalHints: []string{name + " export --json > setup.json", name + " plan --file setup.json"},
	}
	for _, app := range answer.GetSetup().GetApps() {
		report.Results = append(report.Results, app.GetAppId()+": "+strings.ToLower(strings.TrimPrefix(app.GetMode().String(), "MODE_")))
	}
	for id, value := range answer.GetSetup().GetRules() {
		report.Results = append(report.Results, "rule "+id+": "+value)
	}
	return report
}

func recovery(ctx cliapp.OperationContext) (*setupv1.GetRecoveryResponse, error) {
	return library.Ask(ctx, getRecoveryProcedure, &setupv1.GetRecoveryRequest{Target: library.Target(ctx)}, &setupv1.GetRecoveryResponse{})
}

func when(at *timestamppb.Timestamp) string {
	if at == nil {
		return "never"
	}
	return at.AsTime().Local().Format("2 January 2006 15:04")
}

func recoveryReport(_ cliapp.OperationContext, answer *setupv1.GetRecoveryResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Copies", RetrievalHints: []string{name + " practice"}}
	if answer.GetTrouble() != "" {
		report.Summary = append(report.Summary, answer.GetTrouble())
	}
	if !answer.GetAvailable() {
		report.RetrievalHints = nil
		return report
	}
	where := answer.GetDestination()
	if where == "" {
		where = "nowhere"
	}
	report.Results = []string{"Go to: " + where, "Last copy: " + when(answer.GetLastCopyAt()), "Last practice that worked: " + when(answer.GetPracticedAt())}
	if answer.GetPracticeRunning() {
		report.Results = append(report.Results, "A practice is running now.")
	}
	return report
}

func practice(ctx cliapp.OperationContext) (*setupv1.StartPracticeRestoreResponse, error) {
	return library.Ask(ctx, startPracticeRestoreProcedure, &setupv1.StartPracticeRestoreRequest{Target: library.Target(ctx)}, &setupv1.StartPracticeRestoreResponse{})
}

func practiceReport(cliapp.OperationContext, *setupv1.StartPracticeRestoreResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Started. It puts a copy back in a safe place and compares it. Nothing in use is touched."}, NextCommand: []string{name + " recovery"}}
}

func leaving(ctx cliapp.OperationContext) (*setupv1.GetLeavingResponse, error) {
	return library.Ask(ctx, getLeavingProcedure, &setupv1.GetLeavingRequest{Target: library.Target(ctx)}, &setupv1.GetLeavingResponse{})
}

func leavingReport(_ cliapp.OperationContext, answer *setupv1.GetLeavingResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{"What leaving would do. Nothing is done."}, ResultsHeading: "Leaving"}
	if answer.GetBlocked() != "" {
		report.Summary = append(report.Summary, answer.GetBlocked())
	}
	if answer.GetCommand() != "" {
		report.RetrievalHints = []string{"To see every file first: " + answer.GetCommand()}
	}
	for _, part := range []struct {
		heading string
		items   []*setupv1.LeavingItem
	}{{"Goes", answer.GetGoes()}, {"Is put back", answer.GetPutBack()}, {"Stays", answer.GetStays()}, {"Your work that stays", answer.GetRetained()}, {"Cannot be undone", answer.GetCannotUndo()}, {"Cannot be removed safely", answer.GetUnsupported()}, {"Before removal and if it stops", answer.GetRecovery()}, {"Installing again", answer.GetReinstall()}} {
		for _, item := range part.items {
			report.Results = append(report.Results, part.heading+": "+item.GetLabel()+". "+item.GetDetail())
		}
	}
	return report
}

// updateApps brings every added app up to date, one after the other, so that a bad
// one stops nothing else. An app that was changed here is left alone, and so is one
// that waits for something only a person can allow. That is said, and is no
// failure. The clock runs this; an app that does not answer after its update goes back by itself.
func updateApps(ctx cliapp.OperationContext) (*libraryv1.GetChangeResponse, error) {
	apps, err := library.AllApps(ctx, &libraryv1.ListAppsRequest{Target: library.Target(ctx)})
	if err != nil {
		return nil, err
	}
	all := &libraryv1.GetChangeResponse{Computer: apps.GetComputer(), Finished: true}
	for _, app := range apps.GetApps() {
		if app.GetUpdate() != libraryv1.UpdateState_UPDATE_STATE_AVAILABLE {
			continue
		}
		steps, err := update(ctx, app)
		if err != nil {
			steps = []*libraryv1.Step{{Change: &libraryv1.Change{Sentence: "Update " + app.GetName() + "."}, State: libraryv1.StepState_STEP_STATE_FAILED, Error: err.Error()}}
		}
		all.Steps = append(all.Steps, steps...)
	}
	return all, nil
}

func update(ctx cliapp.OperationContext, app *libraryv1.App) ([]*libraryv1.Step, error) {
	planned, err := library.Ask(ctx, planProcedure, &libraryv1.PlanChangeRequest{Target: library.Target(ctx), Wishes: []*libraryv1.Wish{
		{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: app.GetId()}}},
	}}, &libraryv1.PlanChangeResponse{})
	if err != nil {
		return nil, err
	}
	if len(planned.GetLifts()) > 0 {
		return []*libraryv1.Step{{Change: &libraryv1.Change{Sentence: app.GetName() + " was left out."}, State: libraryv1.StepState_STEP_STATE_BLOCKED, Error: strings.Join(planned.GetBlockers(), " ")}}, nil
	}
	if err := library.PlanOutcome(planned); err != nil {
		return nil, err
	}
	if err := library.Approval(planned); err != nil {
		return nil, err
	}
	started, err := library.SayYes(ctx, planned.GetPlanId(), planned.GetPlanDigest())
	if err != nil {
		return nil, err
	}
	ended, err := library.Follow(ctx, started.GetChangeId(), lookAgain, nil)
	return ended.GetSteps(), err
}

func updateReport(_ cliapp.OperationContext, answer *libraryv1.GetChangeResponse) cliapp.MutationReport {
	if len(answer.GetSteps()) == 0 {
		return cliapp.MutationReport{Result: []string{"Every app is up to date."}}
	}
	report := cliapp.MutationReport{}
	for _, step := range answer.GetSteps() {
		line := step.GetChange().GetSentence()
		if leftOut(step) {
			line += " " + step.GetError()
		} else if step.GetState() != libraryv1.StepState_STEP_STATE_DONE {
			line = "Not done: " + line + " " + step.GetError()
		}
		report.Result = append(report.Result, strings.TrimSpace(line))
	}
	return report
}

// leftOut: nothing was tried, because a person has to allow something first. A step
// of a change that was started always knows its subject.
func leftOut(step *libraryv1.Step) bool {
	return step.GetState() == libraryv1.StepState_STEP_STATE_BLOCKED && step.GetChange().GetSubjectId() == ""
}

func updateOutcome(_ cliapp.OperationContext, answer *libraryv1.GetChangeResponse) error {
	tried := &libraryv1.GetChangeResponse{Finished: answer.GetFinished()}
	for _, step := range answer.GetSteps() {
		if !leftOut(step) {
			tried.Steps = append(tried.Steps, step)
		}
	}
	return library.ChangeOutcome(tried)
}
