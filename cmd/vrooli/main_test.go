//nolint:goconst // test data deliberately reuses stable path fixtures.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/guardmodes"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/agentscope"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/clifreshness"
)

func TestBlockedRefreshStopsBeforeCommandDispatch(t *testing.T) {
	for _, result := range []clifreshness.RefreshResult{
		{Disposition: clifreshness.RefreshBlocked, ExitCode: clifreshness.BlockedMutationExitCode, Failure: clifreshness.FailureBuildFailed},
		{Disposition: clifreshness.RefreshReexecuted, ExitCode: 7},
		{Disposition: clifreshness.RefreshRetryRequired, ExitCode: clifreshness.BlockedMutationExitCode, Failure: clifreshness.FailureRootBundleRecoveredRetry},
		{Disposition: ""},
		{Disposition: clifreshness.RefreshDisposition("future-unknown")},
	} {
		dispatched := false
		if shouldDispatchAfterRefresh(result) {
			dispatched = true
		}
		if dispatched {
			t.Fatalf("refresh result %+v continued into command dispatch", result)
		}
	}
	if !shouldDispatchAfterRefresh(clifreshness.RefreshResult{Disposition: clifreshness.RefreshContinue}) {
		t.Fatal("a continue refresh result unexpectedly stopped normal dispatch")
	}
}

// A non-login SSH shell has neither the checkout's working directory nor its
// PATH. Exercise the compiled layout in a child because pinning is permanent.
func TestTheFreshnessGateLooksWhereSetupInstallsGo(t *testing.T) {
	const child = "VROOLI_TEST_INSTALLED_TOOL_PATH"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTheFreshnessGateLooksWhereSetupInstallsGo$")
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("login shell: %v\n%s", err, output)
		}
		return
	}
	root, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatal(err)
	}
	flag, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	_, buildinfo.RuntimeHomeSnapshotBase64, _ = strings.Cut(flag, "=")
	home := t.TempDir()
	bin, err := buildinfo.CompiledRuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := "go"
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, tool), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VROOLI_HOME", "")
	t.Setenv(buildinfo.SourceRootEnvVar, "")
	t.Setenv(buildinfo.SourceRootFallbackEnvVar, "")
	t.Setenv("SUDO_USER", "")
	t.Setenv("PATH", t.TempDir())
	// A read-only invocation runs initialization without building anything.
	os.Args = []string{"vrooli", "status"}
	if result := refreshCommand(); result.Disposition != clifreshness.RefreshContinue {
		t.Fatalf("refresh %v", result)
	}
	if !slices.Contains(filepath.SplitList(os.Getenv("PATH")), bin) {
		t.Fatalf("the gate ran without %s on its search path", bin)
	}
	if _, err := exec.LookPath(tool); err != nil {
		t.Fatal(err)
	}
}

func TestStartupCommandRetriesOnceAfterRootBundleRecovery(t *testing.T) {
	result := clifreshness.RefreshResult{
		Disposition: clifreshness.RefreshRetryRequired,
		ExitCode:    clifreshness.BlockedMutationExitCode,
		Failure:     clifreshness.FailureRootBundleRecoveredRetry,
	}
	args := []string{"scenario", "restart", "demo"}
	var stdout, stderr bytes.Buffer
	handled, code, got := runGuardModeCommandAfterRefresh(args, &stdout, &stderr, func() clifreshness.RefreshResult { return result })
	if handled || code != result.ExitCode || got != result || shouldDispatchAfterRefresh(got) {
		t.Fatalf("normal startup advanced after restoring a prior root bundle: handled=%t code=%d result=%+v", handled, code, got)
	}

	// Once recovery clears the durable fence, the same startup dispatch path can
	// proceed toward the user's retried mutation normally.
	handled, code, got = runGuardModeCommandAfterRefresh(args, &stdout, &stderr, func() clifreshness.RefreshResult {
		return clifreshness.RefreshResult{Disposition: clifreshness.RefreshContinue}
	})
	if handled || code != 0 || got.Disposition != clifreshness.RefreshContinue || !shouldDispatchAfterRefresh(got) {
		t.Fatalf("retry after root bundle recovery did not reach command dispatch: handled=%t code=%d result=%+v", handled, code, got)
	}
}

