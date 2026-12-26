package setup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestResolveLocalCLIBuildPathsResolvesOutputAgainstSourceRoot(t *testing.T) {
	root := t.TempDir()
	gotRoot, gotOutput, err := resolveLocalCLIBuildPaths(root, filepath.Join(".vrooli", "build", "vrooli"))
	if err != nil {
		t.Fatalf("resolveLocalCLIBuildPaths: %v", err)
	}
	wantOutput := filepath.Join(root, ".vrooli", "build", "vrooli")
	if gotRoot != root || gotOutput != wantOutput {
		t.Fatalf("resolved paths = (%q, %q), want (%q, %q)", gotRoot, gotOutput, root, wantOutput)
	}
}

func TestRemoveStaleLocalCLIStagesOnlyRemovesAbandonedStages(t *testing.T) {
	buildDir := t.TempDir()
	now := time.Now()
	stale := filepath.Join(buildDir, ".local-cli-interrupted")
	recent := filepath.Join(buildDir, ".local-cli-active")
	unrelated := filepath.Join(buildDir, ".other-stage")
	for _, dir := range []string{stale, recent, unrelated} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create stage %q: %v", dir, err)
		}
	}
	staleAt := now.Add(-localCLIStageStaleAfter - time.Minute)
	if err := os.Chtimes(stale, staleAt, staleAt); err != nil {
		t.Fatalf("age stale stage: %v", err)
	}
	if err := os.Chtimes(unrelated, staleAt, staleAt); err != nil {
		t.Fatalf("age unrelated directory: %v", err)
	}

	if err := removeStaleLocalCLIStages(buildDir, now); err != nil {
		t.Fatalf("removeStaleLocalCLIStages: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains or lookup failed: %v", err)
	}
	for _, dir := range []string{recent, unrelated} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("non-stale stage %q was removed: %v", dir, err)
		}
	}
}

func TestBuildProjectBinaryWithReceiptRejectsWrongTargetBeforeBuild(t *testing.T) {
	source, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	context := testGoBuildContext(source.Fingerprint())
	receipt, err := buildinfo.NewExecutableBuildReceipt(source, context)
	if err != nil {
		t.Fatal(err)
	}
	err = buildProjectBinaryWithReceipt(t.Context(), t.TempDir(), filepath.Join(t.TempDir(), "vrooli"), "./cmd/vrooli-api", receipt, "commit", "time", nil, "missing-go-command", nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "root CLI build requires") {
		t.Fatalf("wrong target error = %v, want root CLI receipt rejection", err)
	}
}

func TestLocalCLIBuildAndFreshnessResolveTheSameCompilerContext(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/root\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "vrooli-policy-runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "vrooli-policy-runner", "go.mod"), []byte("module example.test/policy-runner\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "vrooli", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	buildEnv, err := freezeGoBuildEnvironment(root, stage)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := localCLIBuildFlags(root)
	if err != nil {
		t.Fatal(err)
	}
	buildReceipt, err := localCLIReceipt(context.Background(), root, buildEnv, flags)
	if err != nil {
		t.Fatal(err)
	}
	freshnessContext, err := ComputeLocalCLIContext(root)
	if err != nil {
		t.Fatal(err)
	}
	buildFingerprint, err := buildReceipt.Context.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	freshnessFingerprint, err := freshnessContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if buildFingerprint != freshnessFingerprint {
		t.Fatalf("build context %s differs from freshness context %s", buildFingerprint, freshnessFingerprint)
	}
	contractPath := filepath.Join(root, ".vrooli", "repo-contract.json")
	contractData, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatal(err)
	}
	var contract map[string]any
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatal(err)
	}
	runtimeHome := contract["runtime_home"].(map[string]any)
	entries := runtimeHome["entries"].(map[string]any)
	entries["artifacts"].(map[string]any)["path"] = "runtime-artifacts-updated"
	contractData, err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, contractData, 0o644); err != nil {
		t.Fatal(err)
	}
	updated, err := ComputeLocalCLIContext(root)
	if err != nil {
		t.Fatal(err)
	}
	updatedFingerprint, err := updated.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if updatedFingerprint == freshnessFingerprint || updated.RuntimeHomeSnapshotDigest == freshnessContext.RuntimeHomeSnapshotDigest {
		t.Fatal("local CLI build context did not bind the linked runtime-home snapshot")
	}
}

