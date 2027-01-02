package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"golang.org/x/term"
	"vrooli-onboarding/cli/domains/job"
	"vrooli-onboarding/cli/domains/keys"
	"vrooli-onboarding/cli/domains/library"
)

const (
	listChangesProcedure = "/vrooli.vrooli_onboarding.v1.library.LibraryService/ListChanges"
	openAppProcedure     = "/vrooli.vrooli_onboarding.v1.library.LibraryService/OpenApp"
	getJobFormProcedure  = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/GetJobForm"
	listKeysProcedure    = "/vrooli.vrooli_onboarding.v1.keys.KeysService/ListKeys"

	thisApp = "vrooli-onboarding"
)

var (
	// keyboard is where a person types, and whether there is one.
	keyboard = func() (io.Reader, bool) { return os.Stdin, term.IsTerminal(int(os.Stdin.Fd())) }

	// lookAgain is how often a change or a starting app is asked how far it is.
	lookAgain = time.Second
	// openTries is how often an app that is still starting is asked for its address.
	openTries = 30
)

// firstDay is the first day without a window. It asks and prints; the API decides.
type firstDay struct {
	ctx   cliapp.RunContext
	typed *bufio.Reader
}

// start walks a person from what was found here to the first open app. Without a
// person at the keyboard it only shows what it would ask.
func start(ctx cliapp.RunContext) error {
	input, person := keyboard()
	if !person || ctx.JSON() {
		if len(ctx.FlagValues("want")) == 0 {
			return cliapp.ProtoList(wants, startWithReport).Run(ctx)
		}
		return cliapp.ProtoListOutcome(planWanted, library.PlanReport, library.PlanOutcome).Run(ctx)
	}
	day := &firstDay{ctx: ctx, typed: bufio.NewReader(input)}
	now, err := show(ctx)
	if err != nil {
		return err
	}
	day.found(now)
	if now.GetStanding() == setupv1.SetupStanding_SETUP_STANDING_INTERRUPTED {
		if done, err := day.goOn(); done || err != nil {
			return err
		}
	}
	return day.choose()
}

func startWithReport(ctx cliapp.OperationContext, answer *setupv1.ListWantsResponse) cliapp.ListReport {
	report := wantsReport(ctx, answer)
	report.RetrievalHints = []string{name + " start --want <wish>" + library.TargetFlag(ctx)}
	return report
}

func planWanted(ctx cliapp.OperationContext) (*libraryv1.PlanChangeResponse, error) {
	return planFor(ctx, ctx.FlagValues("want"))
}

func planFor(ctx cliapp.OperationContext, wanted []string) (*libraryv1.PlanChangeResponse, error) {
	return library.Ask(ctx, planSetupProcedure, &setupv1.PlanSetupRequest{Target: library.Target(ctx), Setup: &setupv1.Setup{Wants: wanted}}, &libraryv1.PlanChangeResponse{})
}

func (d *firstDay) say(format string, values ...any) {
	_, _ = fmt.Fprintf(d.ctx.Stdout(), format+"\n", values...)
}

// ask reads one answer. A closed keyboard answers nothing.
func (d *firstDay) ask(question string) string {
	_, _ = fmt.Fprint(d.ctx.Stdout(), question+" ")
	line, _ := d.typed.ReadString('\n')
	return strings.TrimSpace(line)
}

func (d *firstDay) found(now *setupv1.GetSetupResponse) {
	for _, finding := range now.GetFindings() {
		detail := finding.GetDetail()
		if !finding.GetKnown() {
			detail = strings.TrimSpace("Not known. " + detail)
		}
		d.say("%s", strings.TrimSuffix(finding.GetLabel()+": "+detail, ": "))
	}
	if text := library.Paragraph(now.GetParagraph(), now.GetRules()); text != "" {
		d.say("\n%s", text)
	}
}

// goOn follows a change that was started earlier. It reports whether that was all.
func (d *firstDay) goOn() (bool, error) {
	earlier, err := library.Ask(d.ctx, listChangesProcedure, &libraryv1.ListChangesRequest{Target: library.Target(d.ctx)}, &libraryv1.ListChangesResponse{})
	if err != nil {
		return false, err
	}
	at := slices.IndexFunc(earlier.GetChanges(), func(past *libraryv1.Past) bool { return !past.GetFinished() })
	if at < 0 {
		return false, nil
	}
	d.say("\nThis was started earlier, and goes on from here. %s", earlier.GetChanges()[at].GetSentence())
	ended, err := d.follow(earlier.GetChanges()[at].GetChangeId())
	if err != nil {
		return false, err
	}
	if library.ChangeOutcome(ended) != nil {
		d.say("\nNot everything was done. Choose again; what is here already stays as it is.")
		return false, nil
	}
	return true, d.finish(appsOf(ended))
}

type app struct{ id, name string }

