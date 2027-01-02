package hostcheck

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func hostNames(items []Item) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	sort.Strings(names)
	return names
}

func resolvedNames(resolution hostreq.Resolution) (tools, safeguards []string) {
	for _, requirement := range resolution.Tools {
		tools = append(tools, requirement.Name)
	}
	for _, requirement := range resolution.Safeguards {
		safeguards = append(safeguards, requirement.Name)
	}
	sort.Strings(tools)
	sort.Strings(safeguards)
	return tools, safeguards
}

func requireSameNames(t *testing.T, label string, got, want []string) {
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

// [REQ:ONB-HOST-SCOPE-PARITY]
// Two implementations of host-requirement resolution stay by decision: hostreq
// needs a repository layout, and onboarding must also serve a flat bundle
// catalog. This test is what makes the duplication safe. It converts a silent
// fork into a tested equivalence, so a change to either side that drops or adds
// a host item fails here instead of quietly showing the operator a consent
// screen for a fraction of the host changes setup performs.
func TestOnboardingHostDerivationMatchesHostreq(t *testing.T) {
	root, storageRoot := testutil.ProjectScope(t)
	home := t.TempDir()

	state, err := installation.LoadSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	models, err := installation.AppsFor(root, state)
	if err != nil {
		t.Fatal(err)
	}
	closure, err := installation.ClosureOf(root, models, state)
	if err != nil {
		t.Fatal(err)
	}
	derived, err := For(root, state, closure)
	if err != nil {
		t.Fatal(err)
	}

	resolution, err := hostreq.Resolve(root, home, hostreq.ResolveOptions{
		When:      "setup",
		Resources: "none",
		Scenarios: "alpha",
		Platform:  "linux",
	})
	if err != nil {
		t.Fatal(err)
	}

	tools, safeguards := resolvedNames(resolution)
	requireSameNames(t, "tool names", hostNames(derived.Tools), tools)
	requireSameNames(t, "safeguard names", hostNames(derived.Safeguards), safeguards)
	// Guard against a vacuous pass: the project-declared items must actually be
	// in the compared sets.
	requireSameNames(t, "tool names", hostNames(derived.Tools), []string{"jq", "tmux"})
	requireSameNames(t, "safeguard names", hostNames(derived.Safeguards), []string{"workspace_sandbox_userns"})
	_ = storageRoot
}

// The negative half of the same equivalence: a bundle inherits no project-scope
// host item, and hostreq says the same thing through ExcludeRoot.
func TestBundleHostDerivationMatchesHostreqExcludeRoot(t *testing.T) {
	root, _ := testutil.ProjectScope(t)
	home := t.TempDir()

	resolution, err := hostreq.Resolve(root, home, hostreq.ResolveOptions{
		ExcludeRoot: true,
		When:        "setup",
		Resources:   "none",
		Scenarios:   "alpha",
		Platform:    "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	tools, safeguards := resolvedNames(resolution)
	requireSameNames(t, "excluded-root tool names", tools, []string{"tmux"})
	if len(safeguards) != 0 {
		t.Fatalf("excluded-root safeguards = %v, want none", safeguards)
	}
}

// [REQ:ONB-HOST-PROBE-TRUTH]
// A user-scoped safeguard declares its verification path as $USER_HOME/...,
// which is one declaration for every account and platform. Reading it
// literally reported every such safeguard as unapplied. That is a false
// negative on a required item, and a completion gate built on it would block a
// host that is in fact correctly configured.
func TestSafeguardVerificationPathExpandsPortableTokens(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	applied := filepath.Join(home, ".config", "systemd", "user", "probe.service")
	testutil.Write(t, applied, "[Unit]\n")

	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "probe_applied", "safeguard.json"),
		`{"name":"probe_applied","description":"Applied","verificationCheck":{"files":["$USER_HOME/.config/systemd/user/probe.service"]}}`)
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "probe_absent", "safeguard.json"),
		`{"name":"probe_absent","description":"Absent","verificationCheck":{"files":["$USER_HOME/.config/systemd/user/never.service"]}}`)

	appliedItem := Item{Requirement: Requirement{Name: "probe_applied", Required: true}, Status: "required"}
	if got := InspectSafeguard(root, appliedItem).Status; got != "ready" {
		t.Fatalf("applied safeguard status = %q, want ready", got)
	}
	absentItem := Item{Requirement: Requirement{Name: "probe_absent", Required: true}, Status: "required"}
	if got := InspectSafeguard(root, absentItem).Status; got != "missing" {
		t.Fatalf("absent safeguard status = %q, want missing", got)
	}
}