func TestEarlyMutationDispatchRequiresFreshness(t *testing.T) {
	for _, result := range []clifreshness.RefreshResult{
		{Disposition: clifreshness.RefreshBlocked, ExitCode: clifreshness.BlockedMutationExitCode, Failure: clifreshness.FailureBuildFailed},
		{Disposition: clifreshness.RefreshReexecuted, ExitCode: 0},
	} {
		dispatched := false
		handled, code, got := runCommandAfterRefresh(func() clifreshness.RefreshResult { return result }, func() (bool, int) {
			dispatched = true
			return true, 0
		})
		if dispatched || handled || code != result.ExitCode || got != result {
			t.Fatalf("early mutation dispatched after freshness result %+v: handled=%t code=%d", result, handled, code)
		}
	}
	dispatched := false
	handled, code, result := runCommandAfterRefresh(func() clifreshness.RefreshResult {
		return clifreshness.RefreshResult{Disposition: clifreshness.RefreshContinue}
	}, func() (bool, int) {
		dispatched = true
		return true, 7
	})
	if !dispatched || !handled || code != 7 || result.Disposition != clifreshness.RefreshContinue {
		t.Fatalf("fresh early mutation did not dispatch: handled=%t code=%d result=%+v", handled, code, result)
	}
}

func TestGuardModeMutationRunsOnlyAfterFreshnessGate(t *testing.T) {
	dir := t.TempDir()
	args := []string{"guard-mode", "enable", "--snapshot-dir", dir, "--check", "scenario-dependency-analyzer:dependency-addition", "--expires-at", time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "--reason", "reviewed structural decision"}
	var stdout, stderr strings.Builder
	refreshCalls := 0
	handled, code, result := runGuardModeCommandAfterRefresh(args, &stdout, &stderr, func() clifreshness.RefreshResult {
		refreshCalls++
		return clifreshness.RefreshResult{Disposition: clifreshness.RefreshBlocked, ExitCode: clifreshness.BlockedMutationExitCode, Failure: clifreshness.FailureBuildFailed}
	})
	if refreshCalls != 1 || handled || code != clifreshness.BlockedMutationExitCode || result.Disposition != clifreshness.RefreshBlocked {
		t.Fatalf("stale guard mutation dispatch handled=%t code=%d result=%+v refresh calls=%d", handled, code, result, refreshCalls)
	}
	store := guardmodes.NewStore(dir)
	if active, err := store.Active(time.Now().UTC()); err != nil || len(active) != 0 {
		t.Fatalf("stale guard mutation changed active modes: %+v, err=%v", active, err)
	}
	if entries, err := store.Audit(); err != nil || len(entries) != 0 {
		t.Fatalf("stale guard mutation created audit entries: %+v, err=%v", entries, err)
	}

	// A freshness failure represented as Continue is reserved for the explicit
	// read-only allowlist, so guard-mode inspection remains available.
	stdout.Reset()
	stderr.Reset()
	handled, code, result = runGuardModeCommandAfterRefresh([]string{"guard-mode", "list", "--snapshot-dir", dir}, &stdout, &stderr, func() clifreshness.RefreshResult {
		return clifreshness.RefreshResult{Disposition: clifreshness.RefreshContinue, Failure: clifreshness.FailureBuildFailed}
	})
	if !handled || code != 0 || result.Failure != clifreshness.FailureBuildFailed {
		t.Fatalf("stale guard read handled=%t code=%d result=%+v stderr=%q", handled, code, result, stderr.String())
	}
}

