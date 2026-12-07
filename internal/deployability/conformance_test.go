package deployability

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestVetStyleDiagnosticsSeparateLoadFailuresFromWarnings(t *testing.T) {
	for _, testCase := range []struct {
		name string
		out  string
		want bool
	}{
		{name: "module housekeeping", out: "go: updates to go.mod needed; to update it:\n\tgo mod tidy", want: true},
		{name: "vet analyzer", out: "./main.go: fmt.Println arg list ends with redundant newline", want: true},
		{name: "compile failure", out: "vet: ./main_test.go: undefined: healthHandler", want: false},
		{name: "type failure", out: "./main_test.go: unknown field Scenario in struct literal", want: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isVetStyleDiagnostic(testCase.out); got != testCase.want {
				t.Fatalf("isVetStyleDiagnostic(%q) = %t, want %t", testCase.out, got, testCase.want)
			}
		})
	}
}

func TestConformanceOutputBoundsDiagnosticsAndKeepsClassification(t *testing.T) {
	output := &conformanceOutput{check: vetDiagnosticCheck{markers: conformanceFailureMarkers[:]}}
	leading := strings.Repeat("a", conformanceDiagnosticBytes)
	middle := strings.Repeat("m", conformanceDiagnosticBytes+10)
	trailing := strings.Repeat("z", conformanceDiagnosticBytes)
	input := []byte(leading + middle + "unknown field" + trailing)
	_, _ = output.Write(input)

	message := output.message()
	if len(message) > 2*conformanceDiagnosticBytes+100 {
		t.Fatalf("diagnostic retained %d bytes, want bounded output", len(message))
	}
	if !strings.HasPrefix(message, leading) || !strings.HasSuffix(message, trailing) {
		t.Fatalf("diagnostic lost leading or trailing context")
	}
	if !strings.Contains(message, "diagnostic truncated") || !strings.Contains(message, strconv.Itoa(len(input))+" total bytes") {
		t.Fatalf("diagnostic omitted its truncation marker and byte count: %q", message)
	}
	if output.isVetStyle() {
		t.Fatal("load failure in omitted middle was reclassified as a warning")
	}
}

func TestConformanceOutputPreservesUTF8AcrossWrites(t *testing.T) {
	output := &conformanceOutput{check: vetDiagnosticCheck{markers: conformanceFailureMarkers[:]}}
	_, _ = output.Write([]byte("diagnostic: \xe2"))
	_, _ = output.Write([]byte("\x82\xac"))
	if got := output.message(); got != "diagnostic: €" {
		t.Fatalf("message = %q, want complete UTF-8 diagnostic", got)
	}
}

func TestDiscoverConformanceTargetsCoversAuthoredClaimsWithoutCountPinning(t *testing.T) {
	root := t.TempDir()
	writeRepoContract(t, root)
	writeConformanceFile(t, root, ".vrooli/capability-vocabulary.json", `{ "capabilities": [] }`)
	writeConformanceFile(t, root, "go.mod", "module fixture\n\ngo 1.23\n")
	writeConformanceFile(t, root, "internal/tools/honest/tool.json", `{ "platforms": ["linux"] }`)
	writeConformanceFile(t, root, "internal/safeguards/control/safeguard.json", `{ "platforms": ["linux", "windows"] }`)
	writeConformanceFile(t, root, "scenarios/example/.vrooli/service.json", `{}`)
	writeConformanceFile(t, root, "scenarios/example/api/go.mod", "module runtime\n\ngo 1.23\n")
	writeConformanceFile(t, root, "scenarios/example/docs/evidence/go.mod", "module archived-docs\n\ngo 1.23\n")
	writeConformanceFile(t, root, "docs/go.mod", "module documentation-fixtures\n\ngo 1.23\n")
	writeConformanceFile(t, root, "docs/research/manifest.json", `{ "contract": { "team": "research" } }`)
	writeConformanceFile(t, root, "docs/research/go.mod", "module team-documentation-fixtures\n\ngo 1.23\n")
	targets, err := DiscoverConformanceTargets(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]int{}
	for _, target := range targets {
		modules[target.CodeRoot]++
	}
	if len(modules) != 2 || modules["."] != 6 || modules[filepath.Join("scenarios", "example", "api")] != 6 {
		t.Fatalf("discovered module cells %v; want repository and scenario API modules, six cells each", modules)
	}
}

