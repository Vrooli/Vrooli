package checkup

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
)

func credential(owner, id, field string, required bool, status string) readinessdomain.Credential {
	return readinessdomain.Credential{Resource: owner, LogicalID: id, Field: field, Required: required, Status: status}
}

func host(name, kind, status string, required bool) readinessdomain.Host {
	return readinessdomain.Host{Item: readinessdomain.Item{Name: name, Status: status}, Kind: kind, Required: required}
}

func blockerNames(items []readinessdomain.CompletionBlocker) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Kind+"/"+item.Name)
	}
	return names
}

// [REQ:ONB-COMPLETE-REQUIRES-READY]
func TestAssessCompletionSeparatesRequiredFromOptional(t *testing.T) {
	readiness := readinessdomain.Response{
		Credentials: []readinessdomain.Credential{
			credential("calendar", "vrooli/calendar", "jwt-secret", true, "unconfigured"),
			credential("project", "vrooli/remote-desktop", "username", false, "unconfigured"),
			credential("openai", "vrooli/openai", "api-key", true, "configured"),
		},
		Hosts: []readinessdomain.Host{
			host("workspace_sandbox_userns", "safeguard", "missing", true),
			host("docker", "tool", "missing", false),
			host("tmux", "tool", "ready", true),
			host("clock", "safeguard", "deferred", false),
		},
		Recovery: readinessdomain.Recovery{RequiredAbsent: []string{"vrooli/calendar:jwt-secret"}},
	}
	assessment := Assess(readiness)
	wantBlockers := []string{"credential/vrooli/calendar:jwt-secret", "host/workspace_sandbox_userns", "recovery/vrooli/calendar:jwt-secret"}
	requireStrings(t, "blockers", blockerNames(assessment.Blockers), wantBlockers)
	wantDegraded := []string{"credential/vrooli/remote-desktop:username", "host/docker"}
	requireStrings(t, "degraded", blockerNames(assessment.Degraded), wantDegraded)
	for _, blocker := range append(append([]readinessdomain.CompletionBlocker(nil), assessment.Blockers...), assessment.Degraded...) {
		if blocker.Remediation == "" {
			t.Fatalf("blocker %s carries no remediation", blocker.Name)
		}
	}
}

func TestAssessCompletionDoesNotTellOperatorToProvisionAnUnavailableProvider(t *testing.T) {
	assessment := Assess(readinessdomain.Response{Credentials: []readinessdomain.Credential{
		credential("provider", "vrooli/provider", "token", true, "unsupported"),
	}})
	if len(assessment.Blockers) != 1 {
		t.Fatalf("blockers = %+v, want one provider blocker", assessment.Blockers)
	}
	remediation := assessment.Blockers[0].Remediation
	if !strings.Contains(remediation, "Retry credential verification") || strings.Contains(remediation, "Provide this credential") {
		t.Fatalf("unsupported provider remediation = %q, want retry/diagnose guidance", remediation)
	}
}

func TestAssessCompletionDoesNotBlockOnUnrelatedGlobalRecoveryGaps(t *testing.T) {
	readiness := readinessdomain.Response{
		Credentials: []readinessdomain.Credential{
			credential("alpha", "vrooli/alpha", "token", true, "configured"),
		},
		Recovery: readinessdomain.Recovery{RequiredAbsent: []string{
			"vrooli/unselected-release:signing-key",
			"vrooli/alpha:token",
		}},
	}
	assessment := Assess(readiness)
	if got := blockerNames(assessment.Blockers); len(got) != 1 || got[0] != "recovery/vrooli/alpha:token" {
		t.Fatalf("recovery blockers = %v, want only the contextual gap", got)
	}
}

// A derived credential is provided by its owning component after its source is
// available, so it is neither a blocker nor a degraded gap.
func TestAssessCompletionIgnoresDerivedCredentials(t *testing.T) {
	readiness := readinessdomain.Response{Credentials: []readinessdomain.Credential{
		{LogicalID: "vrooli/derived", Field: "token", Required: true, Status: "unconfigured", Provisioning: "derived"},
	}}
	assessment := Assess(readiness)
	if len(assessment.Blockers) != 0 || len(assessment.Degraded) != 0 {
		t.Fatalf("derived credential produced %v / %v", assessment.Blockers, assessment.Degraded)
	}
}

func TestAssessCompletionIgnoresDeferredOptionalCredentials(t *testing.T) {
	readiness := readinessdomain.Response{Credentials: []readinessdomain.Credential{
		{LogicalID: "vrooli/optional", Field: "token", Required: false, Status: "deferred"},
	}}
	assessment := Assess(readiness)
	if len(assessment.Blockers) != 0 || len(assessment.Degraded) != 0 {
		t.Fatalf("deferred optional credential produced %v / %v", assessment.Blockers, assessment.Degraded)
	}
}

func TestAssessCompletionIgnoresNotApplicableHostRequirements(t *testing.T) {
	assessment := Assess(readinessdomain.Response{Hosts: []readinessdomain.Host{
		host("graphical_session", "safeguard", "not_applicable", true),
	}})
	if len(assessment.Blockers) != 0 || len(assessment.Degraded) != 0 {
		t.Fatalf("not-applicable host blocked completion: %+v / %+v", assessment.Blockers, assessment.Degraded)
	}
}

