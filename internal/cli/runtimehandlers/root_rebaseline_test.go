package runtimehandlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
)

// operatorPaneCgroup is a live web-console operator pane's membership
// (captured 2026-11-07); agentscope's caller tests cover the classification.
const operatorPaneCgroup = "0::/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-agents.slice/tmux-spawn-a21c3737-0e07-4132-83a7-a22e5fff677b.scope\n"

func withCaller(t *testing.T, kind cliutil.CallerKind, cgroup string) {
	t.Helper()
	oldKind, oldCgroup := callerKindFn, callerCgroupFn
	t.Cleanup(func() { callerKindFn, callerCgroupFn = oldKind, oldCgroup })
	callerKindFn = func() cliutil.CallerKind { return kind }
	callerCgroupFn = func() string { return cgroup }
}

func TestRebaselineRefusesAgentSessionsBeforeAnythingElse(t *testing.T) {
	withCaller(t, cliutil.CallerKindExternalAgent, "")
	resolved := false
	var stdout, stderr bytes.Buffer
	code := runRootRebaseline(context.Background(), []string{"runtime", "update", "rebaseline", "/candidate"}, os.Stdin, &stdout, &stderr, func() (string, error) {
		resolved = true
		return "/source", nil
	})
	if code != 1 || resolved || !strings.Contains(stderr.String(), "operator decision") || !strings.Contains(stderr.String(), "Ask the operator") {
		t.Fatalf("an agent session reached the transition: code=%d resolved=%t %q", code, resolved, stderr.String())
	}
}

func TestRebaselineNeedsAnInteractiveTerminal(t *testing.T) {
	withCaller(t, cliutil.CallerKindUnknown, operatorPaneCgroup)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	_, _ = writer.WriteString("y\n")
	_ = writer.Close()
	resolved := false
	var stdout, stderr bytes.Buffer
	code := runRootRebaseline(context.Background(), []string{"runtime", "update", "rebaseline", "/candidate"}, reader, &stdout, &stderr, func() (string, error) {
		resolved = true
		return "/source", nil
	})
	if code != 1 || resolved || stdout.Len() != 0 || !strings.Contains(stderr.String(), "interactive terminal") {
		t.Fatalf("piped confirmation was accepted: code=%d resolved=%t stdout=%q stderr=%q", code, resolved, stdout.String(), stderr.String())
	}
	stderr.Reset()
	if code := runRootRebaseline(context.Background(), []string{"runtime", "update", "rebaseline"}, reader, &stdout, &stderr, nil); code != 2 || !strings.Contains(stderr.String(), "rebaseline CANDIDATE") {
		t.Fatalf("missing candidate was not a usage error: %d %q", code, stderr.String())
	}
}

func TestRebaselineIsHandledInProcessNotByTheInstalledCoordinator(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := RunRootUpdateEffectCommand(context.Background(), []string{"runtime", "update", "rebaseline"}, &stdout, &stderr, nil)
	if !handled || code != 2 || !strings.Contains(stderr.String(), "rebaseline CANDIDATE") {
		t.Fatalf("rebaseline did not reach its own handler: %t %d %q", handled, code, stderr.String())
	}
}

func TestRebaselineSourceIsPinnedToTheCheckoutItRunsFrom(t *testing.T) {
	checkout, other := t.TempDir(), t.TempDir()
	old := repoRootFromWorkingDirectory
	t.Cleanup(func() { repoRootFromWorkingDirectory = old })
	repoRootFromWorkingDirectory = func() (string, error) { return checkout, nil }
	candidate := checkout + "/.vrooli/build/vrooli"
	if got, err := pinnedRebaselineSource(func() (string, error) { return checkout, nil }, candidate); err != nil || got != canonicalPath(checkout) {
		t.Fatalf("matching checkout = %q, %v", got, err)
	}
	if _, err := pinnedRebaselineSource(func() (string, error) { return other, nil }, candidate); err == nil || !strings.Contains(err.Error(), "override") {
		t.Fatalf("a disagreeing source root override was accepted: %v", err)
	}
	if _, err := pinnedRebaselineSource(func() (string, error) { return checkout, nil }, other+"/vrooli"); err == nil || !strings.Contains(err.Error(), "not built in the checkout") {
		t.Fatalf("a candidate from another checkout was accepted: %v", err)
	}
}

