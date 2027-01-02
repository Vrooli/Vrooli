package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestDistributionTargetsAreTheCompleteSupportedMatrix(t *testing.T) {
	want := []DistributionTarget{
		{OS: "linux", Arch: "amd64"},
		{OS: "linux", Arch: "arm64"},
		{OS: "darwin", Arch: "amd64"},
		{OS: "darwin", Arch: "arm64"},
		{OS: "windows", Arch: "amd64"},
		{OS: "windows", Arch: "arm64"},
	}
	if got := DistributionTargets(); !reflect.DeepEqual(got, want) {
		t.Fatalf("DistributionTargets() = %#v, want %#v", got, want)
	}
	if got := DistributionAssetName(DistributionTarget{OS: "windows", Arch: "arm64"}); got != "vrooli_windows_arm64.exe" {
		t.Fatalf("windows asset name = %q", got)
	}
	if got := DistributionAssetName(DistributionTarget{OS: "darwin", Arch: "amd64"}); got != "vrooli_darwin_amd64" {
		t.Fatalf("darwin asset name = %q", got)
	}
}

// The target here is linux on purpose. darwin is the one platform that must
// build WITH cgo — its Keychain adapter needs it — so darwin's build policy is
// covered separately in distribution_cgo_test.go and this test stays focused on
// fingerprint, ldflags, and env plumbing.
func TestBuildDistributionUsesCanonicalFingerprintAndCGODisabled(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "go.sum", "")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	output := filepath.Join(t.TempDir(), "vrooli_linux_arm64")

	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	var observed shell.Spec
	distributionRun = func(spec shell.Spec) error {
		observed = spec
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("fixture binary"), 0o755)
			}
		}
		t.Fatal("go build did not receive -o")
		return nil
	}

	artifact, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root:      root,
		Output:    output,
		Target:    DistributionTarget{OS: "linux", Arch: "arm64"},
		Version:   "v9.8.7",
		GitCommit: "abc123",
		BuildTime: time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("BuildDistribution: %v", err)
	}
	wantFingerprint, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprintForPaths: %v", err)
	}
	if artifact.Fingerprint != wantFingerprint {
		t.Fatalf("fingerprint = %q, want %q", artifact.Fingerprint, wantFingerprint)
	}
	if !filepath.IsAbs(observed.Name) || !strings.Contains("\n"+strings.Join(observed.Env, "\n")+"\n", "\nGOMODCACHE="+filepath.Join(observed.Dir, CapturedModuleCacheDir)+"\n") {
		t.Fatalf("distribution compiler did not use its pinned command/cache: name=%q dir=%q", observed.Name, observed.Dir)
	}
	if !SidecarMatches(output, wantFingerprint) {
		t.Fatal("built sidecar does not match the canonical source fingerprint")
	}
	receipt, err := ReadExecutableBuildReceipt(output)
	if err != nil {
		t.Fatalf("ReadExecutableBuildReceipt: %v", err)
	}
	if receipt.Context.GOOS != "linux" || receipt.Context.GOARCH != "arm64" || receipt.Context.CGOEnabled != "0" {
		t.Fatalf("distribution receipt context = %s/%s CGO=%s", receipt.Context.GOOS, receipt.Context.GOARCH, receipt.Context.CGOEnabled)
	}
	if receipt.Version != BuildReceiptVersion || !isSHA256(receipt.Context.RuntimeHomeSnapshotDigest) {
		t.Fatalf("distribution receipt omitted v%d runtime-home authority: version=%d digest=%q", BuildReceiptVersion, receipt.Version, receipt.Context.RuntimeHomeSnapshotDigest)
	}
	if artifact.ContextFingerprint != receipt.ContextFingerprint || !SidecarMatchesExecutableBuildReceipt(output, receipt) {
		t.Fatal("distribution artifact and its sidecar did not preserve the same context receipt")
	}
	joinedEnv := strings.Join(observed.Env, "\n")
	for _, want := range []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=arm64"} {
		if !strings.Contains(joinedEnv, want) {
			t.Fatalf("build environment missing %q", want)
		}
	}
	joinedArgs := strings.Join(observed.Args, " ")
	for _, want := range []string{"./cmd/vrooli", "main.vrooliVersion=9.8.7", "internal/buildinfo.Fingerprint=" + wantFingerprint, "internal/buildinfo.BuildContextFingerprint=" + receipt.ContextFingerprint} {
		if !strings.Contains(joinedArgs, want) {
			t.Fatalf("build args missing %q: %s", want, joinedArgs)
		}
	}
}

