package buildinfo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextSidecarRemainsFreshWhenOnlyLegacyBroadSourceChanges(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "internal/unrelated/noise.go", "package unrelated\nconst Value = 1\n")
	source, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	options := GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-trimpath", "-buildvcs=false"}, IncludeRuntimeHomeAuthority: true,
	}
	context, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := NewExecutableBuildReceipt(source, context)
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(executable, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(executable, receipt); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "internal/unrelated/noise.go", "package unrelated\nconst Value = 2\n")
	currentSource, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	currentContext, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	if currentSource.Fingerprint() == source.Fingerprint() {
		t.Fatal("fixture edit did not change the legacy .fp digest")
	}
	currentContextFingerprint, err := currentContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if currentContextFingerprint != receipt.ContextFingerprint {
		t.Fatal("unrelated source edit changed the executable compiler context")
	}
	if !SidecarMatchesExecutableBuildContext(executable, "vrooli", currentContext) {
		t.Fatal("context sidecar rejected an executable whose compiler closure is still current")
	}
}

func TestContextFreshnessDoesNotDependOnLegacySourceSidecar(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(executable, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	source, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	context := GoBuildContext{
		Target:                    "./cmd/vrooli",
		GOOS:                      "linux",
		GOARCH:                    "amd64",
		CGOEnabled:                "0",
		GoVersion:                 "go-test",
		BuildFlagsDigest:          strings.Repeat("d", 64),
		GoEnvironmentDigest:       strings.Repeat("d", 64),
		OverlayDigest:             strings.Repeat("d", 64),
		ModuleAuthorityDigest:     strings.Repeat("d", 64),
		RuntimeHomeSnapshotDigest: strings.Repeat("a", 64),
		CompilerInputsFingerprint: strings.Repeat("e", 64),
		CompilerInputTargets:      []string{"example.test/root/cmd/vrooli"},
		CompilerInputFileCount:    3,
	}
	receipt, err := NewExecutableBuildReceipt(source, context)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(executable, receipt); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(executable + ".fp"); err != nil {
		t.Fatal(err)
	}
	if !SidecarMatchesExecutableBuildContext(executable, "vrooli", context) {
		t.Fatal("valid versioned context receipt was rejected because legacy .fp was absent")
	}
	if err := os.WriteFile(executable+".fp", []byte(strings.Repeat("f", 64)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SidecarMatchesExecutableBuildContext(executable, "vrooli", context) {
		t.Fatal("valid versioned context receipt was rejected because legacy .fp disagreed")
	}
}

func TestVersionedBuildReceiptPreservesLegacyFingerprintSidecarAndRequiresV3(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(executable, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	source, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	context := GoBuildContext{
		Target:                    "./cmd/vrooli",
		GOOS:                      "linux",
		GOARCH:                    "amd64",
		CGOEnabled:                "0",
		GoVersion:                 "go-test",
		BuildFlagsDigest:          strings.Repeat("d", 64),
		GoEnvironmentDigest:       strings.Repeat("d", 64),
		OverlayDigest:             strings.Repeat("d", 64),
		ModuleAuthorityDigest:     strings.Repeat("d", 64),
		RuntimeHomeSnapshotDigest: strings.Repeat("a", 64),
		CompilerInputsFingerprint: strings.Repeat("e", 64),
		CompilerInputTargets:      []string{"example.test/root/cmd/vrooli"},
		CompilerInputFileCount:    3,
	}
	receipt, err := NewExecutableBuildReceipt(source, context)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSidecarFingerprint(executable, source.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if SidecarMatchesExecutableBuildReceipt(executable, receipt) {
		t.Fatal("legacy source-only sidecar was accepted as a context receipt")
	}
	if err := WriteExecutableBuildReceipt(executable, receipt); err != nil {
		t.Fatal(err)
	}
	if !SidecarMatches(executable, source.Fingerprint()) || !SidecarMatchesExecutableBuildReceipt(executable, receipt) {
		t.Fatal("versioned receipt did not preserve the legacy source sidecar")
	}
	changedContext := context
	changedContext.CompilerInputsFingerprint = strings.Repeat("f", 64)
	changedReceipt, err := NewExecutableBuildReceipt(source, changedContext)
	if err != nil {
		t.Fatal(err)
	}
	if SidecarMatchesExecutableBuildReceipt(executable, changedReceipt) {
		t.Fatal("context receipt matched changed compiler inputs")
	}
}

func TestReadRejectsPriorV2ThroughV6ReceiptsAndRequiresOneTimeRefresh(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(executable, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	legacySource, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	legacyContext := GoBuildContext{
		Target: "./cmd/vrooli", GOOS: "linux", GOARCH: "amd64", CGOEnabled: "0", GoVersion: "go-test",
		BuildFlagsDigest: strings.Repeat("d", 64), GoEnvironmentDigest: strings.Repeat("d", 64),
		OverlayDigest: strings.Repeat("d", 64), ModuleAuthorityDigest: strings.Repeat("d", 64),
		CompilerInputsFingerprint: legacySource.Fingerprint(), CompilerInputTargets: []string{"cmd/vrooli", "internal"},
	}
	legacyV2 := ExecutableBuildReceipt{
		Version: 2, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: legacyContext, ContextFingerprint: strings.Repeat("e", 64),
	}
	previousContext := GoBuildContext{
		Target: "./cmd/vrooli", GOOS: "linux", GOARCH: "amd64", CGOEnabled: "0", GoVersion: "go-test",
		BuildFlagsDigest: strings.Repeat("d", 64), GoEnvironmentDigest: strings.Repeat("d", 64),
		OverlayDigest: strings.Repeat("d", 64), ModuleAuthorityDigest: strings.Repeat("d", 64),
		RuntimeHomeSnapshotDigest: strings.Repeat("a", 64), CompilerInputsFingerprint: strings.Repeat("b", 64),
		CompilerInputTargets: []string{"cmd/vrooli", "internal"}, CompilerInputFileCount: 3,
	}
	previousContextFingerprint, err := previousContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	legacyV3 := ExecutableBuildReceipt{
		Version: 3, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: previousContext, ContextFingerprint: previousContextFingerprint,
	}
	legacyV4 := ExecutableBuildReceipt{
		Version: 4, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: previousContext, ContextFingerprint: previousContextFingerprint,
	}
	legacyV5 := ExecutableBuildReceipt{
		Version: 5, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: previousContext, ContextFingerprint: previousContextFingerprint,
	}
	legacyV6 := ExecutableBuildReceipt{
		Version: 6, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: previousContext, ContextFingerprint: previousContextFingerprint,
	}
	legacyV7 := ExecutableBuildReceipt{
		Version: 7, Executable: "vrooli", SourceFingerprint: legacySource.Fingerprint(),
		Context: previousContext, ContextFingerprint: previousContextFingerprint,
	}
	if err := WriteSidecarFingerprint(executable, legacySource.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	for _, legacy := range []ExecutableBuildReceipt{legacyV2, legacyV3, legacyV4, legacyV5, legacyV6, legacyV7} {
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(VersionedBuildReceiptPath(executable), data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadExecutableBuildReceipt(executable); err == nil {
			t.Fatalf("v%d build receipt was accepted by v%d contract", legacy.Version, BuildReceiptVersion)
		}
	}
	if !SidecarMatches(executable, legacySource.Fingerprint()) {
		t.Fatal("migrating an older context receipt changed its legacy .fp sidecar")
	}
}