func TestRetainedRecoveryUsesProgressBoundSourceAfterCheckoutLoss(t *testing.T) {
	home := t.TempDir()
	manifest := strings.Repeat("a", 64)
	retained, err := cliinstall.RebaselineBundlePath(home, manifest)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".vrooli", "state", "root-rebaseline", "progress.json")
	source := filepath.Join(t.TempDir(), "removed-checkout")
	p := rebaselineprogress.Progress{Version: 1, Candidate: strings.Repeat("b", 64), Watchdog: strings.Repeat("c", 64), Bundle: manifest, SourceRoot: source}
	if err := rebaselineprogress.Write(path, p); err != nil {
		t.Fatal(err)
	}
	got, recovery, err := retainedRebaselineSource(home, filepath.Join(retained, "vrooli"))
	if err != nil || !recovery || got != source {
		t.Fatalf("retained source: %q %v %v", got, recovery, err)
	}
	if _, recovery, err := retainedRebaselineSource(home, filepath.Join(t.TempDir(), "vrooli")); err != nil || recovery {
		t.Fatalf("unbound candidate accepted: %v %v", recovery, err)
	}
	p.Complete = true
	if err := rebaselineprogress.Write(path, p); err != nil {
		t.Fatal(err)
	}
	if _, recovery, err := retainedRebaselineSource(home, filepath.Join(retained, "vrooli")); err != nil || recovery {
		t.Fatalf("completed record accepted as recovery: %v %v", recovery, err)
	}
}

func TestEnrollmentAndRetryRefuseAgentSessionsBeforeReachingTheWatchdog(t *testing.T) {
	withCaller(t, cliutil.CallerKindUnknown, "0::/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-agents.slice/vrooli-agent-claude-code-946a880f99ff35ffbb4a0f3e77e3b25c.scope\n")
	for _, args := range [][]string{
		{"runtime", "update", "enroll"},
		{"runtime", "update", "disable", "--json"},
		{"runtime", "update", "retry", "/candidate"},
	} {
		resolved := false
		var stdout, stderr bytes.Buffer
		handled, code := RunRootUpdateEffectCommand(context.Background(), args, &stdout, &stderr, func() (string, error) {
			resolved = true
			return "/source", nil
		})
		if !handled || code != 1 || resolved || !strings.Contains(stderr.String(), "operator decision") || !strings.Contains(stderr.String(), "vrooli-agent-claude-code") {
			t.Fatalf("%v from an agent session was not refused first: handled=%t code=%d resolved=%t %q", args, handled, code, resolved, stderr.String())
		}
	}
}

func TestSameContractPreparedBundleUsesNormalInstaller(t *testing.T) {
	home := t.TempDir()
	var out, stderr bytes.Buffer
	called := 0
	install := func(source, bin, manifest string) error {
		called++
		if source != "/bundle" || bin != filepath.Join(home, ".vrooli", "bin") || manifest != "manifest" {
			t.Fatalf("wrong bundle: %q %q %q", source, bin, manifest)
		}
		return nil
	}
	handled, code := installSameContractBundle(fmt.Errorf("qualified: %w", runtimeapp.ErrRebaselineNotRequired), true, home, "/bundle/vrooli", "manifest", &out, &stderr, install)
	if !handled || code != 0 || called != 1 || !strings.Contains(out.String(), "no rebaseline was needed") {
		t.Fatalf("route: handled=%t code=%d calls=%d output=%q", handled, code, called, out.String())
	}
	for _, err := range []error{nil, errors.New("other refusal")} {
		if handled, _ := installSameContractBundle(err, true, home, "/bundle/vrooli", "manifest", &out, &stderr, install); handled {
			t.Fatal("unrelated result routed to installer")
		}
	}
	if handled, _ := installSameContractBundle(runtimeapp.ErrRebaselineNotRequired, false, home, "/bundle/vrooli", "manifest", &out, &stderr, install); handled {
		t.Fatal("unprepared candidate routed to bundle installer")
	}
	failure := errors.New("activation refused")
	handled, code = installSameContractBundle(runtimeapp.ErrRebaselineNotRequired, true, home, "/bundle/vrooli", "manifest", &out, &stderr, func(string, string, string) error { return failure })
	if !handled || code != 1 || !strings.Contains(stderr.String(), failure.Error()) {
		t.Fatalf("activation failure hidden: handled=%t code=%d stderr=%q", handled, code, stderr.String())
	}
}