func TestBuildDistributionPinsGOENVAcrossReceiptAndCompiler(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "go.sum", "")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	config := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(config, []byte("GOEXPERIMENT=fieldtrack\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", config)
	t.Setenv("GOEXPERIMENT", "")
	const receiptSetting = "fieldtrack"
	const changedSetting = "noloopvar"

	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	moduleSource := goEnvSetting(t, "go", t.TempDir(), os.Environ(), "GOPROXY")
	var pinnedSetting string
	var observedContext string
	distributionRun = func(spec shell.Spec) error {
		pinnedPath := explicitEnvironmentValue(spec.Env, false, "GOENV")
		if pinnedPath == "" || pinnedPath == "off" || pinnedPath == config {
			t.Fatalf("distribution compiler GOENV = %q, want copied pinned file", pinnedPath)
		}
		if err := os.WriteFile(config, []byte("GOEXPERIMENT="+changedSetting+"\n"), 0o600); err != nil {
			return err
		}
		pinnedSetting = goEnvSetting(t, spec.Name, spec.Dir, spec.Env, "GOEXPERIMENT")
		// As in a self-rebuild: the compile may fetch nothing, and the receipt
		// names this computer's own module source.
		if source := goEnvSetting(t, spec.Name, spec.Dir, spec.Env, "GOPROXY"); source != "off" {
			t.Fatalf("distribution compiler may fetch modules from %q", source)
		}
		var buildFlags []string
		for i := 1; i < len(spec.Args) && spec.Args[i] != "-ldflags"; i++ {
			buildFlags = append(buildFlags, spec.Args[i])
		}
		context, err := ResolveGoBuildContext(GoBuildContextOptions{
			Context: context.Background(), Root: spec.Dir, GoCommand: spec.Name,
			Environment: replaceEnvironmentValue(spec.Env, "GOPROXY", moduleSource), Target: "./cmd/vrooli", BuildFlags: buildFlags,
			IncludeRuntimeHomeAuthority: true,
		})
		if err != nil {
			return fmt.Errorf("resolve compiler-side build context: %w", err)
		}
		observedContext, err = context.Fingerprint()
		if err != nil {
			return err
		}
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("fixture binary"), 0o755)
			}
		}
		return errors.New("go build did not receive -o")
	}
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	artifact, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	})
	if err != nil {
		t.Fatalf("BuildDistribution: %v", err)
	}
	if pinnedSetting != receiptSetting {
		t.Fatalf("compiler effective GOFLAGS = %q after live config mutation, want receipt value %q", pinnedSetting, receiptSetting)
	}
	receipt, err := ReadExecutableBuildReceipt(output)
	if err != nil {
		t.Fatal(err)
	}
	if observedContext != receipt.ContextFingerprint || receipt.ContextFingerprint != artifact.ContextFingerprint {
		t.Fatalf("compiler/published/artifact context identities = %s/%s/%s", observedContext, receipt.ContextFingerprint, artifact.ContextFingerprint)
	}
}

func TestBuildDistributionRejectsUnsupportedTargetBeforeBuilding(t *testing.T) {
	_, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: t.TempDir(), Output: filepath.Join(t.TempDir(), "vrooli"),
		Target: DistributionTarget{OS: "plan9", Arch: "amd64"},
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported distribution target") {
		t.Fatalf("error = %v, want unsupported target", err)
	}
}

