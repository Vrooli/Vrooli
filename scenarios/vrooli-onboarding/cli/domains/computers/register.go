// Package computers is the terminal's side of a person's computers: add one, see
// them, leave changes for one that sleeps, move an app, and let one go.
package computers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
	"vrooli-onboarding/cli/domains/library"
)

const (
	listProcedure     = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/ListComputers"
	inviteProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/CreateInvite"
	knocksProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/ListKnocks"
	answerProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/AnswerKnock"
	waitingProcedure  = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/ListWaiting"
	queueProcedure    = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/QueueChange"
	cancelProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/CancelWaiting"
	planMoveProcedure = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/PlanMove"
	moveProcedure     = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/StartMove"
	getMoveProcedure  = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/GetMove"
	giveBackProcedure = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/GiveBack"
	nearbyProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/ListNearby"
	joinProcedure     = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/AskToJoin"
	getAskProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/GetAsk"
	levelProcedure    = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/SetLevel"
	moreProcedure     = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/AskForMore"
	restartProcedure  = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/RestartComputer"
	forgetProcedure   = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/ForgetComputer"

	name = "vrooli-onboarding computers"
)

// followEvery is how often a move is asked how far it is.
var followEvery = 2 * time.Second

// ManifestHandlers binds the computers commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"ComputersService.ListComputers":   cliapp.ProtoList(list, listReport),
		"ComputersService.CreateInvite":    cliapp.ProtoMutation(invite, inviteReport),
		"ComputersService.ListKnocks":      cliapp.ProtoList(knocks, knocksReport),
		"ComputersService.AnswerKnock":     cliapp.ProtoMutation(answerKnock, answerReport),
		"ComputersService.ListWaiting":     cliapp.ProtoList(waiting, waitingReport),
		"ComputersService.QueueChange":     cliapp.ProtoMutation(queue, queueReport),
		"ComputersService.CancelWaiting":   cliapp.ProtoMutation(cancel, cancelReport),
		"ComputersService.PlanMove":        cliapp.ProtoListOutcome(planMove, planMoveReport, planMoveOutcome),
		"ComputersService.StartMove":       cliapp.ProtoMutation(move, moveReport),
		"ComputersService.GetMove":         cliapp.ProtoListOutcome(getMove, getMoveReport, moveOutcome),
		"ComputersService.GiveBack":        cliapp.ProtoMutation(giveBack, giveBackReport),
		"ComputersService.ListNearby":      cliapp.ProtoList(nearby, nearbyReport),
		"ComputersService.AskToJoin":       cliapp.ProtoMutation(join, joinReport),
		"ComputersService.GetAsk":          cliapp.ProtoList(getAsk, getAskReport),
		"ComputersService.SetLevel":        cliapp.ProtoMutation(setLevel, setLevelReport),
		"ComputersService.AskForMore":      cliapp.ProtoMutation(askForMore, askForMoreReport),
		"ComputersService.RestartComputer": cliapp.ProtoMutation(restart, restartReport),
		"ComputersService.ForgetComputer":  cliapp.ProtoMutation(forget, forgetReport),
	}
}

// word is an enum's value as a person types and reads it.
func word(value fmt.Stringer, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(value.String(), prefix))
}

// typed reads such a word. The first value of an enum means that nothing was said.
func typed[E ~int32](values map[string]int32, prefix, given string) (E, error) {
	at := values[prefix+strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(given), "-", "_"))]
	if at == 0 {
		return 0, fmt.Errorf("%q is not one of the answers. See --help", given)
	}
	return E(at), nil
}

func level(given string) (computersv1.Level, error) {
	return typed[computersv1.Level](computersv1.Level_value, "LEVEL_", given)
}

// once makes a yes that is sent twice one yes.
func once(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return "terminal-" + hex.EncodeToString(sum[:16])
}

func list(ctx cliapp.OperationContext) (*computersv1.ListComputersResponse, error) {
	return library.Ask(ctx, listProcedure, &computersv1.ListComputersRequest{}, &computersv1.ListComputersResponse{})
}