func TestGuardModeSetIsAnOperatorChoiceWithoutAnEnd(t *testing.T) {
	previousEvidence, previousActor := guardModeCallerEvidence, guardModeCallerActor
	t.Cleanup(func() { guardModeCallerEvidence, guardModeCallerActor = previousEvidence, previousActor })
	guardModeCallerActor = func() string { return "local user operator" }
	dir := t.TempDir()
	run := func(args ...string) (string, int) {
		var stdout, stderr strings.Builder
		_, code := runGuardModeCommand(append([]string{"guard-mode", args[0], "--snapshot-dir", dir}, args[1:]...), &stdout, &stderr)
		return stdout.String() + stderr.String(), code
	}
	set := func(state string) (string, int) {
		return run("set", "--check", "agent-guard:money", "--state", state, "--reason", "test")
	}

	guardModeCallerEvidence = func() string { return "agent session" }
	if out, code := set("on"); code != 1 || !strings.Contains(out, "operator") {
		t.Fatalf("an agent changed a guard: code=%d %s", code, out)
	}
	guardModeCallerEvidence = func() string { return "" }
	if out, code := set("maybe"); code != 2 {
		t.Fatalf("an unknown state was accepted: %s", out)
	}
	if out, code := set("on"); code != 0 {
		t.Fatalf("set on: %s", out)
	}
	if out, _ := run("list"); !strings.Contains(out, "agent-guard:money\ton\tno end") {
		t.Fatalf("list = %q", out)
	}
	if out, code := set("default"); code != 0 {
		t.Fatalf("set default: %s", out)
	}
	if out, _ := run("list"); strings.Contains(out, "money") {
		t.Fatalf("list still names the guard: %q", out)
	}
	if out, _ := run("audit"); !strings.Contains(out, "turned_on") || !strings.Contains(out, "returned_to_default") {
		t.Fatalf("audit = %q", out)
	}
}

func TestGuardModeRootCommandAllowsOperatorAndAuditsMutation(t *testing.T) {
	previousEvidence, previousActor := guardModeCallerEvidence, guardModeCallerActor
	t.Cleanup(func() { guardModeCallerEvidence, guardModeCallerActor = previousEvidence, previousActor })
	guardModeCallerEvidence = func() string { return agentscope.SessionEvidence(cliutil.CallerKindHuman, "") }
	guardModeCallerActor = func() string { return "local user operator" }
	dir := t.TempDir()
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	var stdout, stderr strings.Builder
	handled, code := runGuardModeCommand([]string{"guard-mode", "enable", "--snapshot-dir", dir, "--check", "scenario-dependency-analyzer:dependency-addition", "--expires-at", expires, "--reason", "reviewed structural decision"}, &stdout, &stderr)
	if !handled || code != 0 {
		t.Fatalf("operator enable handled=%t code=%d stderr=%q", handled, code, stderr.String())
	}
	store := guardmodes.NewStore(dir)
	active, err := store.Active(time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].Check != "scenario-dependency-analyzer:dependency-addition" {
		t.Fatalf("operator-created modes = %+v", active)
	}
	audit, err := store.Audit()
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Actor != "local user operator" {
		t.Fatalf("operator audit = %+v", audit)
	}
}

