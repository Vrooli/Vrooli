package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"hash/crc32"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestRetainedStartHookRejectsUnsupportedCommands(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bin/hook")
	retainedIntegrationWrite(t, path, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	for _, test := range []struct {
		name, want string
		change     func(*scenario.ServiceManifest, *retainedruntime.Release)
	}{
		{"shell script", "retained start hook", func(*scenario.ServiceManifest, *retainedruntime.Release) {}},
		{"captured directory alone", "pinned foreground", func(_ *scenario.ServiceManifest, release *retainedruntime.Release) { release.Paths = []string{"bin"} }},
		{"stop step", "pinned foreground", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Stop, m.Lifecycle.Develop = m.Lifecycle.Develop, scenario.Phase{}
		}},
		{"background", "pinned foreground", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Develop.Steps[0].Background = true
		}},
		{"condition", "conditional", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Develop.Steps[0].Condition = &scenario.Condition{Always: "true"}
		}},
		{"requires success", "pinned foreground", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Develop.Steps[0].OnError = "stop"
		}},
		{"environment expansion", "literal arguments", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Develop.Steps[0].Exec[1] = "${API_PORT}"
		}},
		{"command path", "literal command name", func(m *scenario.ServiceManifest, _ *retainedruntime.Release) {
			m.Lifecycle.Develop.Steps[0].Exec[0] = "../hook"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			manifest := lifecycleFixtureManifest("alpha")
			manifest.Lifecycle.Develop.Steps = []scenario.PhaseStep{{Name: "register-hook", Exec: []string{"hook", "register"}, OnError: "continue"}}
			release := retainedruntime.Release{RuntimeDir: root, Paths: []string{"bin/hook"}}
			test.change(&manifest, &release)
			if err := bindRetainedStartHooks(&manifest, release); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("bind error = %v, want %q", err, test.want)
			}
		})
	}
}

