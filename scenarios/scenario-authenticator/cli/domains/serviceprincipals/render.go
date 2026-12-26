package serviceprincipals

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"scenario-authenticator/cli/internal/principalsync"
)

// renderReport words what the sync would do (dry run) or did (apply). It is the
// operator's whole view of what they are granting, so it lists every audience
// registered and every scope a profile gains, by name.
func renderReport(report principalsync.Report, runErr error, applyCommand string) cliapp.MutationReport {
	plan := report.Plan
	var changes []string
	for _, a := range plan.Audiences {
		changes = append(changes, fmt.Sprintf("register audience %s for resource %s", a.Audience, a.Resource))
	}
	for _, c := range plan.Profiles {
		by := ""
		if len(c.Sources) > 0 {
			by = " (declared by " + strings.Join(c.Sources, ", ") + ")"
		}
		switch c.Kind {
		case "added":
			changes = append(changes, fmt.Sprintf("add principal %s: resource %s, scopes %s, issuers %s%s",
				c.Name, c.After.Resource, list(c.After.Scopes), list(c.After.Issuers), by))
		default:
			changes = append(changes, fmt.Sprintf("change principal %s: resource %s -> %s, scopes %s -> %s, issuers kept (%s)%s",
				c.Name, c.Before.Resource, c.After.Resource, list(c.Before.Scopes), list(c.After.Scopes), list(c.After.Issuers), by))
		}
	}
	if plan.Changed() {
		switch {
		case !report.Apply:
			changes = append(changes, "would rewrite the two settings in scenarios/scenario-authenticator/.vrooli/service.json and restart scenario-authenticator once")
		case report.Wrote && report.Restarted:
			changes = append(changes, "rewrote the two settings in scenarios/scenario-authenticator/.vrooli/service.json and restarted scenario-authenticator once")
		case report.Wrote:
			changes = append(changes, "wrote the planned settings and could not confirm activation")
		}
	} else {
		changes = append(changes, "configuration already matches the selected declarations; scenario-authenticator is not restarted")
	}
	if report.PlanDigest != "" {
		changes = append(changes, "review fingerprint: "+report.PlanDigest)
	}
	if report.Release != "" {
		changes = append(changes, "retained enrollment release "+report.Release)
	}
	if report.RecoveryFile != "" {
		changes = append(changes, "prior policy saved at "+report.RecoveryFile)
	}
	for _, p := range report.Principals {
		changes = append(changes, principalLine(p))
		changes = append(changes, credentialLine(p, report.Apply))
	}
	if len(plan.Unmanaged) > 0 {
		label := "configured but declared by no scenario, left alone: "
		if report.Scoped {
			label = "configured outside the selected scope, left alone: "
		}
		changes = append(changes, label+strings.Join(plan.Unmanaged, ", "))
	}

	out := cliapp.MutationReport{Changes: changes}
	switch {
	case runErr != nil && report.Apply:
		out.Result = []string{"Service principals were not fully synced: " + runErr.Error()}
		out.NextCommand = []string{"Run a fresh preview after resolving the reported issue."}
	case report.Apply:
		out.Result = []string{"Service principals are in line with the selected declarations."}
	case !plan.Changed() && !anyAction(report):
		out.Result = []string{"DRY RUN: nothing to do; every selected principal is configured and issued."}
	default:
		out.Result = []string{"DRY RUN: nothing was changed. This is exactly what --apply would grant and issue."}
		out.NextCommand = []string{"`" + applyCommand + "` — apply it"}
	}
	return out
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

func credentialLine(p principalsync.PrincipalState, applied bool) string {
	where := principalsync.CredentialIdentityFor(p.Name, p.Resource)
	switch {
	case applied && p.Result != "":
		return fmt.Sprintf("credential %s: %s (%s)", p.Name, p.Result, where)
	case p.Credential == principalsync.CredentialUnknown:
		return fmt.Sprintf("credential %s: cannot tell whether it is issued (%s)", p.Name, p.Detail)
	case p.Action == "rotate":
		return fmt.Sprintf("credential %s: issued; would be rotated (%s)", p.Name, where)
	case p.Action == "issue":
		return fmt.Sprintf("credential %s: missing; would be issued (%s)", p.Name, where)
	}
	return fmt.Sprintf("credential %s: issued", p.Name)
}

func principalLine(p principalsync.PrincipalState) string {
	return fmt.Sprintf("principal %s: resource %s; audience %s; scopes %s; issuer IDs %s; config %s; credential identity %s",
		p.Name, p.Resource, p.Audience, list(p.Scopes), list(p.Issuers), p.Config,
		principalsync.CredentialIdentityFor(p.Name, p.Resource))
}

func anyAction(report principalsync.Report) bool {
	for _, p := range report.Principals {
		if p.Action != "" || p.Credential == principalsync.CredentialUnknown {
			return true
		}
	}
	return false
}

func list(values []string) string { return "[" + strings.Join(values, " ") + "]" }