func TestGuardModeRootCommandRejectsAgentScopeForEnableAndDisable(t *testing.T) {
	previousEvidence, previousActor := guardModeCallerEvidence, guardModeCallerActor
	t.Cleanup(func() { guardModeCallerEvidence, guardModeCallerActor = previousEvidence, previousActor })
	guardModeCallerEvidence = func() string {
		return agentscope.SessionEvidence(cliutil.CallerKindHuman, "0::/user.slice/vrooli-agents.slice/vrooli-agent-test.scope")
	}
	actorCalled := false
	guardModeCallerActor = func() string { actorCalled = true; return "operator spoof" }
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	handled, code := runGuardModeCommand([]string{"guard-mode", "enable", "--snapshot-dir", dir, "--check", "scenario-dependency-analyzer:dependency-addition", "--expires-at", expires, "--reason", "claiming operator"}, &stdout, &stderr)
	if !handled || code == 0 || !strings.Contains(stderr.String(), "agent session scope") {
		t.Fatalf("agent enable handled=%t code=%d stderr=%q", handled, code, stderr.String())
	}
	if actorCalled {
		t.Fatal("operator actor attribution was consulted before session authorization")
	}
	store := guardmodes.NewStore(dir)
	active, err := store.Active(time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("agent created modes: %+v", active)
	}
	if entries, err := store.Audit(); err != nil || len(entries) != 0 {
		t.Fatalf("rejected mutation audit entries=%+v err=%v", entries, err)
	}
	// Seed the mode through the core store, then prove the same backstop rejects
	// a disable attempt from an agent scope.
	if err := store.SetLogOnly("scenario-dependency-analyzer:dependency-addition", time.Now().UTC().Add(time.Hour), "seed", "operator"); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	handled, code = runGuardModeCommand([]string{"guard-mode", "disable", "--snapshot-dir", dir, "--check", "scenario-dependency-analyzer:dependency-addition", "--reason", "claiming operator"}, &stdout, &stderr)
	if !handled || code == 0 || !strings.Contains(stderr.String(), "agent session scope") {
		t.Fatalf("agent disable handled=%t code=%d stderr=%q", handled, code, stderr.String())
	}
	active, err = store.Active(time.Now().UTC())
	if err != nil || len(active) != 1 {
		t.Fatalf("agent disable changed modes=%+v err=%v", active, err)
	}
}

func TestGuardModeApplyAnswerVerifiesExactHumanAnswerAndAuditsAnswerID(t *testing.T) {
	previousRead, previousNow := guardModeHubRead, guardModeNow
	t.Cleanup(func() { guardModeHubRead, guardModeNow = previousRead, previousNow })
	now := time.Date(2026, 11, 16, 21, 0, 0, 0, time.UTC)
	guardModeNow = func() time.Time { return now }
	subject := stewardGuardSubjectPrefix + "scenario-dependency-analyzer:dependency-addition"
	guardModeHubRead = func(got string) (map[string]any, error) {
		if got != subject {
			t.Fatalf("Hub subject = %q", got)
		}
		var envelope guardModeHubPayload
		wire := `{"ask":{"id":"ask-42","subject_key":"` + subject + `","state":"answered","question":"` + stewardGuardQuestion + `","answered_by_identity_kind":"verified_human","answered_by_identity_source":"personal_local","template_name":"structural-change","template_data":{"meta":{"title":"` + stewardGuardQuestion + `"},"technical":[{"label":"Evaluator ID","value":"scenario-dependency-analyzer:dependency-addition"}]},"options":[{"key":"loosen_24h","label":"` + stewardGuardLoosenChoices["loosen_24h"].label + `"}],"answer":"loosen_24h","answer_changes":{"answer":"loosen_24h"}}}`
		if err := json.Unmarshal([]byte(wire), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Ask, nil
	}
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	handled, code := runGuardModeCommand([]string{"guard-mode", "apply-answer", "--snapshot-dir", dir,
		"--subject-key", subject, "--ask-id", "ask-42"}, &stdout, &stderr)
	if !handled || code != 0 {
		t.Fatalf("apply-answer handled=%t code=%d stderr=%q", handled, code, stderr.String())
	}
	active, err := guardmodes.NewStore(dir).Active(now)
	if err != nil || len(active) != 1 || active[0].Check != "scenario-dependency-analyzer:dependency-addition" || !active[0].ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("active guard modes = %+v, err=%v", active, err)
	}
	audit, err := guardmodes.NewStore(dir).Audit()
	if err != nil || len(audit) != 1 || audit[0].AuthorizationID != "ask-42" || audit[0].Actor != "verified operator via Notification Hub" {
		t.Fatalf("answer audit = %+v, err=%v", audit, err)
	}
	stdout.Reset()
	stderr.Reset()
	_, replayCode := runGuardModeCommand([]string{"guard-mode", "apply-answer", "--snapshot-dir", dir,
		"--subject-key", subject, "--ask-id", "ask-42"}, &stdout, &stderr)
	if replayCode == 0 || !strings.Contains(stderr.String(), "already consumed") {
		t.Fatalf("same-answer replay code=%d stderr=%q", replayCode, stderr.String())
	}
	active, err = guardmodes.NewStore(dir).Active(now)
	if err != nil || len(active) != 1 || !active[0].ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("same-answer replay extended mode: %+v err=%v", active, err)
	}
	now = now.Add(25 * time.Hour)
	stdout.Reset()
	stderr.Reset()
	_, replayCode = runGuardModeCommand([]string{"guard-mode", "apply-answer", "--snapshot-dir", dir,
		"--subject-key", subject, "--ask-id", "ask-42"}, &stdout, &stderr)
	if replayCode == 0 || !strings.Contains(stderr.String(), "already consumed") {
		t.Fatalf("expired-answer replay code=%d stderr=%q", replayCode, stderr.String())
	}
}