func TestBuildDistributionCannotReplaceCanonicalServingRoot(t *testing.T) {
	home := t.TempDir()
	originalHome := homeDirFn
	homeDirFn = func() (string, error) { return home, nil }
	t.Cleanup(func() { homeDirFn = originalHome })
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(bin, "vrooli")
	want := map[string][]byte{
		destination:                            []byte("serving executable"),
		destination + ".fp":                    []byte("serving source receipt"),
		VersionedBuildReceiptPath(destination): []byte("serving context receipt"),
	}
	for path, data := range want {
		if err := os.WriteFile(path, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	compilerCalls := 0
	distributionRun = func(shell.Spec) error {
		compilerCalls++
		return nil
	}
	_, err = BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: t.TempDir(), Output: destination,
		Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot replace the canonical serving root") {
		t.Fatalf("distribution output was not rejected: %v", err)
	}
	if compilerCalls != 0 {
		t.Fatalf("distribution compiler ran %d times for canonical serving root", compilerCalls)
	}
	for path, expected := range want {
		got, readErr := os.ReadFile(path)
		if readErr != nil || string(got) != string(expected) {
			t.Fatalf("canonical root bundle file %s changed: %q (%v)", path, got, readErr)
		}
	}
}

func TestTransferredSidecarIsFreshAcrossRootsAndClockSkew(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	for _, root := range []string{rootA, rootB} {
		writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
		writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
		writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
		writeTestFile(t, root, "packages/cli-core/cliutil/launch.go", "package cliutil\n")
		writeTestFile(t, root, "go.mod", "module example.test/transferred\n")
		writeTestFile(t, root, "go.sum", "")
	}
	targets := FingerprintTargetsForExecutable("vrooli")
	fingerprintA, err := ComputeSourceFingerprintForPaths(rootA, targets...)
	if err != nil {
		t.Fatalf("fingerprint root A: %v", err)
	}
	fingerprintB, err := ComputeSourceFingerprintForPaths(rootB, targets...)
	if err != nil {
		t.Fatalf("fingerprint root B: %v", err)
	}
	if fingerprintA != fingerprintB {
		t.Fatalf("identical trees at different roots differ: %s != %s", fingerprintA, fingerprintB)
	}

	binary := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(binary, []byte("transferred binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(binary, future, future); err != nil {
		t.Fatal(err)
	}
	if err := WriteSidecarFingerprint(binary, fingerprintA); err != nil {
		t.Fatalf("WriteSidecarFingerprint: %v", err)
	}
	if !SidecarMatches(binary, fingerprintB) {
		t.Fatal("transferred sidecar should be fresh for an identical tree at another root")
	}
	originalExecutablePathFn := executablePathFn
	originalEmbeddedFingerprint := Fingerprint
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
		Fingerprint = originalEmbeddedFingerprint
	})
	executablePathFn = func() (string, error) { return binary, nil }
	Fingerprint = "unknown"
	t.Setenv(SourceRootEnvVar, rootB)
	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness for transferred tree: %v", err)
	}
	if status.Stale {
		t.Fatalf("transferred binary should not request a rebuild: %#v", status)
	}

	writeTestFile(t, rootB, "internal/buildinfo/buildinfo.go", "package buildinfo\n// mutated\n")
	mutated, err := ComputeSourceFingerprintForPaths(rootB, targets...)
	if err != nil {
		t.Fatalf("mutated fingerprint: %v", err)
	}
	if mutated == fingerprintA {
		t.Fatal("mutating the transferred tree did not change its fingerprint")
	}
	if SidecarMatches(binary, mutated) {
		t.Fatal("sidecar must be stale after source mutation")
	}
	status, err = CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness after mutation: %v", err)
	}
	if !status.Stale {
		t.Fatalf("mutated transferred tree must request a rebuild: %#v", status)
	}
}