func listReport(_ cliapp.OperationContext, answer *computersv1.ListComputersResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Your computers", ListShaped: true, ResultCount: len(answer.GetComputers()), RetrievalHints: []string{name + " invite"}}
	for _, trouble := range []string{answer.GetUnavailable(), answer.GetCostsUnknown()} {
		if trouble != "" {
			report.Summary = append(report.Summary, trouble)
		}
	}
	for _, one := range answer.GetComputers() {
		line := one.GetTarget() + ": " + one.GetName()
		switch one.GetPresence() {
		case computersv1.Presence_PRESENCE_HERE:
			line += ". This computer"
		case computersv1.Presence_PRESENCE_ASLEEP:
			line += ". Asleep"
			if one.GetLastHeardAt() != nil {
				line += " since " + one.GetLastHeardAt().AsTime().Local().Format("2 January 15:04")
			}
		default:
			line += ". Awake"
		}
		if one.GetLevel() != computersv1.Level_LEVEL_UNSPECIFIED {
			line += ". Level: " + word(one.GetLevel(), "LEVEL_")
		}
		if one.AppCount != nil {
			line += fmt.Sprintf(". %d apps", one.GetAppCount())
		}
		if one.GetWaitingCount() > 0 {
			line += fmt.Sprintf(". %d changes wait", one.GetWaitingCount())
		}
		if rental := one.GetRental(); rental != nil {
			line += fmt.Sprintf(". Rented: %s an hour, %s so far", rental.GetCostPerHour(), rental.GetCostSoFar())
			if rental.GetStillCostsWhenOff() {
				line += ". It costs money until you give it back"
			}
		}
		report.Results = append(report.Results, line)
	}
	return report
}

func invite(ctx cliapp.OperationContext) (*computersv1.CreateInviteResponse, error) {
	answer, err := library.Ask(ctx, inviteProcedure, &computersv1.CreateInviteRequest{}, &computersv1.CreateInviteResponse{})
	if err != nil {
		return nil, err
	}
	// Older services return a command without the setup it will perform.
	if answer.GetProfile() != "minimal" || answer.GetLimit() != "look-only" ||
		answer.GetReleaseVersion() == "" || answer.GetInstallBaseUrl() == "" || answer.GetControlPlaneUrl() == "" ||
		(answer.GetCommand() == "" && answer.GetWindowsCommand() == "") {
		return nil, fmt.Errorf("the minimal, look-only setup details are incomplete. Update Vrooli on this computer and try again")
	}
	return answer, nil
}

func inviteReport(_ cliapp.OperationContext, answer *computersv1.CreateInviteResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{Result: []string{
		"Minimal setup for Vrooli " + answer.GetReleaseVersion() + ". It installs the tools and source files and starts Bridge automatically. It adds no apps.",
		"Check the download location " + answer.GetInstallBaseUrl() + " and the Bridge address " + answer.GetControlPlaneUrl() + " before running it.",
		"The other computer sets a look-only limit. Compare the request ID and all three words on both computers before approving here.",
	}, NextCommand: []string{name + " knocks"}}
	if strings.HasPrefix(answer.GetControlPlaneUrl(), "http:") {
		report.Result = append(report.Result, "This address uses an unencrypted connection. Continue only on a network you trust.")
	}
	if answer.GetCommand() != "" {
		report.Result = append(report.Result, "Linux and macOS: "+answer.GetCommand())
	}
	if answer.GetWindowsCommand() != "" {
		report.Result = append(report.Result, "Windows PowerShell asks for administrator approval.", answer.GetWindowsCommand())
	}
	return report
}

func knocks(ctx cliapp.OperationContext) (*computersv1.ListKnocksResponse, error) {
	return library.Ask(ctx, knocksProcedure, &computersv1.ListKnocksRequest{}, &computersv1.ListKnocksResponse{})
}

func knocksReport(_ cliapp.OperationContext, answer *computersv1.ListKnocksResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "They ask to join", ListShaped: true, ResultCount: len(answer.GetKnocks())}
	if len(answer.GetKnocks()) == 0 {
		report.Summary = []string{"Nobody asks to join."}
		return report
	}
	report.Summary = []string{"Compare the request ID and all three words on both screens. Look only lets you read Vrooli and Bridge information. Rejoining keeps existing permissions."}
	for _, one := range answer.GetKnocks() {
		line := fmt.Sprintf("%s: %s (%s). Words: %s", one.GetId(), one.GetName(), one.GetOs(), strings.Join(one.GetWords(), " "))
		if key := one.GetKeyFingerprint(); key != "" {
			line += ". Key fingerprint: " + key
		}
		report.Results = append(report.Results, line)
	}
	report.RetrievalHints = []string{name + " answer <id> --level look_only", name + " answer <id> --no"}
	return report
}

