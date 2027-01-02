package access

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) auditCall(_ cliapp.OperationContext) (*accessv1.AuditAccessResponse, error) {
	resp, err := h.access.AuditAccess(context.Background(), connect.NewRequest(&accessv1.AuditAccessRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("audit access", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no access audit")
	}
	return resp.Msg, nil
}

func (h *handlers) auditReport(_ cliapp.OperationContext, msg *accessv1.AuditAccessResponse) cliapp.ListReport {
	return auditReport(msg)
}

func auditReport(msg *accessv1.AuditAccessResponse) cliapp.ListReport {
	summary := []string{fmt.Sprintf("Published addresses: %d open to everyone, %d open to some, %d not known, %d ask for the sign-in.",
		msg.OpenCount, msg.OpenToSomeCount, msg.NotKnownCount, msg.AsksCount)}
	if msg.WouldOpenCount > 0 {
		summary = append(summary, fmt.Sprintf("Switched off, and open if switched on: %d.", msg.WouldOpenCount))
	}
	results := make([]string, 0, len(msg.Findings))
	for _, f := range msg.Findings {
		results = append(results, formatFinding(f)...)
	}
	if len(results) == 0 {
		results = []string{"(no addresses)"}
	}
	return cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Addresses",
		Results:        results,
		RetrievalHints: []string{
			"`access repair --dry-run` — what would be done about the open ones",
			"`access audit --json` — every request made from outside, and the applications by ID",
			"`access status` — where /public is open on purpose",
		},
	}
}

func formatFinding(f *accessv1.AddressFinding) []string {
	where := f.GetHostname()
	if !f.GetPublished() {
		where += " (switched off)"
	}
	if !f.GetInManifest() {
		where += " (on the tunnel without a route)"
	}
	lines := []string{fmt.Sprintf("%s — %s. %s", where, stateWords(f), f.GetDetail())}
	add := func(format string, args ...any) { lines = append(lines, "    "+fmt.Sprintf(format, args...)) }
	application := func(what string, app *accessv1.AccessApplication) {
		add("%s: %q (%s, id %s)", what, app.GetName(), app.GetAddress(), app.GetId())
		for _, p := range app.GetPolicies() {
			add("  - %s", p)
		}
	}
	if app := f.GetSetup().GetApplication(); app != nil {
		application("Covered by the Access application", app)
	} else {
		add("Covered by no Access application")
	}
	for _, p := range f.GetSetup().GetOpenPaths() {
		application(fmt.Sprintf("%s is open: it %s", p.GetPath(), p.GetReason()), p.GetApplication())
	}
	if out := f.GetOutside(); out != nil {
		if missing := out.GetProof().GetMissing(); missing != "" {
			add("Not asked as a stranger: %s", missing)
		} else {
			add("Asked as a stranger at %s, the address the resolver %s gave (warp %s, gateway %s)",
				out.GetProof().GetAddress(), out.GetProof().GetResolver(), out.GetProof().GetWarp(), out.GetProof().GetGateway())
		}
		for _, c := range out.GetChecks() {
			add("  %s — %s%s", c.GetPath(), c.GetDetail(), ray(c))
		}
	}
	if c := f.GetClosure(); c != nil {
		add("Taken off the tunnel: %s %s", c.GetReason(), c.GetComesBack())
	}
	if d := f.GetDeclaredPublic(); d != nil {
		add("Declared open to everyone: %s", d.GetReason())
	}
	if f.GetPublicPath().GetState() == accessv1.SignInState_SIGN_IN_STATE_ASKS {
		add("/public should be open and asks for the sign-in")
	}
	if p := f.GetPublicPath(); p.GetState() == accessv1.SignInState_SIGN_IN_STATE_NOT_KNOWN && p.GetDetail() != "" {
		add("/public %s", p.GetDetail())
	}
	return lines
}

func ray(c *accessv1.OutsideCheck) string {
	if c.GetRay() == "" {
		return ""
	}
	return " [cf-ray " + c.GetRay() + "]"
}

func stateWords(f *accessv1.AddressFinding) string {
	switch f.GetState() {
	case accessv1.SignInState_SIGN_IN_STATE_ASKS:
		if !f.GetPublished() {
			return "Would ask for sign-in"
		}
		return "Asks for sign-in"
	case accessv1.SignInState_SIGN_IN_STATE_OPEN:
		if !f.GetPublished() {
			return "Would be open to everyone"
		}
		return "Open to everyone"
	case accessv1.SignInState_SIGN_IN_STATE_OPEN_TO_SOME:
		if f.GetOutside().GetState() == accessv1.SignInState_SIGN_IN_STATE_OPEN {
			return "Open from this network"
		}
		return "Open to some"
	default:
		return "Not known"
	}
}
