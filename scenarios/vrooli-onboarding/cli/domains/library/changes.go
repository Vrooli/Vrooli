package library

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ExitError ends the command with a code after its answer was printed, so --json
// stays readable when the answer is no.
type ExitError struct{ Text string }

func (e *ExitError) Error() string { return e.Text }

// ExitCode says that the question was answered, and that the answer is no.
func (e *ExitError) ExitCode() int { return 2 }

const (
	idForm   = "<id>"
	pairForm = "<id>=<value>"
)

// wishFlags are the ways to say what should be different, one row per wish.
var wishFlags = []struct {
	flag string
	// form is what follows the flag: idForm, pairForm, or nothing.
	form string
	wish func(id, value string) (*libraryv1.Wish, error)
	read func(*libraryv1.Wish) (string, bool)
}{
	{"add", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetAddApp().GetAppId(), w.GetAddApp() != nil && w.GetAddApp().Mode == nil
	}},
	{"bring-back", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		mode, err := libraryv1.Mode_MODE_UNSPECIFIED, error(nil)
		if value != "none" {
			mode, err = ModeNamed(value)
		}
		return &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id, Mode: mode.Enum()}}}, err
	}, func(w *libraryv1.Wish) (string, bool) {
		was := "none"
		if mode := w.GetAddApp().GetMode(); mode != libraryv1.Mode_MODE_UNSPECIFIED {
			was = modeName(mode)
		}
		return w.GetAddApp().GetAppId() + "=" + was, w.GetAddApp() != nil && w.GetAddApp().Mode != nil
	}},
	{"clear", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_ClearMode{ClearMode: &libraryv1.ClearMode{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) { return w.GetClearMode().GetAppId(), w.GetClearMode() != nil }},
	{"mode", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		mode, err := ModeNamed(value)
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: mode}}}, err
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetSetMode().GetAppId() + "=" + modeName(w.GetSetMode().GetMode()), w.GetSetMode() != nil
	}},
	{"restart", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RestartApp{RestartApp: &libraryv1.RestartApp{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) { return w.GetRestartApp().GetAppId(), w.GetRestartApp() != nil }},
	{"update", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetUpdateApp().GetAppId(), w.GetUpdateApp() != nil && !w.GetUpdateApp().GetSetMineAside()
	}},
	{"update-changed", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: id, SetMineAside: true}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetUpdateApp().GetAppId(), w.GetUpdateApp().GetSetMineAside()
	}},
	{"go-back", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetGoBack().GetAppId(), w.GetGoBack() != nil && w.GetGoBack().GetRelease() == "" && w.GetGoBack().GetDataCopy() == ""
	}},
	{"go-back-to", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: id, Release: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetGoBack().GetAppId() + "=" + w.GetGoBack().GetRelease(), w.GetGoBack().GetRelease() != ""
	}},
	{"go-back-with-data", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: id, DataCopy: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetGoBack().GetAppId() + "=" + w.GetGoBack().GetDataCopy(), w.GetGoBack().GetDataCopy() != ""
	}},
	{"remove", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		remove := w.GetRemoveApp()
		return remove.GetAppId(), remove != nil && !remove.GetDeleteData() && remove.GetRelease()+remove.GetDataCopy()+remove.GetDeleteCopy() == ""
	}},
	{"remove-with-data", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, DeleteData: true}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemoveApp().GetAppId(), w.GetRemoveApp().GetDeleteData()
	}},
	{"remove-using-data", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, DataCopy: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemoveApp().GetAppId() + "=" + w.GetRemoveApp().GetDataCopy(), w.GetRemoveApp().GetDataCopy() != ""
	}},
	{"delete-kept", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, Release: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemoveApp().GetAppId() + "=" + w.GetRemoveApp().GetRelease(), w.GetRemoveApp().GetRelease() != ""
	}},
	{"delete-kept-data", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemoveApp{RemoveApp: &libraryv1.RemoveApp{AppId: id, DeleteCopy: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemoveApp().GetAppId() + "=" + w.GetRemoveApp().GetDeleteCopy(), w.GetRemoveApp().GetDeleteCopy() != ""
	}},
	{"part", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		if value != "on" && value != "off" {
			return nil, fmt.Errorf("%q is not on or off", value)
		}
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: id, On: value == "on"}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		value := "off"
		if w.GetSetPart().GetOn() {
			value = "on"
		}
		return w.GetSetPart().GetPartId() + "=" + value, w.GetSetPart() != nil
	}},
	{"room", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetRoom{SetRoom: &libraryv1.SetRoom{AppId: id, Kind: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetSetRoom().GetAppId() + "=" + w.GetSetRoom().GetKind(), w.GetSetRoom() != nil
	}},
	{"keep-mine", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_KeepMine{KeepMine: &libraryv1.KeepMine{AppId: id, Version: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetKeepMine().GetAppId() + "=" + w.GetKeepMine().GetVersion(), w.GetKeepMine() != nil
	}},
	{"remove-part", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemovePart{RemovePart: &libraryv1.RemovePart{PartId: id}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemovePart().GetPartId(), w.GetRemovePart() != nil && !w.GetRemovePart().GetDeleteData()
	}},
	{"remove-part-with-data", idForm, func(id, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_RemovePart{RemovePart: &libraryv1.RemovePart{PartId: id, DeleteData: true}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetRemovePart().GetPartId(), w.GetRemovePart().GetDeleteData()
	}},
	{"rule", pairForm, func(id, value string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_SetRule{SetRule: &libraryv1.SetRule{RuleId: id, Value: value}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) {
		return w.GetSetRule().GetRuleId() + "=" + w.GetSetRule().GetValue(), w.GetSetRule() != nil
	}},
	{"tidy", "", func(_, _ string) (*libraryv1.Wish, error) {
		return &libraryv1.Wish{Wish: &libraryv1.Wish_TidyHouse{TidyHouse: &libraryv1.TidyHouse{}}}, nil
	}, func(w *libraryv1.Wish) (string, bool) { return "", w.GetTidyHouse() != nil }},
}

// copyFlags name one copy. Without the name they would mean the whole app.
var copyFlags = map[string]bool{"go-back-to": true, "go-back-with-data": true, "remove-using-data": true, "delete-kept": true, "delete-kept-data": true}

func ModeNamed(value string) (libraryv1.Mode, error) {
	mode, err := enum(libraryv1.Mode_value, "MODE_", value)
	return libraryv1.Mode(mode), err
}

func modeName(mode libraryv1.Mode) string {
	return strings.ReplaceAll(word(mode.String(), "MODE_"), " ", "_")
}

// Wishes reads from the flags what should be different.
func Wishes(ctx cliapp.OperationContext) ([]*libraryv1.Wish, error) {
	var all []*libraryv1.Wish
	for _, row := range wishFlags {
		given := ctx.FlagValues(row.flag)
		if row.form == "" {
			given = nil
			if ctx.BoolFlag(row.flag) {
				given = []string{""}
			}
		}
		for _, given := range given {
			id, value, paired := strings.Cut(strings.TrimSpace(given), "=")
			if row.form != "" && (id == "" || paired != (row.form == pairForm)) {
				return nil, fmt.Errorf("--%s takes %s, not %q", row.flag, row.form, given)
			}
			if copyFlags[row.flag] && value == "" {
				return nil, fmt.Errorf("--%s needs the name of the copy. The plan for this app shows it", row.flag)
			}
			wish, err := row.wish(id, value)
			if err != nil {
				return nil, fmt.Errorf("--%s: %w", row.flag, err)
			}
			all = append(all, wish)
		}
	}
	for _, one := range allowances {
		for _, id := range ctx.FlagValues(one.flag) {
			if !one.allow(all, strings.TrimSpace(id)) {
				return nil, fmt.Errorf("--%s %s goes with %s that app", one.flag, id, one.goesWith)
			}
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("say what should change, for example: %s plan --add <app>", name)
	}
	return all, nil
}

// allowance is no wish by itself: it lets one of the others go on although
// something is in the way.
type allowance struct {
	flag, goesWith string
	kind           libraryv1.LiftKind
	// in finds the app of a wish that can carry it, and where it is said.
	in func(*libraryv1.Wish) (string, *bool)
}

const withoutCopy, tryAgain = "without-copy", "try-again"

var allowances = []allowance{
	{withoutCopy, "adding, updating or going back with", libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY, func(wish *libraryv1.Wish) (string, *bool) {
		switch wish := wish.GetWish().(type) {
		case *libraryv1.Wish_AddApp:
			return wish.AddApp.GetAppId(), &wish.AddApp.WithoutCopy
		case *libraryv1.Wish_UpdateApp:
			return wish.UpdateApp.GetAppId(), &wish.UpdateApp.WithoutCopy
		case *libraryv1.Wish_GoBack:
			return wish.GoBack.GetAppId(), &wish.GoBack.WithoutCopy
		}
		return "", nil
	}},
	{tryAgain, "adding or updating", libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN, func(wish *libraryv1.Wish) (string, *bool) {
		switch wish := wish.GetWish().(type) {
		case *libraryv1.Wish_AddApp:
			return wish.AddApp.GetAppId(), &wish.AddApp.TryAgain
		case *libraryv1.Wish_UpdateApp:
			return wish.UpdateApp.GetAppId(), &wish.UpdateApp.TryAgain
		}
		return "", nil
	}},
}

func (a allowance) allow(wishes []*libraryv1.Wish, id string) bool {
	for _, wish := range wishes {
		if app, said := a.in(wish); said != nil && app != "" && app == id {
			*said = true
			return true
		}
	}
	return false
}

// liftFlag is how a person allows it here.
func liftFlag(kind libraryv1.LiftKind) string {
	if kind == libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE {
		return "update-changed"
	}
	for _, one := range allowances {
		if one.kind == kind {
			return one.flag
		}
	}
	return ""
}

// flagsOf writes a wish the way a person would type it.
func flagsOf(wish *libraryv1.Wish) string {
	for _, row := range wishFlags {
		if value, is := row.read(wish); is {
			return strings.TrimSpace("--" + row.flag + " " + value)
		}
	}
	return ""
}

func plan(ctx cliapp.OperationContext) (*libraryv1.PlanChangeResponse, error) {
	asked, err := Wishes(ctx)
	if err != nil {
		return nil, err
	}
	return Ask(ctx, planProcedure, &libraryv1.PlanChangeRequest{Target: Target(ctx), Wishes: asked}, &libraryv1.PlanChangeResponse{})
}

// PlanReport says what a plan would do, and how to say yes to it.
func PlanReport(ctx cliapp.OperationContext, answer *libraryv1.PlanChangeResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "What will be different"}
	for _, change := range answer.GetChanges() {
		line := change.GetSentence()
		if change.DownloadBytes != nil && len(change.Space) == 0 {
			line += " Download: " + Size(change.GetDownloadBytes()) + "."
		}
		report.Results = append(report.Results, line)
		report.Results = append(report.Results, copies(change)...)
	}
	if answer.GetDesktop() || len(answer.BlockedSpace) > 0 {
		report.Results = append(report.Results, Costs(answer)...)
	}
	for _, blocker := range answer.GetBlockers() {
		report.Summary = append(report.Summary, "In the way: "+blocker)
	}
	for _, lift := range answer.GetLifts() {
		if flag := liftFlag(lift.GetKind()); flag != "" {
			report.Summary = append(report.Summary, fmt.Sprintf("You can allow it with --%s %s. %s", flag, lift.GetAppId(), lift.GetSentence()))
		}
	}
	for _, warning := range answer.GetWarnings() {
		report.Summary = append(report.Summary, "Know: "+warning)
	}
	switch {
	case len(answer.GetBlockers()) > 0:
	case len(answer.GetChanges()) == 0:
		report.Summary = append(report.Summary, "It is already so. Nothing changes.")
	case !answer.GetComputer().GetCanChange():
		report.Summary = append(report.Summary, NeedApproval)
	default:
		report.Summary = append(report.Summary, fmt.Sprintf("%d changes. Nothing is done yet.", len(answer.GetChanges())))
		yes := fmt.Sprintf("%s apply --plan-id %s --plan-digest %s", name, Quote(answer.GetPlanId()), Quote(answer.GetPlanDigest()))
		yes += TargetFlag(ctx)
		report.RetrievalHints = []string{"To say yes before " + answer.GetExpiresAt().AsTime().Local().Format("15:04") + ": " + yes}
	}
	return report
}

// copies names what a person can go back to, with the name to ask for it.
func copies(change *libraryv1.Change) []string {
	var lines []string
	for _, kept := range change.GetKeptReleases() {
		lines = append(lines, fmt.Sprintf("  Your changed copy %s: version %s, kept on %s", kept.GetRelease(), kept.GetVersion(), day(kept.GetKeptAt())))
	}
	for _, kept := range change.GetData().GetCopies() {
		lines = append(lines, fmt.Sprintf("  What you made until %s: copy %s, %s", day(kept.GetKeptAt()), kept.GetId(), Size(kept.GetBytes())))
	}
	return lines
}

func day(at *timestamppb.Timestamp) string { return at.AsTime().Local().Format("2 January 2006 15:04") }

// NeedApproval is the next action for a caller with permission to plan only.
const NeedApproval = "Review only. Ask someone who can change this computer to approve the plan in Vrooli."

// Approval checks whether it makes sense to ask for a decision in this session.
// The service still checks fresh authority independently on every change.
func Approval(plan *libraryv1.PlanChangeResponse) error {
	if len(plan.GetChanges()) > 0 && !plan.GetComputer().GetCanChange() {
		return &ExitError{Text: NeedApproval}
	}
	return nil
}

// PlanOutcome is an error when something is in the way of a plan.
func PlanOutcome(answer *libraryv1.PlanChangeResponse) error {
	if len(answer.GetBlockers()) > 0 {
		return &ExitError{Text: "this cannot be done: " + strings.Join(answer.GetBlockers(), " ")}
	}
	return nil
}

func apply(ctx cliapp.OperationContext) (*libraryv1.ApplyChangeResponse, error) {
	return SayYes(ctx, ctx.Flag("plan-id"), ctx.Flag("plan-digest"))
}

// SayYes starts one plan. Saying the same yes twice is one change.
func SayYes(ctx cliapp.OperationContext, id, digest string) (*libraryv1.ApplyChangeResponse, error) {
	sum := sha256.Sum256([]byte(id))
	return Ask(ctx, applyProcedure, &libraryv1.ApplyChangeRequest{
		Target: Target(ctx), PlanId: id, PlanDigest: digest, IdempotencyKey: "terminal-" + hex.EncodeToString(sum[:16]),
	}, &libraryv1.ApplyChangeResponse{})
}

// Moved says that a yes was refused because its plan is no longer true.
func Moved(err error) bool {
	var refused *cliutil.APIError
	return errors.As(err, &refused) && refused.Code == "aborted"
}

func applyReport(ctx cliapp.OperationContext, answer *libraryv1.ApplyChangeResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Started."}, NextCommand: []string{name + " change " + Quote(answer.GetChangeId()) + " --wait" + TargetFlag(ctx)}}
}

func change(ctx cliapp.OperationContext) (*libraryv1.GetChangeResponse, error) {
	if ctx.BoolFlag("wait") {
		return Follow(ctx, ctx.Positional("change"), followEvery, nil)
	}
	return look(ctx, ctx.Positional("change"))
}

func look(ctx cliapp.OperationContext, id string) (*libraryv1.GetChangeResponse, error) {
	return Ask(ctx, changeProcedure, &libraryv1.GetChangeRequest{Target: Target(ctx), ChangeId: id}, &libraryv1.GetChangeResponse{})
}

// Follow stays with a change until it ends, and tells every answer. The change is
// not this program's: it goes on when the API restarts, which a change can cause,
// and the API can come back at another address.
func Follow(ctx cliapp.OperationContext, id string, every time.Duration, tell func(*libraryv1.GetChangeResponse)) (*libraryv1.GetChangeResponse, error) {
	answered := time.Now()
	for {
		answer, err := look(ctx, id)
		switch {
		case err == nil:
			answered = time.Now()
			if tell != nil {
				tell(answer)
			}
			if answer.GetFinished() {
				return answer, nil
			}
		case !unreachable(err) || time.Since(answered) > patience:
			return nil, fmt.Errorf("the change goes on, and cannot be seen now. To see it again: %s change %s --wait: %w", name, Quote(id)+TargetFlag(ctx), err)
		default:
			ctx.Core().RebindToDetectedAPI()
		}
		time.Sleep(every)
	}
}

// unreachable says that nobody answered, which passes. A refusal does not.
func unreachable(err error) bool {
	if errors.Is(err, applibrary.ErrComputer) || errors.Is(err, applibrary.ErrList) {
		return false
	}
	var answered *cliutil.APIError
	return !errors.As(err, &answered) || answered.StatusCode == http.StatusBadGateway || answered.StatusCode == http.StatusServiceUnavailable
}

func changeReport(ctx cliapp.OperationContext, answer *libraryv1.GetChangeResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{"Still working."}, ResultsHeading: "Steps", ListShaped: true, ResultCount: len(answer.GetSteps())}
	done := 0
	for _, step := range answer.GetSteps() {
		if step.GetState() == libraryv1.StepState_STEP_STATE_DONE {
			done++
		}
		line := word(step.GetState().String(), "STEP_STATE_") + ": " + step.GetChange().GetSentence()
		for _, more := range []string{step.GetError(), step.GetNextAction()} {
			if more != "" {
				line += " " + more
			}
		}
		report.Results = append(report.Results, line)
	}
	if !answer.GetFinished() {
		report.RetrievalHints = []string{name + " change " + Quote(answer.GetChangeId()) + " --wait" + TargetFlag(ctx)}
		return report
	}
	report.Summary = []string{fmt.Sprintf("%d of %d done.", done, len(answer.GetSteps()))}
	if len(answer.GetUndo()) > 0 {
		back := make([]string, 0, len(answer.GetUndo()))
		for _, wish := range answer.GetUndo() {
			back = append(back, flagsOf(wish))
		}
		report.RetrievalHints = []string{"To go back: " + name + " plan " + strings.Join(back, " ")}
	}
	return report
}

// ChangeOutcome is an error when a change ended and not every step was done.
func ChangeOutcome(answer *libraryv1.GetChangeResponse) error {
	if !answer.GetFinished() {
		return nil
	}
	failed := 0
	for _, step := range answer.GetSteps() {
		if step.GetState() != libraryv1.StepState_STEP_STATE_DONE {
			failed++
		}
	}
	if failed > 0 {
		return &ExitError{Text: fmt.Sprintf("%d of %d steps were not done", failed, len(answer.GetSteps()))}
	}
	return nil
}

func changes(ctx cliapp.OperationContext) (*libraryv1.ListChangesResponse, error) {
	return Ask(ctx, changesProcedure, &libraryv1.ListChangesRequest{Target: Target(ctx), PageToken: ctx.Flag("before")}, &libraryv1.ListChangesResponse{})
}

func changesReport(_ cliapp.OperationContext, answer *libraryv1.ListChangesResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary: []string{"What changed on " + answer.GetComputer().GetName()}, ResultsHeading: "Newest first",
		ListShaped: true, ResultCount: len(answer.GetChanges()), RetrievalHints: []string{name + " change <change-id>"},
	}
	if len(answer.GetChanges()) == 0 {
		report.Summary, report.RetrievalHints = []string{"Nothing was changed here yet."}, nil
	}
	for _, past := range answer.GetChanges() {
		line := fmt.Sprintf("%s (%s): %s", past.GetAt().AsTime().Local().Format("2 January 15:04"), past.GetChangeId(), past.GetSentence())
		switch {
		case !past.GetFinished():
			line += " Still working."
		case past.GetFailedCount() > 0:
			line += fmt.Sprintf(" Not done: %d.", past.GetFailedCount())
		}
		if past.GetCanUndo() {
			line += " Can be undone."
		}
		report.Results = append(report.Results, line)
	}
	if answer.GetNextPageToken() != "" {
		report.RetrievalHints = append(report.RetrievalHints, "Earlier ones: "+name+" changes --before "+answer.GetNextPageToken())
	}
	return report
}