func testGoBuildContext(inputFingerprint string) buildinfo.GoBuildContext {
	digest := strings.Repeat("b", 64)
	return buildinfo.GoBuildContext{
		Target:                    "./cmd/vrooli",
		GOOS:                      "linux",
		GOARCH:                    "amd64",
		CGOEnabled:                "0",
		GoVersion:                 "go-test",
		BuildFlagsDigest:          digest,
		GoEnvironmentDigest:       digest,
		OverlayDigest:             digest,
		ModuleAuthorityDigest:     digest,
		RuntimeHomeSnapshotDigest: digest,
		CompilerInputsFingerprint: inputFingerprint,
		CompilerInputTargets:      []string{"example.test/root/cmd/vrooli"},
		CompilerInputFileCount:    1,
	}
}

func TestRunLocalCLICompilerSuppressesSuccessfulOutput(t *testing.T) {
	err := runLocalCLICompiler(func(stdout, stderr io.Writer) error {
		_, _ = io.WriteString(stdout, "go build succeeded\n")
		_, _ = io.WriteString(stderr, "warning that is not actionable\n")
		return nil
	})
	if err != nil {
		t.Fatalf("runLocalCLICompiler returned error: %v", err)
	}
}

func TestRunLocalCLICompilerReturnsBoundedCauseOnFailure(t *testing.T) {
	const cause = "cannot use x (variable of type string) as int"
	err := runLocalCLICompiler(func(stdout, stderr io.Writer) error {
		_, _ = io.WriteString(stdout, strings.Repeat("early compiler noise\n", 3000))
		_, _ = io.WriteString(stderr, cause+"\n")
		return errors.New("exit status 1")
	})
	if err == nil {
		t.Fatal("failed compiler returned nil")
	}
	if !strings.Contains(err.Error(), cause) {
		t.Fatalf("build failure lost the compiler cause: %v", err)
	}
	if len(err.Error()) > localCLICompilerDiagnosticLimit+256 {
		t.Fatalf("compiler diagnostic was not bounded: %d bytes", len(err.Error()))
	}
	if strings.Contains(err.Error(), "\n") {
		t.Fatalf("compiler error was not rendered as one refresh-safe line: %q", err)
	}
}

func TestRunLocalCLICompilerUsesFallbackWhenFailureHasNoOutput(t *testing.T) {
	err := runLocalCLICompiler(func(io.Writer, io.Writer) error { return errors.New("exit status 1") })
	if err == nil || !strings.Contains(err.Error(), "compiler produced no diagnostic output") {
		t.Fatalf("empty diagnostic fallback = %v", err)
	}
}

