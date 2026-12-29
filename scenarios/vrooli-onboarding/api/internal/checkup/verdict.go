package checkup

import (
	"cmp"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

// Assessment keeps apart what stops this computer from being set up, and
// what is merely less than it could be. A blocker is something required that is
// missing. A degraded gap is something optional: it is told, and stops nothing.
type Assessment struct {
	Blockers []readinessdomain.CompletionBlocker
	Degraded []readinessdomain.CompletionBlocker
}

const (
	giveKeyRemediation   = "Give this key on the Keys page. It is kept in the key store of this computer."
	applyHostRemediation = "Run `vrooli setup --sudo-mode=ask` on this computer. It asks for the password of the computer when that is needed."
	recoveryRemediation  = "Provide the missing required credential, then export a fresh recovery bundle."
)

// Assess decides what stops the flow from reporting completion.
//
// It reads the readiness verdict the operator sees, so the answer cannot differ
// from what a person sees. undone is what the change that just ran left open.
func Assess(readiness readinessdomain.Response, undone ...readinessdomain.CompletionBlocker) Assessment {
	// Readiness may contribute blockers from diagnostics that do not have a
	// credential or host row of their own, such as an unresolved required
	// consumer binding. Preserve those blockers while deriving the normal
	// credential/host/recovery verdicts from the same response.
	assessment := Assessment{
		Blockers: slices.Concat(readiness.Blockers, undone),
		Degraded: []readinessdomain.CompletionBlocker{},
	}
	requiredPersonalKeys := make(map[string]bool)
	credentialStatusPending := false
	for _, credential := range readiness.Credentials {
		if credential.Required && keystore.FromPerson(credential) {
			requiredPersonalKeys[strings.TrimSpace(credential.LogicalID)+":"+strings.TrimSpace(credential.Field)] = true
		}
		// A derived or generated value is written by its declaring component.
		// The operator cannot supply it, so its absence is never a reason to
		// withhold completion from them.
		if credential.Status == "deferred" {
			// Optional credentials remain visible in the inventory, but their
			// provider is deliberately not contacted during the required-first
			// readiness pass. They must not become degraded work merely because
			// they were intentionally deferred.
			continue
		}
		if credential.Status == "pending" {
			// Only a required value that is still unknown can hold things up.
			credentialStatusPending = credentialStatusPending || credential.Required
			continue
		}
		if credential.Status == "configured" && keystore.NeedsUse(credential) && credential.EvidenceStatus != "verified" {
			blocker := readinessdomain.CompletionBlocker{
				Kind:        "credential",
				Name:        credential.LogicalID + ":" + credential.Field + ":verification",
				Reason:      "the credential is stored but its owning provider has not supplied the evidence required for readiness",
				Remediation: "verify this credential through its owning provider, then retry readiness",
			}
			if credential.Required {
				assessment.Blockers = append(assessment.Blockers, blocker)
			} else {
				assessment.Degraded = append(assessment.Degraded, blocker)
			}
			continue
		}
		if credential.Status == "configured" || !keystore.FromPerson(credential) {
			continue
		}
		blocker := readinessdomain.CompletionBlocker{
			Kind:        "credential",
			Name:        credential.LogicalID + ":" + credential.Field,
			Reason:      credentialGapReason(credential),
			Remediation: credentialGapRemediation(credential),
		}
		if credential.Required {
			assessment.Blockers = append(assessment.Blockers, blocker)
			continue
		}
		assessment.Degraded = append(assessment.Degraded, blocker)
	}
	if credentialStatusPending {
		assessment.Blockers = append(assessment.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "readiness",
			Name:        "credential-status",
			Reason:      "one or more required keys are still being checked",
			Remediation: "retry readiness before applying the selection",
			NotKnown:    true,
		})
	}
	for _, host := range readiness.Hosts {
		if host.Kind == resourceKind && host.Status == "degraded" {
			assessment.Degraded = append(assessment.Degraded, readinessdomain.CompletionBlocker{
				Kind: resourceKind, Name: host.Name, Reason: host.Detail, Remediation: host.Remediation,
			})
			continue
		}
		unresolved, notKnown := hostUnresolved(host.Status)
		// An optional item nobody could check keeps its row and holds up nothing.
		if !unresolved || (notKnown && !host.Required) {
			continue
		}
		blocker := readinessdomain.CompletionBlocker{
			Kind:        "host",
			Name:        host.Name,
			Reason:      cmp.Or(host.Detail, host.Kind+" is "+host.Status+" on this host"),
			Remediation: cmp.Or(host.Remediation, applyHostRemediation),
			NotKnown:    notKnown,
		}
		if notKnown {
			blocker.Kind = "readiness"
			blocker.Reason = cmp.Or(host.Detail, host.Kind+" status is not known")
		}
		if host.Kind == resourceKind {
			blocker.Kind = resourceKind
		}
		if host.Required {
			assessment.Blockers = append(assessment.Blockers, blocker)
			continue
		}
		assessment.Degraded = append(assessment.Degraded, blocker)
	}
	// The doctor covers the whole computer. Keep its full diagnosis in
	// Recovery. Only personal keys required by this selection are setup
	// tasks. The owning component creates its own derived and generated keys.
	for _, address := range readiness.Recovery.RequiredAbsent {
		if !requiredPersonalKeys[strings.TrimSpace(address)] {
			continue
		}
		assessment.Blockers = append(assessment.Blockers, readinessdomain.CompletionBlocker{
			Kind:        "recovery",
			Name:        address,
			Reason:      "a required credential is declared and absent, so recovery cannot cover it",
			Remediation: recoveryRemediation,
		})
	}
	sortBlockers(assessment.Blockers)
	sortBlockers(assessment.Degraded)
	// An answer that was assessed before already lists what is derived here again.
	assessment.Blockers = slices.Compact(assessment.Blockers)
	return assessment
}