func TestGuardModeHubReadParsesConversationsGetProtoJSONEnvelope(t *testing.T) {
	previous := guardModeHubCommand
	t.Cleanup(func() { guardModeHubCommand = previous })
	subject := stewardGuardSubjectPrefix + "scenario-dependency-analyzer:dependency-addition"
	guardModeHubCommand = func(got string) ([]byte, error) {
		if got != subject {
			t.Fatalf("Hub subject key = %q, want exact subject %q", got, subject)
		}
		return []byte(`{"ask":{"id":"ask-wire-1","subject_key":"` + subject + `","state":"answered","answer":"loosen_24h","answer_changes":{"answer":"loosen_24h"},"answered_by_identity_kind":"verified_human","answered_by_identity_source":"cloudflare_access"}}`), nil
	}
	ask, err := readGuardModeHubAsk(subject)
	if err != nil {
		t.Fatal(err)
	}
	if ask["id"] != "ask-wire-1" || ask["answer"] != "loosen_24h" || ask["answered_by_identity_kind"] != "verified_human" || ask["answered_by_identity_source"] != "cloudflare_access" {
		t.Fatalf("decoded actual Hub ask fields = %#v", ask)
	}
	changes, ok := ask["answer_changes"].(map[string]any)
	if !ok || changes["answer"] != "loosen_24h" {
		t.Fatalf("decoded Hub page answer changes = %#v", ask["answer_changes"])
	}
}

func TestGuardModeApplyAnswerRejectsUnverifiedOrMisboundAnswers(t *testing.T) {
	previousRead := guardModeHubRead
	t.Cleanup(func() { guardModeHubRead = previousRead })
	subject := stewardGuardSubjectPrefix + "scenario-dependency-analyzer:dependency-addition"
	guardModeHubRead = func(string) (map[string]any, error) {
		return map[string]any{
			"id": "ask-42", "subject_key": subject, "state": "answered", "question": stewardGuardQuestion,
			"answered_by_identity_kind": "unknown", "template_name": "structural-change",
			"template_data": map[string]any{"meta": map[string]any{"title": stewardGuardQuestion}, "technical": []any{map[string]any{"label": "Evaluator ID", "value": "scenario-dependency-analyzer:dependency-addition"}}},
			"options":       []any{map[string]any{"key": "loosen_24h", "label": stewardGuardLoosenChoices["loosen_24h"].label}},
			"answer":        map[string]any{"changes": map[string]any{"answer": "loosen_24h"}},
		}, nil
	}
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	_, code := runGuardModeCommand([]string{"guard-mode", "apply-answer", "--snapshot-dir", dir,
		"--subject-key", subject, "--ask-id", "ask-42"}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "verified-human") {
		t.Fatalf("unverified answer code=%d stderr=%q", code, stderr.String())
	}
	if entries, err := guardmodes.NewStore(dir).Audit(); err != nil || len(entries) != 0 {
		t.Fatalf("unverified answer created audit entries=%+v err=%v", entries, err)
	}
}

