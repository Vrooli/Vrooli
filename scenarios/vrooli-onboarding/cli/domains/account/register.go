// Package account is the terminal's side of supporting Vrooli and of signing
// this computer in. Every decision is made by the API.
package account

import (
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	supportProcedure    = "/vrooli.vrooli_onboarding.v1.support.SupportService/GetSupport"
	checkProcedure      = "/vrooli.vrooli_onboarding.v1.support.SupportService/RefreshSupport"
	invitationProcedure = "/vrooli.vrooli_onboarding.v1.support.SupportService/SetInvitation"
	accountProcedure    = "/vrooli.vrooli_onboarding.v1.support.AccountService/GetAccount"
	signInProcedure     = "/vrooli.vrooli_onboarding.v1.support.AccountService/StartSignIn"
	signInStateProc     = "/vrooli.vrooli_onboarding.v1.support.AccountService/GetSignIn"
	signOutProcedure    = "/vrooli.vrooli_onboarding.v1.support.AccountService/SignOut"

	support = "vrooli-onboarding support"
	account = "vrooli-onboarding account"
)

// followEvery is how often a waiting sign-in is asked about.
var followEvery = 2 * time.Second

// ManifestHandlers binds the support and account commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"SupportService.GetSupport":     cliapp.ProtoList(get, supportReport),
		"SupportService.RefreshSupport": cliapp.ProtoList(check, supportReport),
		"SupportService.SetInvitation":  cliapp.ProtoMutation(invitation, invitationReport),
		"AccountService.GetAccount":     cliapp.ProtoList(show, accountReport),
		"AccountService.StartSignIn":    cliapp.ProtoMutation(signIn, signInReport),
		"AccountService.GetSignIn":      cliapp.ProtoList(signInState, signInStateReport),
		"AccountService.SignOut":        cliapp.ProtoMutation(signOut, signOutReport),
	}
}

func ask[Resp proto.Message](ctx cliapp.OperationContext, procedure string, request proto.Message, response Resp) (Resp, error) {
	var none Resp
	body, err := protojson.Marshal(request)
	if err != nil {
		return none, err
	}
	answer, err := ctx.Core().RequestRoot("POST", procedure, nil, body)
	if err != nil {
		return none, err
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(answer, response); err != nil {
		return none, fmt.Errorf("read the answer: %w", err)
	}
	return response, nil
}

func target(ctx cliapp.OperationContext) string {
	if named := strings.TrimSpace(ctx.Flag("target")); named != "" {
		return named
	}
	return "local"
}

func get(ctx cliapp.OperationContext) (*supportv1.GetSupportResponse, error) {
	return ask(ctx, supportProcedure, &supportv1.GetSupportRequest{Target: target(ctx)}, &supportv1.GetSupportResponse{})
}

func check(ctx cliapp.OperationContext) (*supportv1.GetSupportResponse, error) {
	return ask(ctx, checkProcedure, &supportv1.RefreshSupportRequest{Target: target(ctx)}, &supportv1.GetSupportResponse{})
}

func supportReport(_ cliapp.OperationContext, answer *supportv1.GetSupportResponse) cliapp.ListReport {
	report := cliapp.ListReport{ResultsHeading: "Ways to support"}
	said := "You do not support Vrooli yet."
	if answer.GetSupporter() {
		said = "You support Vrooli."
	}
	report.Summary = []string{said}
	if at := answer.GetCheckedAt(); at != nil {
		report.Summary = append(report.Summary, "Checked with vrooli.com "+at.AsTime().Local().Format("2 January 2006")+".")
	}
	if !answer.GetSignedIn() {
		report.Summary = append(report.Summary, "This computer is not signed in.")
		report.RetrievalHints = []string{account + " sign-in"}
	}
	for _, amount := range answer.GetAmounts() {
		report.Results = append(report.Results, amount.GetLabel()+": "+amount.GetPayUrl())
	}
	return report
}

func invitation(ctx cliapp.OperationContext) (*supportv1.GetSupportResponse, error) {
	seen, never := ctx.BoolFlag("seen"), ctx.BoolFlag("never-again")
	if !seen && !never {
		return nil, fmt.Errorf("say --seen or --never-again")
	}
	return ask(ctx, invitationProcedure, &supportv1.SetInvitationRequest{Target: target(ctx), Seen: seen, NeverAgain: never}, &supportv1.GetSupportResponse{})
}

func invitationReport(ctx cliapp.OperationContext, _ *supportv1.GetSupportResponse) cliapp.MutationReport {
	if ctx.BoolFlag("never-again") {
		return cliapp.MutationReport{Result: []string{"You will not be asked again."}}
	}
	return cliapp.MutationReport{Result: []string{"Noted."}}
}

func show(ctx cliapp.OperationContext) (*supportv1.GetAccountResponse, error) {
	return ask(ctx, accountProcedure, &supportv1.GetAccountRequest{Target: target(ctx)}, &supportv1.GetAccountResponse{})
}

func standing(answer *supportv1.GetAccountResponse) []string {
	said := "This computer is not signed in."
	if answer.GetSignedIn() {
		said = "This computer is signed in."
		if answer.GetEmail() != "" {
			said = "This computer is signed in as " + answer.GetEmail() + "."
		}
	}
	if answer.GetTrouble() != "" {
		return []string{said, answer.GetTrouble()}
	}
	return []string{said}
}

func accountReport(_ cliapp.OperationContext, answer *supportv1.GetAccountResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: standing(answer)}
	if !answer.GetSignedIn() {
		report.RetrievalHints = []string{account + " sign-in"}
	}
	return report
}