// This exercises the production lifecycle start/restart and release owner with
// a compiled temporary fixture. It never addresses an installed scenario.
func TestRetainedRuntimeLaunchSurvivesPoisonedSource(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("VROOLI_HOME", home)
	manifest := lifecycleFixtureManifest("alpha")
	// Other package-test processes have their own allocator map. Spread this
	// fixture across the canonical API band instead of racing for port 15000.
	seed := int(crc32.ChecksumIEEE([]byte(root)) % 4000)
	allocated := 0
	for offset := 0; offset < 4000; offset++ {
		candidate := 16000 + (seed+offset)%4000
		listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(candidate))
		if err != nil {
			continue
		}
		if err = listener.Close(); err != nil {
			t.Fatal(err)
		}
		allocated = candidate
		break
	}
	if allocated == 0 {
		t.Fatal("no available fixture API port")
	}
	port := manifest.Ports["api"]
	port.Port = &allocated
	port.Range = ""
	manifest.Ports["api"] = port
	for i := range manifest.Lifecycle.Health.Checks {
		manifest.Lifecycle.Health.Checks[i].Target = strings.ReplaceAll(manifest.Lifecycle.Health.Checks[i].Target, "${API_PORT}", strconv.Itoa(allocated))
	}
	const hookCommand = "alpha-hook"
	manifest.Lifecycle.Develop.Steps = append(manifest.Lifecycle.Develop.Steps, scenario.PhaseStep{
		Name: "register-project-hook", Exec: []string{hookCommand, "hooks", "register"}, OnError: "continue",
	})
	writeLifecycleFixtureManifest(t, root, manifest)
	source := filepath.Join(root, "scenarios", "alpha")
	hookSource := filepath.Join(t.TempDir(), "hook.go")
	hookPath := filepath.Join(source, "bin", hookCommand)
	retainedIntegrationWrite(t, hookSource, []byte(`package main
import ("os"; "path/filepath"; "strings")
func main() {
 cwd, err := os.Getwd(); if err != nil { panic(err) }
 exe, err := os.Executable(); if err != nil { panic(err) }
 receipt := strings.Join([]string{exe, os.Getenv("API_PORT"), strings.Join(os.Args[1:], " ")}, "\n")
 if err := os.WriteFile(filepath.Join(cwd, "data", "hook-receipt"), []byte(receipt), 0600); err != nil { panic(err) }
}`), 0o600)
	if output, err := exec.Command("go", "build", "-o", hookPath, hookSource).CombinedOutput(); err != nil {
		t.Fatalf("build native hook fixture: %v\n%s", err, output)
	}
	t.Setenv("PATH", filepath.Dir(hookPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	declaration := []byte(`{"version":1,"state_contract":"fixture-state-v1","paths":["api/mock-api","bin/alpha-hook"],"interpreters":[]}`)
	retainedIntegrationWrite(t, filepath.Join(source, ".vrooli/runtime-release.json"), declaration, 0o600)
	state := filepath.Join(source, "data", "canonical-state")
	retainedIntegrationWrite(t, state, []byte("must survive every restart"), 0o600)
	r := newLifecycleRunnerForTest(t, root, home, noSupervisorLaunch)
	cleanupRunner(t, r, "alpha", StopOptions{})
	if _, err := r.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("initial source start: %v", err)
	}
	artifacts := t.TempDir()
	if err := os.Chmod(artifacts, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"api/mock-api", "bin/alpha-hook"} {
		data, err := os.ReadFile(filepath.Join(source, relative))
		if err != nil {
			t.Fatal(err)
		}
		retainedIntegrationWrite(t, filepath.Join(artifacts, relative), data, 0o755)
	}
	release, err := r.CaptureRuntimeRelease(context.Background(), "alpha", "", artifacts)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if release.SourceRuntimeIdentity == "" || release.BuildIdentity == "" {
		t.Fatalf("missing provenance: %#v", release)
	}
	hookReceipt := filepath.Join(source, "data", "hook-receipt")
	assertHook := func(wantExecutable string) {
		t.Helper()
		want := wantExecutable + "\n" + strconv.Itoa(allocated) + "\nhooks register"
		got, err := os.ReadFile(hookReceipt)
		if err != nil || string(got) != want {
			t.Fatalf("hook did not run in canonical directory with expected executable, argv and port: got %q, err %v, want %q", got, err, want)
		}
		if err = os.Remove(hookReceipt); err != nil {
			t.Fatal(err)
		}
	}
	assertHook(hookPath)
	if err := os.Rename(hookPath, hookPath+".source-backup"); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(source, "api/main.go")
	original, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	poisoned := []byte("this is deliberately invalid Go; any source rebuild must fail\n")
	retainedIntegrationWrite(t, main, poisoned, 0o600)

	assertServingFrom := func(want string) int {
		t.Helper()
		records, err := process.ReadScenarioRecords(home, "alpha")
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != 1 {
			t.Fatalf("process records=%#v", records)
		}
		rec := records[0]
		if want == release.RuntimeDir {
			instance := runningInstanceForTest(t, home, "alpha")
			if instance.BuildIdentity != "sha256:"+release.ID {
				t.Fatalf("retained launch identity=%q, want release digest", instance.BuildIdentity)
			}
		}
		if filepath.Clean(rec.WorkingDir) != filepath.Join(want, "api") || !process.IsPIDRunning(rec.PID) {
			t.Fatalf("not serving expected tree %s: %#v", want, rec)
		}
		if got, err := os.ReadFile(state); err != nil || string(got) != "must survive every restart" {
			t.Fatalf("canonical state changed: %q %v", got, err)
		}
		return rec.PID
	}
	if _, err = r.Restart("alpha", StartOptions{RetainedReleaseID: release.ID, ExpectedRetainedReleaseID: "source"}); err != nil {
		t.Fatalf("select retained restart with poisoned source: %v", err)
	}
	assertServingFrom(release.RuntimeDir)
	assertHook(filepath.Join(release.RuntimeDir, "bin", hookCommand))
	stagedAgain, err := r.CaptureRuntimeRelease(context.Background(), "alpha", "", artifacts)
	if err != nil || stagedAgain.ID == release.ID || stagedAgain.BuildIdentity != "sha256:"+release.ID {
		t.Fatalf("staging while retained serves must observe the current build without returning its selection: %#v, %v", stagedAgain, err)
	}
	if selected, err := r.SelectedRuntimeReleaseID(context.Background(), "alpha"); err != nil || selected != release.ID {
		t.Fatalf("staged capture modified the selected release: %q, %v", selected, err)
	}
	t.Run("policy-only capture", func(t *testing.T) {
		ctx := context.Background()
		servicePath := filepath.Join(source, ".vrooli", "service.json")
		oldPolicy, err := os.ReadFile(servicePath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { retainedIntegrationWrite(t, servicePath, oldPolicy, 0o600) })
		writePolicy := func(t *testing.T, policy scenario.ServiceManifest) {
			t.Helper()
			raw, err := json.Marshal(policy)
			if err != nil {
				t.Fatal(err)
			}
			retainedIntegrationWrite(t, servicePath, raw, 0o600)
		}
		policy := manifest
		policy.Environment = map[string]string{"VROOLI_AUTH_RESOURCE_AUDIENCES": `{"fixture":"urn:fixture"}`}
		writePolicy(t, policy)
		before := runningInstanceForTest(t, home, "alpha")
		selection, err := r.runtimeReleaseStore().ReadSelection("alpha", "live")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = r.CaptureRuntimeRelease(ctx, "alpha", "", ""); !errors.Is(err, errRetainedServicePolicyChanged) {
			t.Fatalf("non-staged capture accepted changed policy: %v", err)
		}
		if _, err = r.VerifyRuntimeRelease(ctx, "alpha", release.ID); !errors.Is(err, errRetainedServicePolicyChanged) {
			t.Fatalf("old release remained launch-compatible under changed policy: %v", err)
		}
		underNewPolicy, err := r.CaptureRuntimeRelease(ctx, "alpha", "", artifacts)
		if err != nil {
			t.Fatalf("capture existing closure under new policy: %v", err)
		}
		if underNewPolicy.ID == release.ID || underNewPolicy.ServiceManifestSHA256 == release.ServiceManifestSHA256 ||
			underNewPolicy.SourceRuntimeIdentity != before.InstanceID || underNewPolicy.BuildIdentity != before.BuildIdentity {
			t.Fatalf("unexpected capture provenance: %+v", underNewPolicy)
		}
		if _, err = r.VerifyRuntimeRelease(ctx, "alpha", underNewPolicy.ID); err != nil {
			t.Fatalf("new policy binding did not verify: %v", err)
		}
		t.Run("health unproven", func(t *testing.T) {
			t.Cleanup(func() { writePolicy(t, policy) })
			unhealthy := policy
			unhealthy.Lifecycle.Health = nil
			writePolicy(t, unhealthy)
			if _, err = r.CaptureRuntimeRelease(ctx, "alpha", "", artifacts); err == nil || !strings.Contains(err.Error(), "requires healthy serving release identity") {
				t.Fatalf("capture accepted policy without health proof: %v", err)
			}
		})
		t.Run("staged bytes differ", func(t *testing.T) {
			path := filepath.Join(artifacts, "api/mock-api")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { retainedIntegrationWrite(t, path, original, 0o755) })
			retainedIntegrationWrite(t, path, append(original, '\n'), 0o755)
			if _, err = r.CaptureRuntimeRelease(ctx, "alpha", "", artifacts); err == nil || !strings.Contains(err.Error(), "staged artifact closure differs") {
				t.Fatalf("capture accepted different staged bytes: %v", err)
			}
		})
		t.Run("retained archive tampered", func(t *testing.T) {
			path := filepath.Join(release.RuntimeDir, "bin", hookCommand)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { retainedIntegrationWrite(t, path, original, 0o755) })
			retainedIntegrationWrite(t, path, append(original, '\n'), 0o755)
			if _, err = r.CaptureRuntimeRelease(ctx, "alpha", "", artifacts); err == nil || !strings.Contains(err.Error(), "runtime tree differs from manifest") {
				t.Fatalf("capture accepted tampered serving archive: %v", err)
			}
		})
		t.Run("concurrent policy edit", func(t *testing.T) {
			original := r.deps.runtimeRegistry
			registry := r.runtimeDeps().runtimeRegistry
			t.Cleanup(func() {
				r.deps.runtimeRegistry = original
				writePolicy(t, policy)
			})
			lookups := 0
			r.deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
				lookups++
				if lookups == 2 {
					otherPolicy := policy
					otherPolicy.Environment = map[string]string{"VROOLI_AUTH_RESOURCE_AUDIENCES": `{"other":"urn:other"}`}
					writePolicy(t, otherPolicy)
				}
				return registry(ctx, home)
			}
			if _, err = r.CaptureRuntimeRelease(ctx, "alpha", "", artifacts); !errors.Is(err, errRetainedServicePolicyChanged) {
				t.Fatalf("capture accepted concurrently edited policy: %v", err)
			}
		})
		current, err := r.runtimeReleaseStore().ReadSelection("alpha", "live")
		if err != nil || current != selection {
			t.Fatalf("capture changed selection: before=%+v after=%+v error=%v", selection, current, err)
		}
		if after := runningInstanceForTest(t, home, "alpha"); after.InstanceID != before.InstanceID || after.StartOperationID != before.StartOperationID {
			t.Fatalf("capture replaced the serving instance: before=%s after=%s", before.InstanceID, after.InstanceID)
		}
		assertServingFrom(release.RuntimeDir)
	})
	if _, err = os.Stat(filepath.Join(release.RuntimeDir, "data")); !os.IsNotExist(err) {
		t.Fatalf("data was copied into release: %v", err)
	}

	next := newLifecycleRunnerForTest(t, root, home, noSupervisorLaunch)
	selected, err := next.SelectedRuntimeReleaseID(context.Background(), "alpha")
	if err != nil || selected != release.ID {
		t.Fatalf("durable selection=%q err=%v", selected, err)
	}
	if _, err = next.Restart("alpha", StartOptions{}); err != nil {
		t.Fatalf("ordinary retained restart: %v", err)
	}
	assertServingFrom(release.RuntimeDir)
	assertHook(filepath.Join(release.RuntimeDir, "bin", hookCommand))
	if err = next.Stop("alpha", StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err = next.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("ordinary retained start: %v", err)
	}
	retainedPID := assertServingFrom(release.RuntimeDir)
	assertHook(filepath.Join(release.RuntimeDir, "bin", hookCommand))
	if _, err = next.Restart("alpha", StartOptions{ForceSetup: true}); err == nil {
		t.Fatal("force unexpectedly rebuilt retained runtime")
	}
	if !process.IsPIDRunning(retainedPID) {
		t.Fatal("force rejection stopped retained process")
	}
	if got, err := os.ReadFile(main); err != nil || string(got) != string(poisoned) {
		t.Fatalf("source poison changed: %q %v", got, err)
	}

	// Returning to source is explicit. The source rebuild is now allowed to run.
	if err := os.Rename(hookPath+".source-backup", hookPath); err != nil {
		t.Fatal(err)
	}
	retainedIntegrationWrite(t, main, original, 0o600)
	if _, err = next.Restart("alpha", StartOptions{RetainedReleaseID: "source", ExpectedRetainedReleaseID: release.ID}); err != nil {
		t.Fatalf("return to source: %v", err)
	}
	sourcePID := assertServingFrom(source)
	selected, err = next.SelectedRuntimeReleaseID(context.Background(), "alpha")
	if err != nil || selected != "" {
		t.Fatalf("source selection=%q err=%v", selected, err)
	}

	// A replacement can build successfully, stop the old process, then fail to
	// serve. Recovery must use captured bytes rather than rebuilding that candidate.
	retainedIntegrationWrite(t, main, []byte("package main\nimport \"os\"\nfunc main() { os.Exit(27) }\n"), 0o600)
	if _, err = next.Restart("alpha", StartOptions{ForceSetup: true}); err == nil {
		t.Fatal("exiting source replacement unexpectedly served")
	}
	if process.IsPIDRunning(sourcePID) {
		t.Fatal("candidate failure did not pass the old-process stop boundary")
	}
	failedRecords, e := process.ReadScenarioRecords(home, "alpha")
	if e != nil {
		t.Fatal(e)
	}
	for _, record := range failedRecords {
		if process.IsPIDRunning(record.PID) {
			t.Fatalf("failed candidate left a serving process: %#v", record)
		}
	}
	if _, err = next.Restart("alpha", StartOptions{RetainedReleaseID: release.ID, ExpectedRetainedReleaseID: "source"}); err != nil {
		t.Fatalf("retained recovery after replacement failure: %v", err)
	}
	assertServingFrom(release.RuntimeDir)
	retainedIntegrationWrite(t, main, original, 0o600)
	if _, err = next.Restart("alpha", StartOptions{RetainedReleaseID: "source", ExpectedRetainedReleaseID: release.ID}); err != nil {
		t.Fatalf("restore source after demonstrated recovery: %v", err)
	}
	sourcePID = assertServingFrom(source)

	// A rejected comparison and a corrupted artifact must fail before stop.
	if _, err = next.Restart("alpha", StartOptions{RetainedReleaseID: release.ID, ExpectedRetainedReleaseID: release.ID}); err == nil {
		t.Fatal("stale expected release accepted")
	}
	if !process.IsPIDRunning(sourcePID) {
		t.Fatal("selection conflict stopped source process")
	}
	artifact := filepath.Join(release.RuntimeDir, "api/mock-api")
	if err = os.Chmod(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(artifact, []byte("tampered"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = next.Restart("alpha", StartOptions{RetainedReleaseID: release.ID, ExpectedRetainedReleaseID: "source"})
	if err == nil {
		t.Fatal("tampered retained artifact accepted")
	}
	if !process.IsPIDRunning(sourcePID) {
		t.Fatal("tamper rejection stopped source process")
	}
	if selected, e := next.SelectedRuntimeReleaseID(context.Background(), "alpha"); e != nil || selected != "" {
		t.Fatalf("tamper changed selection: %q %v", selected, e)
	}
	assertServingFrom(source)
}