func answerKnock(ctx cliapp.OperationContext) (*computersv1.AnswerKnockResponse, error) {
	request := &computersv1.AnswerKnockRequest{Id: ctx.Positional("id"), Yes: !ctx.BoolFlag("no")}
	if request.Yes == (ctx.Flag("level") == "") {
		return nil, fmt.Errorf("say either --level <what it may do>, or --no")
	}
	if request.Yes {
		var err error
		if request.Level, err = level(ctx.Flag("level")); err != nil {
			return nil, err
		}
	}
	return library.Ask(ctx, answerProcedure, request, &computersv1.AnswerKnockResponse{})
}

func answerReport(ctx cliapp.OperationContext, answer *computersv1.AnswerKnockResponse) cliapp.MutationReport {
	if ctx.BoolFlag("no") {
		return cliapp.MutationReport{Result: []string{"It stays out."}}
	}
	return cliapp.MutationReport{Result: []string{"It joined as " + answer.GetTarget() + "."}, NextCommand: []string{name + " list"}}
}

func waiting(ctx cliapp.OperationContext) (*computersv1.ListWaitingResponse, error) {
	return library.Ask(ctx, waitingProcedure, &computersv1.ListWaitingRequest{Target: ctx.Flag("target")}, &computersv1.ListWaitingResponse{})
}

func waitingLine(one *computersv1.Waiting) string {
	line := one.GetId() + ": " + one.GetSentence()
	switch {
	case one.GetTrouble() != "":
		line += " " + one.GetTrouble()
	case !one.GetDropped() && one.GetDroppedAt() != nil:
		line += " Waits until " + one.GetDroppedAt().AsTime().Local().Format("2 January 15:04") + "."
	}
	return line
}

func waitingReport(_ cliapp.OperationContext, answer *computersv1.ListWaitingResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "In this order", ListShaped: true, ResultCount: len(answer.GetWaiting())}
	if len(answer.GetWaiting()) == 0 {
		report.Summary = []string{"Nothing waits."}
		return report
	}
	for _, one := range answer.GetWaiting() {
		report.Results = append(report.Results, waitingLine(one))
	}
	report.RetrievalHints = []string{name + " cancel <id>"}
	return report
}

func queue(ctx cliapp.OperationContext) (*computersv1.QueueChangeResponse, error) {
	wishes, err := library.Wishes(ctx)
	if err != nil {
		return nil, err
	}
	request := &computersv1.QueueChangeRequest{Target: ctx.Flag("target"), Wishes: wishes}
	said, err := proto.MarshalOptions{Deterministic: true}.Marshal(request)
	if err != nil {
		return nil, err
	}
	// The same line typed again on another day is another change.
	request.IdempotencyKey = once(string(said), time.Now().Format(time.DateOnly))
	return library.Ask(ctx, queueProcedure, request, &computersv1.QueueChangeResponse{})
}

func queueReport(_ cliapp.OperationContext, answer *computersv1.QueueChangeResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{waitingLine(answer.GetWaiting())}, NextCommand: []string{name + " waiting"}}
}

func cancel(ctx cliapp.OperationContext) (*computersv1.CancelWaitingResponse, error) {
	return library.Ask(ctx, cancelProcedure, &computersv1.CancelWaitingRequest{Id: ctx.Positional("id")}, &computersv1.CancelWaitingResponse{})
}

func cancelReport(cliapp.OperationContext, *computersv1.CancelWaitingResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"It does not wait any more."}}
}

func planMove(ctx cliapp.OperationContext) (*computersv1.PlanMoveResponse, error) {
	from := ctx.Flag("from")
	if from == "" {
		from = "local"
	}
	return library.Ask(ctx, planMoveProcedure, &computersv1.PlanMoveRequest{AppId: ctx.Positional("app"), From: from, To: ctx.Flag("to")}, &computersv1.PlanMoveResponse{})
}