func usableWorkingDirSeams() workingDirSeams {
	return workingDirSeams{
		getwd:   func() (string, error) { return "/home/example/project", nil },
		stat:    func(string) (os.FileInfo, error) { return nil, nil },
		chdir:   func(string) error { return nil },
		homeDir: func() (string, error) { return "/home/example", nil },
		tempDir: func() string { return "/tmp" },
	}
}

func TestEnsureUsableWorkingDirectoryLeavesAReadableDirectoryAlone(t *testing.T) {
	var stderr bytes.Buffer
	chdirCalls := 0
	seams := usableWorkingDirSeams()
	seams.chdir = func(string) error { chdirCalls++; return nil }

	ensureUsableWorkingDirectoryWith(seams, &stderr)

	if chdirCalls != 0 {
		t.Fatalf("chdir calls = %d, want 0 when the working directory is usable", chdirCalls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty when the working directory is usable", stderr.String())
	}
}

// A shell that dropped privileges while sitting in a directory it cannot read
// (the /root case) keeps a resolvable path but fails to stat it.
func TestEnsureUsableWorkingDirectoryRelocatesWhenCWDIsUnreadable(t *testing.T) {
	var stderr bytes.Buffer
	var entered []string
	seams := usableWorkingDirSeams()
	seams.stat = func(string) (os.FileInfo, error) {
		return nil, &fs.PathError{Op: "stat", Path: ".", Err: fs.ErrPermission}
	}
	seams.chdir = func(dir string) error { entered = append(entered, dir); return nil }

	ensureUsableWorkingDirectoryWith(seams, &stderr)

	if len(entered) != 1 || entered[0] != "/home/example" {
		t.Fatalf("entered = %v, want exactly [/home/example]", entered)
	}
	if !strings.Contains(stderr.String(), "/home/example") {
		t.Fatalf("stderr = %q, want the relocation to be announced", stderr.String())
	}
}

// A directory deleted underneath a live shell keeps a stat-able inode, so only
// resolving its path reveals the problem. The Go toolchain refuses to run in
// this state too, so the guard has to catch it.
func TestEnsureUsableWorkingDirectoryRelocatesWhenCWDWasDeleted(t *testing.T) {
	var stderr bytes.Buffer
	var entered []string
	seams := usableWorkingDirSeams()
	seams.getwd = func() (string, error) {
		return "", &fs.PathError{Op: "getwd", Path: ".", Err: fs.ErrNotExist}
	}
	seams.chdir = func(dir string) error { entered = append(entered, dir); return nil }

	ensureUsableWorkingDirectoryWith(seams, &stderr)

	if len(entered) != 1 || entered[0] != "/home/example" {
		t.Fatalf("entered = %v, want exactly [/home/example]", entered)
	}
	if !strings.Contains(stderr.String(), "/home/example") {
		t.Fatalf("stderr = %q, want the relocation to be announced", stderr.String())
	}
}

func TestEnsureUsableWorkingDirectoryFallsBackToTempWhenHomeIsUnusable(t *testing.T) {
	var stderr bytes.Buffer
	var entered []string
	seams := usableWorkingDirSeams()
	seams.stat = func(string) (os.FileInfo, error) { return nil, errors.New("permission denied") }
	seams.homeDir = func() (string, error) { return "", errors.New("no home") }
	seams.chdir = func(dir string) error { entered = append(entered, dir); return errors.New("cannot enter") }

	ensureUsableWorkingDirectoryWith(seams, &stderr)

	if len(entered) != 1 || entered[0] != "/tmp" {
		t.Fatalf("entered = %v, want the temp-dir fallback to be attempted", entered)
	}
	if !strings.Contains(stderr.String(), "no fallback directory") {
		t.Fatalf("stderr = %q, want the unrecoverable case reported", stderr.String())
	}
}

// The operator's answer may choose 24 hours, 7 days or 30 days for any guard,
// including the agent guards; the offered label must match the choice.
func TestGuardModeApplyAnswerAppliesTheChosenInterval(t *testing.T) {
	previousRead, previousNow := guardModeHubRead, guardModeNow
	t.Cleanup(func() { guardModeHubRead, guardModeNow = previousRead, previousNow })
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	guardModeNow = func() time.Time { return now }
	check := "agent-guard:secret"
	subject := stewardGuardSubjectPrefix + check
	ask := func(id, key, label string) map[string]any {
		return map[string]any{
			"id": id, "subject_key": subject, "state": "answered", "question": stewardGuardQuestion,
			"answered_by_identity_kind": "verified_human", "answered_by_identity_source": "cloudflare_access",
			"template_name": "structural-change",
			"template_data": map[string]any{"meta": map[string]any{"title": stewardGuardQuestion}, "technical": []any{map[string]any{"label": "Evaluator ID", "value": check}}},
			"options":       []any{map[string]any{"key": key, "label": label}},
			"answer":        key,
		}
	}
	dir := t.TempDir()
	apply := func(id string) (int, string) {
		var stdout, stderr strings.Builder
		_, code := runGuardModeCommand([]string{"guard-mode", "apply-answer", "--snapshot-dir", dir, "--subject-key", subject, "--ask-id", id}, &stdout, &stderr)
		return code, stderr.String()
	}
	guardModeHubRead = func(string) (map[string]any, error) {
		return ask("ask-mislabelled", "loosen_30d", "Log this check only for 24 hours"), nil
	}
	if code, stderr := apply("ask-mislabelled"); code == 0 || !strings.Contains(stderr, "did not offer") {
		t.Fatalf("mislabelled choice code=%d stderr=%q", code, stderr)
	}
	guardModeHubRead = func(string) (map[string]any, error) {
		return ask("ask-30d", "loosen_30d", stewardGuardLoosenChoices["loosen_30d"].label), nil
	}
	if code, stderr := apply("ask-30d"); code != 0 {
		t.Fatalf("30-day answer code=%d stderr=%q", code, stderr)
	}
	mode, active, err := guardmodes.NewStore(dir).ModeFor(check, now)
	if err != nil || !active || !mode.ExpiresAt.Equal(now.Add(30*24*time.Hour)) || mode.AuthorizationID != "ask-30d" {
		t.Fatalf("mode = %+v active=%t err=%v", mode, active, err)
	}
	// Disable turns the check off at once for the longest interval.
	check = "agent-guard:money"
	subject = stewardGuardSubjectPrefix + check
	guardModeHubRead = func(string) (map[string]any, error) {
		return ask("ask-disable", "disable", stewardGuardLoosenChoices["disable"].label), nil
	}
	if code, stderr := apply("ask-disable"); code != 0 {
		t.Fatalf("disable answer code=%d stderr=%q", code, stderr)
	}
	if mode, active, err := guardmodes.NewStore(dir).ModeFor(check, now); err != nil || !active || !mode.ExpiresAt.Equal(now.Add(guardmodes.MaxModeTTL)) {
		t.Fatalf("disabled mode = %+v active=%t err=%v", mode, active, err)
	}
	// A floor is never relaxed by an answer.
	check = "agent-floor:deletion-outside-repo"
	subject = stewardGuardSubjectPrefix + check
	guardModeHubRead = func(string) (map[string]any, error) {
		return ask("ask-floor", "loosen_7d", stewardGuardLoosenChoices["loosen_7d"].label), nil
	}
	if code, stderr := apply("ask-floor"); code == 0 || !strings.Contains(stderr, "floor") {
		t.Fatalf("floor answer code=%d stderr=%q", code, stderr)
	}
}