func TestSameContractInstallRechecksQueueAfterQualification(t *testing.T) {
	_, resolve := withForceSeams(t)
	root, _ := resolve()
	source := t.TempDir()
	for _, name := range cliinstall.BundleNames() {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	bundle := filepath.Join(root, "bundle")
	if err := cliinstall.PrepareBundle(source, bundle); err != nil {
		t.Fatal(err)
	}
	oldTasks, oldInstall := openTasks, installPreparedSameContractBundleFn
	t.Cleanup(func() { openTasks, installPreparedSameContractBundleFn = oldTasks, oldInstall })
	qualified := false
	openTasks = func(context.Context, string, time.Time) ([]runtimeapp.OpenTask, error) {
		if qualified {
			return []runtimeapp.OpenTask{{ID: "late", Running: true}}, nil
		}
		return nil, nil
	}
	rebaselineRootFn = func(context.Context, string, runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
		qualified = true
		return runtimeapp.RebaselineResult{}, runtimeapp.ErrRebaselineNotRequired
	}
	installPreparedSameContractBundleFn = func(_, _, _, _ string, check func() error) error {
		if check == nil {
			t.Fatal("missing final task check")
		}
		return check()
	}
	var out bytes.Buffer
	args := []string{"runtime", "update", "rebaseline", filepath.Join(bundle, "vrooli")}
	if code := runRootRebaseline(t.Context(), args, os.Stdin, &out, &out, resolve); code != 1 || !strings.Contains(out.String(), "late") {
		t.Fatalf("code %d: %s", code, out.String())
	}
}

func TestSameContractRebaselineHandlerWithPreparedImages(t *testing.T) {
	image := os.Getenv("VROOLI_SAME_CONTRACT_TEST_IMAGE")
	if image == "" {
		t.Skip("set VROOLI_SAME_CONTRACT_TEST_IMAGE to a governed root image")
	}
	home, checkout := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	withCaller(t, cliutil.CallerKindExternalAgent, "")
	old := repoRootFromWorkingDirectory
	t.Cleanup(func() { repoRootFromWorkingDirectory = old })
	repoRootFromWorkingDirectory = func() (string, error) { return checkout, nil }
	bin := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "vrooli"), root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfigureEnrollment(context.Background(), true, func(context.Context) (func(), error) { return func() {}, nil }); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(checkout, "bundle")
	if err := cliinstall.PrepareBundle(filepath.Dir(image), bundle); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	var out, stderr bytes.Buffer
	run := func() int {
		return runRootRebaseline(context.Background(), []string{"runtime", "update", "rebaseline", filepath.Join(bundle, "vrooli")}, input, &out, &stderr, func() (string, error) { return checkout, nil })
	}
	// The temporary checkout has no service manifest. Refuse before publishing
	// companions, including when the CLI already serves this exact build.
	if code := run(); code == 0 || !strings.Contains(stderr.String(), "project service manifest") {
		t.Fatalf("missing API settings: code=%d %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(bin, "vrooli-api")); !os.IsNotExist(err) {
		t.Fatalf("publication before API qualification: %v", err)
	}
	previousAPI := apiOf
	t.Cleanup(func() { apiOf = previousAPI })
	api := &rehearsal{}
	apiOf = func(string, string) (ownAPI, error) { return rehearsedAPI{api}, nil }
	out.Reset()
	stderr.Reset()
	code := run()
	if strings.Join(api.did, ",") != "start the API,ask the API" {
		t.Fatalf("missing installed API checks: %v %s", api.did, stderr.String())
	}
	if code != 0 || !strings.Contains(out.String(), "no rebaseline was needed") {
		t.Fatalf("same-contract handler: code=%d stdout=%s stderr=%s", code, &out, &stderr)
	}
	for _, name := range []string{"vrooli-api", "vrooli-agent-launcher", "vrooli-policy-runner", "vrooli-gocacheprog"} {
		if _, err := os.Stat(filepath.Join(bin, name)); err != nil {
			t.Fatalf("missing companion %s: %v", name, err)
		}
	}
}

func TestPreparedRuntimeSnapshotHandlerBindsCheckout(t *testing.T) {
	checkout, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	source := filepath.Join(checkout, "cmd", "vrooli", "main.go")
	if err := os.MkdirAll(filepath.Dir(source), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp, err := buildinfo.ComputeSourceFingerprintForPaths(checkout, buildinfo.FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(home, ".vrooli", "state", "root-rebaseline", "snapshots", "rebaseline-bundle.fixture")
	if err := os.MkdirAll(snapshot, 0o700); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(snapshot, "vrooli")
	marker := filepath.Join(snapshot, "executed")
	script := fmt.Sprintf("#!/bin/sh\ntouch %q\n", marker)
	if err := os.WriteFile(candidate, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "SHA256SUMS"), []byte("invalid manifest"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := repoRootFromWorkingDirectory
	t.Cleanup(func() { repoRootFromWorkingDirectory = old })
	repoRootFromWorkingDirectory = func() (string, error) { return checkout, nil }
	withCaller(t, cliutil.CallerKindUnknown, operatorPaneCgroup)
	stdin, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	var out, errout bytes.Buffer
	code := runRootRebaseline(context.Background(), []string{"vrooli", "runtime", "rebaseline", candidate}, stdin, &out, &errout, func() (string, error) { return checkout, nil })
	if code == 0 || !strings.Contains(errout.String(), "manifest") {
		t.Fatalf("handler did not reach manifest verification: code=%d stderr=%s", code, errout.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("ran snapshot before verifying manifest: %v", err)
	}
	var notes []string
	_, check, err := pinnedRuntimeSnapshotSource(home, candidate, func() (string, error) { return checkout, nil }, func(message string) { notes = append(notes, message) })
	if err != nil || check == nil {
		t.Fatalf("source binding: %v", err)
	}
	// An edit after the bundle was built is drift, not a refusal: the bundle is
	// an immutable snapshot and provenance is the snapshot path, which the edit
	// does not move. The check reports the drift so an operator can see it.
	if err := os.WriteFile(source, []byte("package main\nvar changed=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := check(fp); err != nil {
		t.Fatalf("a later edit to the checkout must not refuse a coherent bundle: %v", err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "checkout changed since this bundle was built") {
		t.Fatalf("drift was not reported: %v", notes)
	}

}

// The resume command's only job is to find the bundle a paused transition
// points at. It must not guess, and it must not serve a Hub record through the
// prepared path.
func TestResumePreparedCandidateResolvesOnlyAPreparedRecord(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, ".vrooli", "state", "root-rebaseline")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if candidate, pending, err := cliinstall.PendingRebaselineCandidate(home); err != nil || pending || candidate != "" {
		t.Fatalf("a fresh home reported pending work: %q %t %v", candidate, pending, err)
	}
	source := t.TempDir()
	for _, name := range cliinstall.BundleNames() {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	prepared := filepath.Join(t.TempDir(), "bundle")
	if err := cliinstall.PrepareBundle(source, prepared); err != nil {
		t.Fatal(err)
	}
	bundle, err := cliinstall.PreparedBundleManifestSHA(prepared)
	if err != nil {
		t.Fatal(err)
	}
	root, err := cliinstall.PreparedBundleRootSHA(prepared, bundle)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := cliinstall.PreparedBundleWatchdogSHA(prepared, bundle)
	if err != nil {
		t.Fatal(err)
	}
	record := rebaselineprogress.Progress{Version: 1, Candidate: root, Watchdog: worker, Bundle: bundle, SourceRoot: source}
	if err := rebaselineprogress.Write(filepath.Join(state, "progress.json"), record); err != nil {
		t.Fatal(err)
	}
	// The record exists but its bundle does not: refuse, do not pretend.
	if _, pending, err := cliinstall.PendingRebaselineCandidate(home); err == nil || pending {
		t.Fatalf("a missing bundle was reported as resumable: pending=%t err=%v", pending, err)
	}
	retained, err := cliinstall.RetainRebaselineBundle(home, prepared, bundle)
	if err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(retained, "vrooli")
	if got, pending, err := cliinstall.PendingRebaselineCandidate(home); err != nil || !pending || got != candidate {
		t.Fatalf("prepared record = %q %t %v, want %q", got, pending, err, candidate)
	}
	for _, tc := range []string{"candidate", "watchdog", "missing locator", "changed companion"} {
		t.Run(tc, func(t *testing.T) {
			p := record
			switch tc {
			case "candidate":
				p.Candidate = strings.Repeat("a", 64)
			case "watchdog":
				p.Watchdog = strings.Repeat("b", 64)
			case "missing locator":
				p.Bundle = ""
			case "changed companion":
				if err := os.WriteFile(filepath.Join(retained, "vrooli-api"), []byte("changed"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := rebaselineprogress.Write(filepath.Join(state, "progress.json"), p); err != nil {
				t.Fatal(err)
			}
			if _, pending, err := cliinstall.PendingRebaselineCandidate(home); err == nil || pending || strings.Contains(err.Error(), "prepare a new one") {
				t.Fatalf("unsafe recovery: %v %v", pending, err)
			}
		})
	}
	done := record
	done.Complete = true
	if err := rebaselineprogress.Write(filepath.Join(state, "progress.json"), done); err != nil {
		t.Fatal(err)
	}
	if _, pending, err := cliinstall.PendingRebaselineCandidate(home); err != nil || pending {
		t.Fatalf("a completed record reported pending work: %v", err)
	}
}

func TestResumeSelectionChecksPinsBeforeLaunch(t *testing.T) {
	pin := strings.Repeat("1", 64)
	dir := filepath.Join(t.TempDir(), pin)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(dir, "vrooli")
	if err := os.WriteFile(candidate, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_EXPECTED_SOURCE", "")
	t.Setenv("VROOLI_REVIEWED_BUNDLE", pin)
	check := func(want string) {
		t.Helper()
		err := checkResumeSelection(t.Context(), candidate)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}
	check("choose either")
	if err := os.Unsetenv("VROOLI_EXPECTED_SOURCE"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_REVIEWED_BUNDLE", strings.Repeat("2", 64))
	check("differs from the interrupted bundle")
	t.Setenv("VROOLI_REVIEWED_BUNDLE", pin)
	check("invalid retained root CLI")
}

func TestResumeSourcePinUsesRetainedImageIdentity(t *testing.T) {
	image := os.Getenv("VROOLI_SAME_CONTRACT_TEST_IMAGE")
	if image == "" {
		t.Skip("set VROOLI_SAME_CONTRACT_TEST_IMAGE to a governed root image")
	}
	t.Setenv("VROOLI_REVIEWED_BUNDLE", "")
	if err := os.Unsetenv("VROOLI_REVIEWED_BUNDLE"); err != nil {
		t.Fatal(err)
	}
	id, err := coreactivation.ProbeRootIdentity(t.Context(), image)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_EXPECTED_SOURCE", id.GetBuildIdentity())
	if err := checkResumeSelection(t.Context(), image); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{"", strings.Repeat("0", 64)} {
		t.Setenv("VROOLI_EXPECTED_SOURCE", pin)
		if err := checkResumeSelection(t.Context(), image); err == nil {
			t.Fatalf("accepted pin %q", pin)
		}
	}
}