func planMoveReport(_ cliapp.OperationContext, answer *computersv1.PlanMoveResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Goes along", Results: answer.GetGoesAlong()}
	for _, blocker := range answer.GetBlockers() {
		report.Summary = append(report.Summary, "In the way: "+blocker)
	}
	for _, warning := range answer.GetWarnings() {
		report.Summary = append(report.Summary, "Know: "+warning)
	}
	for _, missing := range answer.GetMissingThere() {
		report.Summary = append(report.Summary, "Missing there: "+missing)
	}
	if len(answer.GetBlockers()) == 0 {
		report.Summary = append(report.Summary, "Nothing is done yet.")
		report.RetrievalHints = []string{fmt.Sprintf("To say yes: %s move --plan-id %s --plan-digest %s", name, answer.GetPlanId(), answer.GetPlanDigest())}
	}
	return report
}

func planMoveOutcome(answer *computersv1.PlanMoveResponse) error {
	if len(answer.GetBlockers()) > 0 {
		return &library.ExitError{Text: "this cannot be done: " + strings.Join(answer.GetBlockers(), " ")}
	}
	return nil
}

func move(ctx cliapp.OperationContext) (*computersv1.StartMoveResponse, error) {
	id := ctx.Flag("plan-id")
	return library.Ask(ctx, moveProcedure, &computersv1.StartMoveRequest{PlanId: id, PlanDigest: ctx.Flag("plan-digest"), IdempotencyKey: once(id)}, &computersv1.StartMoveResponse{})
}

func moveReport(_ cliapp.OperationContext, answer *computersv1.StartMoveResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Started. The old copy stays."}, NextCommand: []string{name + " moving " + answer.GetMoveId() + " --wait"}}
}

func getMove(ctx cliapp.OperationContext) (*computersv1.GetMoveResponse, error) {
	for {
		answer, err := library.Ask(ctx, getMoveProcedure, &computersv1.GetMoveRequest{MoveId: ctx.Positional("move")}, &computersv1.GetMoveResponse{})
		if err != nil || answer.GetFinished() || !ctx.BoolFlag("wait") {
			return answer, err
		}
		time.Sleep(followEvery)
	}
}

func getMoveReport(ctx cliapp.OperationContext, answer *computersv1.GetMoveResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{answer.GetSentence()}, ResultsHeading: "Steps", ListShaped: true, ResultCount: len(answer.GetSteps())}
	for _, step := range answer.GetSteps() {
		line := word(step.GetState(), "STEP_STATE_") + ": " + step.GetChange().GetSentence()
		if step.GetState() == libraryv1.StepState_STEP_STATE_FAILED && step.GetError() != "" {
			line += " " + step.GetError()
		}
		report.Results = append(report.Results, line)
	}
	if !answer.GetFinished() {
		report.RetrievalHints = []string{name + " moving " + ctx.Positional("move") + " --wait"}
	}
	return report
}

func moveOutcome(answer *computersv1.GetMoveResponse) error {
	if answer.GetWentBack() {
		return &library.ExitError{Text: "it went back: " + answer.GetSentence()}
	}
	return nil
}

func giveBack(ctx cliapp.OperationContext) (*computersv1.GiveBackResponse, error) {
	return library.Ask(ctx, giveBackProcedure, &computersv1.GiveBackRequest{Target: ctx.Positional("computer"), ConfirmName: ctx.Flag("name")}, &computersv1.GiveBackResponse{})
}

func giveBackReport(ctx cliapp.OperationContext, answer *computersv1.GiveBackResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{Result: []string{answer.GetStatus()}}
	for _, more := range []string{answer.GetCost(), answer.GetFiles()} {
		if more != "" {
			report.Result = append(report.Result, more)
		}
	}
	if !answer.GetProviderConfirmed() {
		report.NextCommand = []string{name + " give-back " + ctx.Positional("computer")}
	}
	return report
}

func nearby(ctx cliapp.OperationContext) (*computersv1.ListNearbyResponse, error) {
	return library.Ask(ctx, nearbyProcedure, &computersv1.ListNearbyRequest{}, &computersv1.ListNearbyResponse{})
}

func nearbyReport(_ cliapp.OperationContext, answer *computersv1.ListNearbyResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Near you", ListShaped: true, ResultCount: len(answer.GetNearby())}
	if len(answer.GetNearby()) == 0 {
		report.Summary = []string{"No other computer was found."}
	}
	for _, one := range answer.GetNearby() {
		report.Results = append(report.Results, one.GetId()+": "+one.GetName())
	}
	return report
}