func signIn(ctx cliapp.OperationContext) (*supportv1.StartSignInResponse, error) {
	return ask(ctx, signInProcedure, &supportv1.StartSignInRequest{Target: "local", BrowserHere: ctx.BoolFlag("here")}, &supportv1.StartSignInResponse{})
}

func signInReport(_ cliapp.OperationContext, answer *supportv1.StartSignInResponse) cliapp.MutationReport {
	result := []string{"Open this page in a browser on this computer and sign in:", answer.GetSignInUrl()}
	if answer.GetCode() != "" {
		result = []string{"On any device, open this page and sign in:", answer.GetSignInUrl(), "Then type this code: " + answer.GetCode()}
	}
	return cliapp.MutationReport{Result: result, NextCommand: []string{account + " sign-in-state " + answer.GetAttemptId() + " --wait"}}
}

func signInState(ctx cliapp.OperationContext) (*supportv1.GetSignInResponse, error) {
	request := &supportv1.GetSignInRequest{Target: "local", AttemptId: ctx.Positional("attempt")}
	for {
		answer, err := ask(ctx, signInStateProc, request, &supportv1.GetSignInResponse{})
		if err != nil || !ctx.BoolFlag("wait") || answer.GetState() != supportv1.SignInState_SIGN_IN_STATE_WAITING {
			return answer, err
		}
		time.Sleep(followEvery)
	}
}

func signInStateReport(_ cliapp.OperationContext, answer *supportv1.GetSignInResponse) cliapp.ListReport {
	said := map[supportv1.SignInState]string{
		supportv1.SignInState_SIGN_IN_STATE_WAITING: "Waiting for you to sign in.",
		supportv1.SignInState_SIGN_IN_STATE_DONE:    "Signed in.",
		supportv1.SignInState_SIGN_IN_STATE_REFUSED: "Sign-in did not finish. Start again.",
		supportv1.SignInState_SIGN_IN_STATE_EXPIRED: "That sign-in has run out. Start again.",
	}[answer.GetState()]
	return cliapp.ListReport{Summary: []string{said}}
}

func signOut(ctx cliapp.OperationContext) (*supportv1.GetAccountResponse, error) {
	return ask(ctx, signOutProcedure, &supportv1.SignOutRequest{Target: "local"}, &supportv1.GetAccountResponse{})
}

func signOutReport(_ cliapp.OperationContext, answer *supportv1.GetAccountResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: standing(answer)}
}