// appsOf are the apps a change was for, without what only came along.
func appsOf(ended *libraryv1.GetChangeResponse) []app {
	var apps []app
	for _, step := range ended.GetSteps() {
		change := step.GetChange()
		switch change.GetKind() {
		case libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, libraryv1.ChangeKind_CHANGE_KIND_START_APP, libraryv1.ChangeKind_CHANGE_KIND_SET_MODE:
			one := app{change.GetSubjectId(), change.GetSubjectName()}
			if !change.GetBroughtAlong() && !slices.Contains(apps, one) {
				apps = append(apps, one)
			}
		}
	}
	return apps
}

// choose asks what is wanted, shows the one plan for it, and does it after a yes.
func (d *firstDay) choose() error {
	offered, err := wants(d.ctx)
	if err != nil {
		return err
	}
	byFlag := d.ctx.FlagValues("want")
	picked := slices.DeleteFunc(slices.Clone(offered.GetWants()), func(want *setupv1.Want) bool { return !slices.Contains(byFlag, want.GetId()) })
	for _, id := range byFlag {
		i := slices.IndexFunc(picked, func(want *setupv1.Want) bool { return want.GetId() == id })
		if i < 0 {
			return fmt.Errorf("%q is not among the available wishes", id)
		}
		if !picked[i].GetAvailable() {
			return fmt.Errorf("%s. %s", picked[i].GetSentence(), picked[i].GetWhyNot())
		}
	}
	wanted := byFlag
	for {
		if len(byFlag) == 0 {
			if picked = d.pick(offered.GetWants()); len(picked) == 0 {
				d.say("Nothing was changed.")
				return nil
			}
			wanted = nil
			for _, want := range picked {
				wanted = append(wanted, want.GetId())
			}
		}
		ended, agreed, err := d.agree(wanted)
		if err != nil {
			var inTheWay *library.ExitError
			if len(byFlag) == 0 && errors.As(err, &inTheWay) && ended == nil {
				continue // Something else may still be possible.
			}
			return err
		}
		if !agreed {
			d.say("Nothing was changed.")
			return nil
		}
		var apps []app
		for _, want := range picked {
			apps = append(apps, app{want.GetAppId(), want.GetAppName()})
		}
		return d.finish(apps)
	}
}

// pick reads numbers from the list. Nothing typed is nothing picked.
func (d *firstDay) pick(offered []*setupv1.Want) []*setupv1.Want {
	d.say("\nWhat do you want?")
	for at, want := range offered {
		if want.GetAvailable() {
			d.say("%3d. %s (%s)", at+1, want.GetSentence(), want.GetAppName())
		} else {
			d.say("%3d. %s. Not now: %s", at+1, want.GetSentence(), want.GetWhyNot())
		}
	}
	for {
		typed := strings.FieldsFunc(d.ask("Numbers, for example 1 3:"), func(r rune) bool { return r == ' ' || r == ',' })
		var picked []*setupv1.Want
		wrong := ""
		for _, word := range typed {
			at, err := strconv.Atoi(word)
			switch {
			case err != nil || at < 1 || at > len(offered):
				wrong = fmt.Sprintf("%s is not in the list.", word)
			case !offered[at-1].GetAvailable():
				wrong = fmt.Sprintf("%s: %s", offered[at-1].GetSentence(), offered[at-1].GetWhyNot())
			case !slices.Contains(picked, offered[at-1]):
				picked = append(picked, offered[at-1])
			}
		}
		if wrong == "" {
			return picked
		}
		d.say("%s", wrong)
	}
}

// agree shows the plan and asks once. When something moved before the yes arrived,
// the new plan is shown and asked about again. It ends with the change that was
// made, or without one when nothing had to change.
func (d *firstDay) agree(wanted []string) (*libraryv1.GetChangeResponse, bool, error) {
	for {
		plan, err := planFor(d.ctx, wanted)
		if err != nil {
			return nil, false, err
		}
		d.show(plan)
		if err := library.PlanOutcome(plan); err != nil {
			return nil, false, err
		}
		if len(plan.GetChanges()) == 0 {
			return nil, true, nil
		}
		if err := library.Approval(plan); err != nil {
			d.say("\n%s", library.NeedApproval)
			return nil, false, nil
		}
		if !strings.EqualFold(d.ask("\nIs this right? (yes/no)"), "yes") {
			return nil, false, nil
		}
		started, err := library.SayYes(d.ctx, plan.GetPlanId(), plan.GetPlanDigest())
		if library.Moved(err) {
			d.say("\nSomething changed since you were asked, so nothing was done. This is how it is now.")
			continue
		}
		if err != nil {
			return nil, false, err
		}
		ended, err := d.follow(started.GetChangeId())
		if err == nil {
			err = library.ChangeOutcome(ended)
		}
		return ended, true, err
	}
}