func join(ctx cliapp.OperationContext) (*computersv1.AskToJoinResponse, error) {
	use, err := typed[computersv1.JoinUse](computersv1.JoinUse_value, "JOIN_USE_", ctx.Flag("use"))
	if err != nil {
		return nil, err
	}
	return library.Ask(ctx, joinProcedure, &computersv1.AskToJoinRequest{NearbyId: ctx.Positional("nearby"), Use: use}, &computersv1.AskToJoinResponse{})
}

func joinReport(_ cliapp.OperationContext, answer *computersv1.AskToJoinResponse) cliapp.MutationReport {
	return cliapp.MutationReport{
		Result:      []string{"Somebody at the other computer says yes or no.", "Both computers show these words: " + strings.Join(answer.GetWords(), " ")},
		NextCommand: []string{name + " asked " + answer.GetAskId()},
	}
}

func getAsk(ctx cliapp.OperationContext) (*computersv1.GetAskResponse, error) {
	return library.Ask(ctx, getAskProcedure, &computersv1.GetAskRequest{AskId: ctx.Positional("ask")}, &computersv1.GetAskResponse{})
}

var askStates = map[computersv1.AskState]string{
	computersv1.AskState_ASK_STATE_WAITING: "It waits for an answer.", computersv1.AskState_ASK_STATE_YES: "The answer is yes.",
	computersv1.AskState_ASK_STATE_NO: "The answer is no.", computersv1.AskState_ASK_STATE_EXPIRED: "Nobody answered in time. Ask again.",
}

func getAskReport(_ cliapp.OperationContext, answer *computersv1.GetAskResponse) cliapp.ListReport {
	said := askStates[answer.GetState()]
	if answer.GetLevel() != computersv1.Level_LEVEL_UNSPECIFIED {
		said += " Level: " + word(answer.GetLevel(), "LEVEL_") + "."
	}
	return cliapp.ListReport{Summary: []string{said}}
}

func setLevel(ctx cliapp.OperationContext) (*computersv1.SetLevelResponse, error) {
	wanted, err := level(ctx.Flag("level"))
	if err != nil {
		return nil, err
	}
	return library.Ask(ctx, levelProcedure, &computersv1.SetLevelRequest{Target: ctx.Positional("computer"), Level: wanted}, &computersv1.SetLevelResponse{})
}

func setLevelReport(ctx cliapp.OperationContext, _ *computersv1.SetLevelResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"What may be done there from here is now: " + strings.ReplaceAll(ctx.Flag("level"), "_", " ") + "."}, NextCommand: []string{name + " list"}}
}

func askForMore(ctx cliapp.OperationContext) (*computersv1.AskForMoreResponse, error) {
	wanted, err := level(ctx.Flag("level"))
	if err != nil {
		return nil, err
	}
	return library.Ask(ctx, moreProcedure, &computersv1.AskForMoreRequest{Target: ctx.Positional("computer"), Level: wanted}, &computersv1.AskForMoreResponse{})
}

func askForMoreReport(_ cliapp.OperationContext, answer *computersv1.AskForMoreResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Asked. A person at that computer decides."}, NextCommand: []string{name + " asked " + answer.GetAskId()}}
}

func restart(ctx cliapp.OperationContext) (*computersv1.RestartComputerResponse, error) {
	return library.Ask(ctx, restartProcedure, &computersv1.RestartComputerRequest{Target: ctx.Positional("computer"), ConfirmName: ctx.Flag("name")}, &computersv1.RestartComputerResponse{})
}

func restartReport(ctx cliapp.OperationContext, _ *computersv1.RestartComputerResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{ctx.Flag("name") + " restarts."}, NextCommand: []string{name + " list"}}
}

func forget(ctx cliapp.OperationContext) (*computersv1.ForgetComputerResponse, error) {
	return library.Ask(ctx, forgetProcedure, &computersv1.ForgetComputerRequest{Target: ctx.Positional("computer"), ConfirmName: ctx.Flag("name")}, &computersv1.ForgetComputerResponse{})
}

func forgetReport(ctx cliapp.OperationContext, _ *computersv1.ForgetComputerResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{ctx.Flag("name") + " is forgotten here. Nothing on it was deleted."}}
}