func TestAssessCompletionRequiresExercisedEvidenceWhenPolicyRequiresIt(t *testing.T) {
	readiness := readinessdomain.Response{Credentials: []readinessdomain.Credential{{
		LogicalID: "vrooli/payments", Field: "api-key", Required: true, Status: "configured",
		EvidenceStatus: keystore.Unverified, EvidencePolicy: "release-required",
	}}}
	assessment := Assess(readiness)
	if len(assessment.Blockers) != 1 || assessment.Blockers[0].Name != "vrooli/payments:api-key:verification" {
		t.Fatalf("verification blockers = %+v", assessment.Blockers)
	}
}

func TestAssessCompletionKeepsAdvisoryEvidenceNonBlocking(t *testing.T) {
	readiness := readinessdomain.Response{Credentials: []readinessdomain.Credential{{
		LogicalID: "vrooli/telemetry", Field: "token", Required: false, Status: "configured",
		EvidenceStatus: keystore.Unverified, EvidencePolicy: "advisory",
	}}}
	assessment := Assess(readiness)
	if len(assessment.Blockers) != 0 || len(assessment.Degraded) != 0 {
		t.Fatalf("advisory evidence produced completion findings: %+v / %+v", assessment.Blockers, assessment.Degraded)
	}
}

func requireStrings(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
}

// Readiness is assessed once for the screen and again at the end of a run.
func TestAssessingTwiceNamesEachBlockerOnce(t *testing.T) {
	readiness := readinessdomain.Response{Hosts: []readinessdomain.Host{host("disk", "safeguard", "missing", true), host("disk", "tool", "missing", true)}}
	readiness.Blockers = Assess(readiness).Blockers
	if again := Assess(readiness).Blockers; len(again) != 2 {
		t.Errorf("blockers = %+v, want the two different ones once", again)
	}
}

func answerProbes(t *testing.T) {
	t.Helper()
	testutil.Swap(t, &keystore.DoctorCommand, testutil.HealthyKeys)
	testutil.Swap(t, &ReleaseStatusCommand, testutil.SignedReleases)
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return nil })
	keystore.ForgetStoreCheck()
}

// A run has a process of its own, so nothing was checked there before. Its first
// answer about the credential store is always "being checked". Setup waits for
// the real answer instead of ending as incomplete.
func TestSetupWaitsForAChecksAnswer(t *testing.T) {
	previous := keystore.StoreAnswers
	t.Cleanup(func() { keystore.StoreAnswers = previous; keystore.ForgetStoreCheck() })
	for state, says := range map[string]error{"open": nil, "locked": credentialauthority.ErrProviderUnavailable} {
		root := t.TempDir()
		t.Setenv("VROOLI_ROOT", root)
		t.Setenv("VROOLI_STORAGE_ROOT", "")
		t.Setenv("BUNDLE_ROOT", "")
		t.Setenv("HOME", t.TempDir())
		answerProbes(t)
		testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0"}`)
		testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha"}}`)
		testutil.Installed(t, root)
		keystore.StoreAnswers = func() error {
			time.Sleep(200 * time.Millisecond)
			return says
		}
		keystore.ForgetStoreCheck()
		if first := keystore.CheckStore(context.Background()); first.Status != "pending" {
			t.Fatalf("first answer = %q, want pending", first.Status)
		}
		readiness, err := Settled(context.Background(), "local")
		if err != nil {
			t.Fatal(err)
		}
		if stillChecking(readiness) {
			t.Fatalf("%s: setup did not wait: %+v", state, readiness.Hosts)
		}
		blocked := slices.ContainsFunc(Assess(readiness).Blockers, func(blocker readinessdomain.CompletionBlocker) bool { return blocker.Name == "credential_store" })
		if blocked != (says != nil) {
			t.Errorf("%s: blocked = %v", state, blocked)
		}
	}
}

// What a change left undone stops this computer from being called ready.
func TestWhatAChangeLeftUndoneIsABlocker(t *testing.T) {
	assessment := Assess(readinessdomain.Response{}, readinessdomain.CompletionBlocker{Kind: "apply", Name: "app:alpha"})
	requireStrings(t, "blockers", blockerNames(assessment.Blockers), []string{"apply/app:alpha"})
}

// [REQ:ONB-COMPLETE-REQUIRES-READY]
func TestRecoveryGapsRespectWhoProvidesTheKey(t *testing.T) {
	readiness := readinessdomain.Response{
		Credentials: []readinessdomain.Credential{
			{LogicalID: "v/db", Field: "password", Required: true, Status: "unconfigured", Provisioning: "generated"},
			{LogicalID: "v/app", Field: "copy", Required: true, Status: "unconfigured", Provisioning: "derived"},
			{LogicalID: "v/app", Field: "optional", Required: false, Status: "deferred"},
		},
		Recovery: readinessdomain.Recovery{RequiredAbsent: []string{"v/db:password", "v/app:copy", "v/app:optional", "v/elsewhere:key"}},
	}
	assessment := Assess(readiness)
	if len(assessment.Blockers) != 0 || verdict(readiness, assessment) != "ready" || len(readiness.Recovery.RequiredAbsent) != 4 {
		t.Fatalf("global recovery information turned into operator work: %+v", assessment)
	}
	// A required personal key remains actionable even when the same global
	// diagnosis also mentions optional or component-managed keys.
	readiness.Credentials = append(readiness.Credentials, credential("app", "v/app", "token", true, "unconfigured"))
	readiness.Recovery.RequiredAbsent = append(readiness.Recovery.RequiredAbsent, "v/app:token")
	got := blockerNames(Assess(readiness).Blockers)
	requireStrings(t, "operator key", got, []string{"credential/v/app:token", "recovery/v/app:token"})
}