// [REQ:ONB-HOST-PROBE-TRUTH]
// A handler-owned safeguard has no file to stat, but that never made it
// uncheckable: the control plane owns a read-only inspection half that is
// separate from Apply by interface. This asserts onboarding asks it rather than
// short-circuiting to "state is reported during apply", which told the operator
// a safeguard was unknowable while the answer was one unprivileged call away.
func TestHandlerOwnedSafeguardIsCheckedThroughTheControlPlane(t *testing.T) {
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "handler_owned", "safeguard.json"),
		`{"name":"handler_owned","description":"Handler owned","handler":"internal/safeguards/handler-owned","privilege":"elevated"}`)
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "no_probe", "safeguard.json"),
		`{"name":"no_probe","description":"Neither probe nor handler"}`)

	// This fixture is declared under the test root but is not a member of the
	// control plane's safeguard catalog, so no unprivileged read can reach it.
	// That still may not be reported as a host fault, and it may not be
	// reported with the old canned excuse either: the operator is entitled to
	// know that the check did not run and why.
	handlerItem := Item{Requirement: Requirement{Name: "handler_owned", Required: true}, Status: "required"}
	got := InspectSafeguard(root, handlerItem)
	if got.Status != NotKnown {
		t.Fatalf("uncatalogued safeguard status = %q, want %s", got.Status, NotKnown)
	}
	if !strings.Contains(got.Detail, "could not run") || !strings.Contains(got.Detail, "handler_owned") {
		t.Fatalf("a skipped check must say what failed, got %q", got.Detail)
	}

	unverifiable := Item{Requirement: Requirement{Name: "no_probe", Required: true}, Status: "required"}
	if status := InspectSafeguard(root, unverifiable).Status; status != "unsupported" {
		t.Fatalf("safeguard with neither probe nor handler status = %q, want unsupported", status)
	}
}

// [REQ:ONB-HOST-PROBE-TRUTH]
// A safeguard with both a handler and verification files is judged by its
// handler. Statting the files first reported every Linux-only systemd path as
// "missing" on macOS, so safeguards whose manifests declare macOS not
// applicable blocked every Mac's readiness.
func TestHandlerOwnedSafeguardWithVerificationFilesAsksTheHandler(t *testing.T) {
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "linux_only", "safeguard.json"),
		`{"name":"linux_only","description":"Handler plus Linux file","handler":"internal/safeguards/linux-only","verificationCheck":{"files":["/nonexistent/systemd/user/linux-only.service"]}}`)

	item := Item{Requirement: Requirement{Name: "linux_only", Required: true}, Status: "required"}
	got := InspectSafeguard(root, item)
	if got.Status == "missing" {
		t.Fatalf("status = missing from a file stat; the handler must decide (detail %q)", got.Detail)
	}
	if !strings.Contains(got.Detail, "could not run") {
		t.Fatalf("detail = %q, want the handler's own outcome", got.Detail)
	}
}

// [REQ:ONB-HOST-PROBE-TRUTH]
// Every handler-owned safeguard in the real catalog must reach a verdict from
// an unprivileged read. "not_known" is reserved for a check that could not run;
// if one appears here it means onboarding is again reporting a knowable host as
// unknowable, which is the exact defect this path was built to remove.
func TestCatalogHandlerOwnedSafeguardsReachAVerdict(t *testing.T) {
	root := testutil.Checkout()
	decided := map[string]bool{"ready": true, "missing": true, "degraded": true, "unsupported": true}

	for _, name := range []string{"tpm_credential_access", "remote_desktop_access"} {
		item := Item{Requirement: Requirement{Name: name, Required: true}, Status: "required"}
		got := InspectSafeguard(root, item)
		if !decided[got.Status] {
			t.Fatalf("%s: status = %q, want a decided verdict; detail = %q", name, got.Status, got.Detail)
		}
		if strings.TrimSpace(got.Detail) == "" {
			t.Fatalf("%s: a decided verdict must carry the handler's reason, got an empty detail", name)
		}
	}
}