func (d *firstDay) show(plan *libraryv1.PlanChangeResponse) {
	sentences := make([]string, 0, len(plan.GetChanges()))
	for _, change := range plan.GetChanges() {
		sentences = append(sentences, change.GetSentence())
	}
	sentences = append(sentences, library.Costs(plan)...)
	if len(sentences) == 0 && len(plan.GetBlockers()) == 0 {
		sentences = []string{"It is already so. Nothing changes."}
	}
	if len(sentences) > 0 {
		d.say("\n%s", strings.Join(sentences, " "))
	}
	for _, warning := range plan.GetWarnings() {
		d.say("Know: %s", warning)
	}
	for _, blocker := range plan.GetBlockers() {
		d.say("In the way: %s", blocker)
	}
}

// follow prints every step once when it starts and once when it ends.
func (d *firstDay) follow(id string) (*libraryv1.GetChangeResponse, error) {
	finished := map[string]bool{}
	told := map[string]libraryv1.StepState{}
	return library.Follow(d.ctx, id, lookAgain, func(answer *libraryv1.GetChangeResponse) {
		for _, step := range answer.GetSteps() {
			change, state := step.GetChange(), step.GetState()
			if told[change.GetId()] == state {
				continue
			}
			told[change.GetId()] = state
			switch state {
			case libraryv1.StepState_STEP_STATE_WORKING:
				d.say("%s ...", change.GetSubjectName())
			case libraryv1.StepState_STEP_STATE_DONE:
				// Two steps for one app are one thing to a person.
				if name := change.GetSubjectName(); !finished[name] {
					finished[name] = true
					d.say("%s: done.", name)
				}
			case libraryv1.StepState_STEP_STATE_FAILED, libraryv1.StepState_STEP_STATE_BLOCKED:
				d.say("%s: not done. %s", change.GetSubjectName(), strings.TrimSpace(step.GetError()+" "+step.GetNextAction()))
			}
		}
	})
}

// finish says where the first app is, what it can do first, and which key it waits
// for. A key is never typed here.
func (d *firstDay) finish(apps []app) error {
	if len(apps) == 0 {
		return nil
	}
	first := apps[0]
	opened, err := d.open(first.id)
	var refused *cliutil.APIError
	switch {
	case errors.As(err, &refused):
		// The change is done and stored. That it does not open is the next thing to
		// look at, and the rest is still worth saying.
		d.say("\n%s does not open yet: %s", first.name, refused.Message)
	case err != nil:
		return err
	case opened.GetDesktopWindow():
		d.say("\nOpen %s in the Vrooli desktop window on this computer.", first.name)
	case opened.GetUrl() == "":
		d.say("\n%s is still starting. To open it: vrooli-onboarding library open %s", first.name, library.Quote(first.id)+library.TargetFlag(d.ctx))
	default:
		d.say("\n%s is at %s", first.name, opened.GetUrl())
	}
	form, err := library.Ask(d.ctx, getJobFormProcedure, &firstjobv1.GetJobFormRequest{Target: library.Target(d.ctx), AppId: first.id}, &firstjobv1.GetJobFormResponse{})
	if err != nil {
		return err
	}
	if form.GetJobId() != "" {
		for _, blocker := range form.GetBlockers() {
			d.say("First job: %s", blocker)
		}
		if line := job.StartLine(form); line != "" {
			d.say("Its first job: %s", line+library.TargetFlag(d.ctx))
		}
	}
	return d.missingKeys(apps)
}

// open asks for the address of an app, and waits a little for one that starts.
func (d *firstDay) open(id string) (*libraryv1.OpenAppResponse, error) {
	for try := 1; ; try++ {
		answer, err := library.Ask(d.ctx, openAppProcedure, &libraryv1.OpenAppRequest{Target: library.Target(d.ctx), AppId: id}, &libraryv1.OpenAppResponse{})
		if err != nil || answer.GetDesktopWindow() || answer.GetUrl() != "" || answer.GetState() != libraryv1.AppState_APP_STATE_STARTING || try == openTries {
			return answer, err
		}
		time.Sleep(lookAgain)
	}
}

func (d *firstDay) missingKeys(apps []app) error {
	all, err := library.Ask(d.ctx, listKeysProcedure, &keysv1.ListKeysRequest{Target: library.Target(d.ctx)}, &keysv1.ListKeysResponse{})
	if err != nil {
		return err
	}
	here := ""
	for _, key := range all.GetKeys() {
		if key.GetState() != keysv1.KeyState_KEY_STATE_MISSING {
			continue
		}
		at := slices.IndexFunc(apps, func(one app) bool {
			return slices.ContainsFunc(key.GetWantedBy(), func(link *libraryv1.Link) bool { return link.GetRequired() && link.GetId() == one.id })
		})
		if at < 0 {
			continue
		}
		if here == "" {
			opened, err := d.open(thisApp)
			if err != nil {
				return err
			}
			if opened.GetDesktopWindow() || opened.GetUrl() == "" {
				d.say("%s needs a key: %s. Open Keys in Vrooli on this computer.", apps[at].name, key.GetName())
				continue
			}
			here = opened.GetUrl()
		}
		d.say("%s needs a key: %s. Give it at %s", apps[at].name, key.GetName(), strings.TrimRight(here, "/")+keys.Page(key))
	}
	return nil
}