func TestFilterConformanceModuleKeepsAllSixCellsAndRejectsInvalidPaths(t *testing.T) {
	targets := []ConformanceTarget{
		{CodeRoot: ".", OS: HostOSLinux, Architecture: "amd64"},
		{CodeRoot: ".", OS: HostOSLinux, Architecture: "arm64"},
		{CodeRoot: ".", OS: HostOSMacOS, Architecture: "amd64"},
		{CodeRoot: ".", OS: HostOSMacOS, Architecture: "arm64"},
		{CodeRoot: ".", OS: HostOSWindows, Architecture: "amd64"},
		{CodeRoot: ".", OS: HostOSWindows, Architecture: "arm64"},
		{CodeRoot: "packages/platform-go", OS: HostOSLinux, Architecture: "amd64"},
	}
	selected, err := filterConformanceModule(targets, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != len(conformancePlatforms) {
		t.Fatalf("selected %d cells, want all %d cells", len(selected), len(conformancePlatforms))
	}
	selectedCells := make(map[string]struct{}, len(selected))
	for _, target := range selected {
		if target.CodeRoot != "." {
			t.Fatalf("selected unrelated module: %+v", target)
		}
		selectedCells[string(target.OS)+"/"+target.Architecture] = struct{}{}
	}
	if len(selectedCells) != len(conformancePlatforms) {
		t.Fatalf("selected cells contain duplicates: %+v", selectedCells)
	}
	for _, platform := range conformancePlatforms {
		key := platform.hostOS + "/" + platform.architecture
		if _, ok := selectedCells[key]; !ok {
			t.Errorf("selected cells omitted %s", key)
		}
	}
	for _, invalid := range []string{"", "../internal/setup", "/tmp/internal/setup", "internal/setup", "missing/module"} {
		if _, err := filterConformanceModule(targets, invalid); err == nil {
			t.Errorf("filterConformanceModule(%q) succeeded", invalid)
		}
	}
}

func TestCheckRepositoryNamesCompilerFailureByManifestAndOS(t *testing.T) {
	root := t.TempDir()
	writeRepoContract(t, root)
	writeConformanceFile(t, root, "go.mod", "module fixture\n\ngo 1.23\n")
	writeConformanceFile(t, root, "internal/safeguards/linux-only/safeguard.json", `{ "platforms": ["windows"] }`)
	writeConformanceFile(t, root, "internal/safeguards/linux-only/linux_only.go", "//go:build linux\n\npackage linuxonly\n\nvar undefinedOnWindows = 1\n")
	writeConformanceFile(t, root, "internal/safeguards/linux-only/platform.go", "package linuxonly\n\nvar _ = undefinedOnWindows\n")
	var progress strings.Builder
	report, err := CheckRepository(context.Background(), root, &progress)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 4 {
		t.Fatalf("got %d findings, want every non-Linux/architecture compiler failure: %+v", len(report.Findings), report.Findings)
	}
	for _, finding := range report.Findings {
		if finding.ManifestPath != "go.mod" {
			t.Fatalf("finding does not identify the module: %+v", finding)
		}
		if finding.OS != HostOSWindows && finding.OS != HostOSMacOS {
			t.Fatalf("unexpected compiler target: %+v", finding)
		}
		if !strings.Contains(finding.Message, "GOOS=") {
			t.Fatalf("finding does not include compiler target: %q", finding.Message)
		}
	}
	if !strings.Contains(progress.String(), "checking 1 modules across 6 target cells") || !strings.Contains(progress.String(), "checked 6/6 target cells") {
		t.Fatalf("progress did not report bounded start and completion: %q", progress.String())
	}
}

func TestCheckRepositoryStopsBeforeDiscoveryWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckRepository(ctx, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("CheckRepository error = %v, want context canceled", err)
	}
}

func writeRepoContract(t *testing.T, root string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		data, readErr := os.ReadFile(filepath.Join(wd, ".vrooli", "repo-contract.json"))
		if readErr == nil {
			writeConformanceFile(t, root, ".vrooli/repo-contract.json", string(data))
			return
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			t.Fatalf("locate repository contract: %v", readErr)
		}
		wd = parent
	}
}

func writeConformanceFile(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