// hostUnresolved reads one host row: does it still need something, and if so,
// is that because no check reached a verdict?
func hostUnresolved(status string) (unresolved, notKnown bool) {
	switch status {
	case "missing", "unsupported", "locked":
		return true, false
	case "pending", "unresponsive", "unknown", hostcheck.NotKnown:
		return true, true
	default:
		return false, false
	}
}

// verdict is the only place that may say "ready". It says so when
// every required check ran and passed; an unfinished one is "not_known", never
// a pass.
func verdict(readiness readinessdomain.Response, assessment Assessment) string {
	if len(assessment.Blockers) > 0 {
		for _, blocker := range assessment.Blockers {
			if !blocker.NotKnown {
				return "missing"
			}
		}
		return hostcheck.NotKnown
	}
	if len(assessment.Degraded) > 0 {
		return "degraded"
	}
	for _, host := range readiness.Hosts {
		if host.Status == "degraded" {
			return "degraded"
		}
	}
	if keystore.HasAny(readiness.Credentials, readiness.Recovery.Uncovered) || (len(readiness.Credentials) > 0 && len(readiness.Recovery.RootCopyIssues) > 0) {
		return "degraded"
	}
	return "ready"
}

// credentialGapReason names the store's own condition when the store is the
// problem. "The backend could not answer" was shown for every address when no
// credential store existed at all, sending operators to retry a check that
// could never pass instead of to the one action that creates the store.
func credentialGapReason(credential readinessdomain.Credential) string {
	if credential.Status == "unsupported" {
		switch strings.TrimSpace(credential.ProviderState) {
		case "absent":
			return "no credential store exists on this machine yet, so no credential can be stored or read"
		case "unavailable":
			if detail := strings.TrimSpace(credential.ProviderDetail); detail != "" {
				return "the credential store is unavailable: " + detail
			}
			return "the credential store is unavailable"
		}
		if detail := strings.TrimSpace(credential.Detail); detail != "" {
			return detail
		}
		return "the credential backend could not answer for this address"
	}
	return "the credential is declared and not configured"
}

func credentialGapRemediation(credential readinessdomain.Credential) string {
	switch credential.Status {
	case "unsupported":
		if strings.TrimSpace(credential.ProviderState) == "absent" {
			return "Create the credential store: answer \"Protect the encrypted credential store\" in this machine's configuration, or run `vrooli credentials store init` on it."
		}
		return "Retry credential verification; if the condition persists, run `vrooli credentials doctor` and resolve the reported provider condition."
	case keystore.Pending:
		return "Retry readiness after the credential authority finishes checking this address."
	default:
		return giveKeyRemediation
	}
}

func sortBlockers(items []readinessdomain.CompletionBlocker) {
	slices.SortFunc(items, func(a, b readinessdomain.CompletionBlocker) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name), strings.Compare(a.Reason, b.Reason), strings.Compare(a.Remediation, b.Remediation))
	})
}