func TestBuildLocalCLIPublishesCapturedModuleCacheDespitePostSnapshotMutation(t *testing.T) {
	root := newLocalCLIFixture(t, true)
	cache := t.TempDir()
	proxy := t.TempDir()
	writeFixtureModuleProxy(t, proxy)
	t.Setenv("GOMODCACHE", cache)
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GOSUMDB", "off")
	cmd := exec.Command("go", "mod", "download", "example.com/dep@v1.0.0")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("prepare fixture module cache: %v: %s", err, output)
	}
	t.Cleanup(func() { makeFixtureTreeWritable(cache) })

	moduleFile := filepath.Join(cache, "example.com", "dep@v1.0.0", "value.go")
	if _, err := os.Stat(moduleFile); err != nil {
		t.Fatalf("module cache fixture was not unpacked: %v", err)
	}
	if err := os.Chmod(filepath.Dir(moduleFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(moduleFile, 0o644); err != nil {
		t.Fatal(err)
	}
	const outputValue = "captured-module-value"
	const liveMutation = "live-cache-mutated-during-build"
	if err := os.WriteFile(moduleFile, []byte("package dep\nconst Value = \""+outputValue+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	originalBuild := buildLocalCLIProjectBinary
	t.Cleanup(func() { buildLocalCLIProjectBinary = originalBuild })
	var observedCache string
	buildLocalCLIProjectBinary = func(_ context.Context, root, outputPath, target string, receipt buildinfo.ExecutableBuildReceipt, commit, builtAt string, env []string, goCommand string, flags []string, stdout, stderr io.Writer) error {
		observedCache = envValue(env, "GOMODCACHE")
		capturedPath := filepath.Join(observedCache, "example.com", "dep@v1.0.0", "value.go")
		captured, err := os.ReadFile(capturedPath)
		if err != nil {
			return fmt.Errorf("read captured module source: %w", err)
		}
		if !strings.Contains(string(captured), outputValue) {
			return fmt.Errorf("captured module source = %q, want pre-mutation value", captured)
		}
		if err := os.WriteFile(moduleFile, []byte("package dep\nconst Value = \""+liveMutation+"\"\n"), 0o644); err != nil {
			return err
		}
		return os.WriteFile(outputPath, []byte("built:"+outputValue), 0o755)
	}
	output := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(output, []byte("previous-build"), 0o755); err != nil {
		t.Fatal(err)
	}
	priorSidecar := []byte("prior-fingerprint\n")
	priorReceipt := []byte("prior-context-receipt\n")
	if err := os.WriteFile(output+".fp", priorSidecar, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(buildinfo.VersionedBuildReceiptPath(output), priorReceipt, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := BuildLocalCLI(context.Background(), root, output); err != nil {
		t.Fatalf("BuildLocalCLI rejected an edit made after snapshot capture: %v", err)
	}
	if observedCache == cache || filepath.Base(observedCache) != buildinfo.CapturedModuleCacheDir {
		t.Fatalf("compiler received GOMODCACHE %q, want the captured module cache", observedCache)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "built:"+outputValue {
		t.Fatalf("published binary = %q (%v), want output from the captured snapshot", got, err)
	}
	if got, err := os.ReadFile(output + ".fp"); err != nil || string(got) == string(priorSidecar) {
		t.Fatalf("published sidecar = %q (%v), want captured build receipt", got, err)
	}
	if got, err := os.ReadFile(buildinfo.VersionedBuildReceiptPath(output)); err != nil || string(got) == string(priorReceipt) {
		t.Fatalf("published build receipt = %q (%v), want captured build receipt", got, err)
	}
}

func TestBuildLocalCLIRejectsPersistentGOENVMutationDuringCompilerExecution(t *testing.T) {
	root := newLocalCLIFixture(t, false)
	config := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(config, []byte("GOEXPERIMENT=fieldtrack\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", config)
	t.Setenv("GOEXPERIMENT", "")
	output := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(output, []byte("previous-valid-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output+".fp", []byte("previous-source-fingerprint\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalBuild := buildLocalCLIProjectBinary
	t.Cleanup(func() { buildLocalCLIProjectBinary = originalBuild })
	buildLocalCLIProjectBinary = func(_ context.Context, _ string, outputPath, _ string, _ buildinfo.ExecutableBuildReceipt, _, _ string, _ []string, _ string, _ []string, _, _ io.Writer) error {
		if err := os.WriteFile(config, []byte("GOEXPERIMENT=noloopvar\n"), 0o600); err != nil {
			return err
		}
		return os.WriteFile(outputPath, []byte("compiled-with-captured-goenv"), 0o755)
	}
	err := BuildLocalCLI(context.Background(), root, output)
	if err == nil || !strings.Contains(err.Error(), "persistent Go configuration changed during compilation") {
		t.Fatalf("BuildLocalCLI GOENV mutation error = %v, want fail-closed persistent-config drift", err)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous-valid-binary" {
		t.Fatalf("prior binary = %q (%v), want preserved after GOENV drift", got, err)
	}
	if got, err := os.ReadFile(output + ".fp"); err != nil || string(got) != "previous-source-fingerprint\n" {
		t.Fatalf("prior fingerprint sidecar = %q (%v), want preserved after GOENV drift", got, err)
	}
}

func TestBuildLocalCLIAndFreshnessAgreeThroughVrooliGoLauncher(t *testing.T) {
	root := newLocalCLIFixture(t, false)
	goRootOutput, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("resolve fixture Go installation: %v", err)
	}
	goRoot := strings.TrimSpace(string(goRootOutput))
	launcher := filepath.Join(t.TempDir(), "go")
	launcherBody := "#!/bin/sh\nDIR='" + filepath.Join(goRoot, "bin") + "'\nexport LD_LIBRARY_PATH=\"$DIR:$LD_LIBRARY_PATH\"\nexport GOROOT='" + goRoot + "'\nexec '" + filepath.Join(goRoot, "bin", "go") + "' \"$@\"\n"
	if err := os.WriteFile(launcher, []byte(launcherBody), 0o755); err != nil {
		t.Fatal(err)
	}
	originalLookPath := lookPathGoCommand
	lookPathGoCommand = func(name string) (string, error) {
		if name == "go" {
			return launcher, nil
		}
		return originalLookPath(name)
	}
	t.Cleanup(func() { lookPathGoCommand = originalLookPath })

	output := filepath.Join(t.TempDir(), "vrooli")
	if err := BuildLocalCLI(context.Background(), root, output); err != nil {
		t.Fatalf("build root CLI through the Vrooli Go launcher contract: %v", err)
	}
	receipt, err := buildinfo.ReadExecutableBuildReceipt(output)
	if err != nil {
		t.Fatal(err)
	}
	current, err := ComputeLocalCLIContext(root)
	if err != nil {
		t.Fatalf("resolve current CLI context through launcher: %v", err)
	}
	currentFingerprint, err := current.Fingerprint()
	if err != nil || currentFingerprint != receipt.ContextFingerprint {
		t.Fatalf("built/freshness context fingerprints differ: %s != %s (%v)", receipt.ContextFingerprint, currentFingerprint, err)
	}
}

func TestCurrentRootCLIBuildAndFreshnessAgreeThroughInstalledLauncher(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("VROOLI_VERIFY_CURRENT_ROOT_CLI_BUILD"))
	if root == "" {
		t.Skip("set VROOLI_VERIFY_CURRENT_ROOT_CLI_BUILD to run the current-checkout build probe")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "vrooli")
	if err := BuildLocalCLI(context.Background(), root, output); err != nil {
		t.Fatalf("build current root CLI to isolated output: %v", err)
	}
	receipt, err := buildinfo.ReadExecutableBuildReceipt(output)
	if err != nil {
		t.Fatal(err)
	}
	current, err := ComputeLocalCLIContext(root)
	if err != nil {
		t.Fatalf("resolve current root CLI context: %v", err)
	}
	currentFingerprint, err := current.Fingerprint()
	if err != nil || currentFingerprint != receipt.ContextFingerprint {
		t.Fatalf("installed launcher build/freshness contexts differ: %s != %s (%v)", receipt.ContextFingerprint, currentFingerprint, err)
	}
	if !buildinfo.SidecarMatchesExecutableBuildReceipt(output, receipt) {
		t.Fatal("isolated current-root build has inconsistent .fp/v8 receipt bundle")
	}
}

func TestBuildLocalCLISidecarFailurePreservesPriorBundle(t *testing.T) {
	root := newLocalCLIFixture(t, false)
	output := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(output, []byte("previous-valid-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	priorSource, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	priorReceipt, err := buildinfo.NewExecutableBuildReceipt(priorSource, testGoBuildContext(priorSource.Fingerprint()))
	if err != nil {
		t.Fatal(err)
	}
	if err := buildinfo.WriteExecutableBuildReceipt(output, priorReceipt); err != nil {
		t.Fatal(err)
	}
	priorBinary, _ := os.ReadFile(output)
	priorFP, _ := os.ReadFile(output + ".fp")
	priorBuild, _ := os.ReadFile(buildinfo.VersionedBuildReceiptPath(output))
	originalBuild, originalWrite := buildLocalCLIProjectBinary, writeLocalCLIReceipt
	t.Cleanup(func() { buildLocalCLIProjectBinary, writeLocalCLIReceipt = originalBuild, originalWrite })
	buildLocalCLIProjectBinary = func(_ context.Context, _ string, outputPath, _ string, _ buildinfo.ExecutableBuildReceipt, _, _ string, _ []string, _ string, _ []string, _, _ io.Writer) error {
		return os.WriteFile(outputPath, []byte("unpublished-next-binary"), 0o755)
	}
	writeLocalCLIReceipt = func(executable string, _ buildinfo.ExecutableBuildReceipt) error {
		if err := os.WriteFile(executable+".fp", []byte("partial-new-fp"), 0o600); err != nil {
			return err
		}
		return errors.New("injected sidecar write failure")
	}
	if err := BuildLocalCLI(context.Background(), root, output); err == nil || !strings.Contains(err.Error(), "injected sidecar write failure") {
		t.Fatalf("BuildLocalCLI sidecar failure = %v", err)
	}
	for path, want := range map[string][]byte{output: priorBinary, output + ".fp": priorFP, buildinfo.VersionedBuildReceiptPath(output): priorBuild} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Fatalf("prior bundle file %s = %q (%v), want %q", path, got, err, want)
		}
	}
}

func newLocalCLIFixture(t *testing.T, withModule bool) string {
	t.Helper()
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	goMod := "module example.test/root\n\ngo 1.22\n"
	main := "package main\nfunc main() {}\n"
	if withModule {
		goMod += "\nrequire example.com/dep v1.0.0\n"
		main = "package main\nimport (\"fmt\"; \"example.com/dep\")\nfunc main() { fmt.Print(dep.Value) }\n"
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "vrooli-policy-runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "vrooli-policy-runner", "go.mod"), []byte("module example.test/policy-runner\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "vrooli", "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeFixtureModuleProxy(t *testing.T, root string) {
	t.Helper()
	versionDir := filepath.Join(root, "example.com", "dep", "@v")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"v1.0.0.info": `{"Version":"v1.0.0","Time":"2024-01-01T00:00:00Z"}`,
		"v1.0.0.mod":  "module example.com/dep\n\ngo 1.22\n",
	} {
		if err := os.WriteFile(filepath.Join(versionDir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.Create(filepath.Join(versionDir, "v1.0.0.zip"))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, data := range map[string]string{
		"example.com/dep@v1.0.0/go.mod":   "module example.com/dep\n\ngo 1.22\n",
		"example.com/dep@v1.0.0/value.go": "package dep\nconst Value = \"captured-module-value\"\n",
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func envValue(environment []string, key string) string {
	for _, entry := range environment {
		name, value, ok := strings.Cut(entry, "=")
		if ok && name == key {
			return value
		}
	}
	return ""
}

func makeFixtureTreeWritable(root string) {
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		mode := os.FileMode(0o644)
		if entry.IsDir() {
			mode = 0o755
		}
		_ = os.Chmod(path, mode)
		return nil
	})
}

func BenchmarkLocalCLIRefreshFingerprintCost(b *testing.B) {
	root := os.Getenv("VROOLI_ROOT_CLOSURE_BENCH")
	if root == "" {
		b.Skip("set VROOLI_ROOT_CLOSURE_BENCH to the checkout under measurement")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		b.Fatal(err)
	}
	targets := buildinfo.FingerprintTargetsForExecutable("vrooli")
	inputManifest, err := fingerprintInputManifest(root, targets...)
	if err != nil {
		b.Fatal(err)
	}
	broad, err := buildinfo.ComputeSourceFingerprintReport(root, buildinfo.FingerprintOptions{}, targets...)
	if err != nil {
		b.Fatal(err)
	}
	context, err := ComputeLocalCLIContext(root)
	if err != nil {
		b.Fatal(err)
	}
	contextFingerprint, err := context.Fingerprint()
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("root=%s source_fingerprint=%s context_fingerprint=%s receipt_version=%d cgo_enabled=%s runtime_home_snapshot_digest=%s broad_files=%d closure_files=%d closure_packages=%d", root, broad.Fingerprint, contextFingerprint, buildinfo.BuildReceiptVersion, context.CGOEnabled, context.RuntimeHomeSnapshotDigest, broad.MatchedFiles, context.CompilerInputFileCount, len(context.CompilerInputTargets))
	b.Run("legacy-broad-source-digest", func(b *testing.B) {
		b.ReportMetric(float64(broad.MatchedFiles), "broad-files/op")
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := buildinfo.ComputeSourceFingerprintReport(root, buildinfo.FingerprintOptions{}, targets...); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("resolved-context", func(b *testing.B) {
		b.ReportMetric(float64(context.CompilerInputFileCount), "closure-files/op")
		b.ReportMetric(float64(len(context.CompilerInputTargets)), "closure-packages/op")
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := ComputeLocalCLIContext(root); err != nil {
				b.Fatal(err)
			}
		}
	})
	final, err := buildinfo.ComputeSourceFingerprintReport(root, buildinfo.FingerprintOptions{}, targets...)
	if err != nil {
		b.Fatal(err)
	}
	if final.Fingerprint != broad.Fingerprint {
		finalManifest, manifestErr := fingerprintInputManifest(root, targets...)
		if manifestErr != nil {
			b.Fatalf("source graph changed during benchmark: before=%s after=%s; compute changed-file diagnostics: %v", broad.Fingerprint, final.Fingerprint, manifestErr)
		}
		b.Fatalf("source graph changed during benchmark: before=%s after=%s changed_inputs=%v", broad.Fingerprint, final.Fingerprint, changedFingerprintInputs(inputManifest, finalManifest))
	}
	finalContext, err := ComputeLocalCLIContext(root)
	if err != nil {
		b.Fatal(err)
	}
	finalContextFingerprint, err := finalContext.Fingerprint()
	if err != nil || finalContextFingerprint != contextFingerprint {
		b.Fatalf("compiler context changed during benchmark: before=%s (%+v) after=%s (%+v) err=%v", contextFingerprint, context, finalContextFingerprint, finalContext, err)
	}
}

func fingerprintInputManifest(root string, targets ...string) (map[string]string, error) {
	paths, err := buildinfo.CompilerInputPaths(root, targets...)
	if err != nil {
		return nil, err
	}
	manifest := make(map[string]string, len(paths)+2)
	for _, relative := range paths {
		path := filepath.Join(root, filepath.FromSlash(relative))
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read fingerprint input %s: %w", relative, err)
		}
		sum := sha256.Sum256(data)
		manifest[relative] = fmt.Sprintf("%d:%s", len(data), hex.EncodeToString(sum[:]))
	}
	report, err := buildinfo.ComputeSourceFingerprintReport(root, buildinfo.FingerprintOptions{}, targets...)
	if err != nil {
		return nil, err
	}
	manifest["<runtime-home-snapshot>"] = report.RuntimeHomeSnapshotDigest
	manifest["<build-flag-policy>"] = report.BuildFlagPolicyDigest
	return manifest, nil
}

func changedFingerprintInputs(before, after map[string]string) []string {
	changed := make([]string, 0)
	for path, digest := range before {
		if after[path] != digest {
			changed = append(changed, path)
		}
	}
	for path := range after {
		if _, exists := before[path]; !exists {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	return changed
}

func TestCanceledLocalCLICompilerDoesNotPublish(t *testing.T) {
	root := newLocalCLIFixture(t, false)
	output := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(output, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := buildLocalCLIProjectBinary
	t.Cleanup(func() { buildLocalCLIProjectBinary = original })
	buildLocalCLIProjectBinary = func(buildCtx context.Context, _ string, outputPath string, _ string, _ buildinfo.ExecutableBuildReceipt, _, _ string, _ []string, _ string, _ []string, _, _ io.Writer) error {
		cancel()
		if buildCtx.Err() == nil {
			t.Fatal("compiler ignored cancellation")
		}
		return os.WriteFile(outputPath, []byte("obsolete"), 0755)
	}
	if err := BuildLocalCLI(ctx, root, output); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled build returned %v", err)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous" {
		t.Fatalf("previous image lost: %q, %v", got, err)
	}
}
