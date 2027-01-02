package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPortabilityMatrixReportsNoNodeTruthfully(t *testing.T) {
	decl := PortabilityDeclaration{
		SchemaVersion: 1, Condition: "cpu",
		Platforms:      []PortabilityTarget{{ID: "linux", OS: "linux", Arch: "amd64"}, {ID: "macOS", OS: "darwin", Arch: "arm64"}, {ID: "Windows", OS: "windows", Arch: "amd64"}},
		RequiredRoutes: []string{"whisper-small"},
	}
	receipts := PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{
		Condition: "cpu", Platform: "linux", Node: "host-a", OSVersion: "Linux", Arch: "amd64", Outcome: "passed", ObservedAt: "2026-12-22T00:00:00Z",
		Profiles: []ProfileSample{
			{Platform: "linux/amd64", Condition: "cpu", RouteID: "whisper-small", Phase: "cold", LatencyMs: 10, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
			{Platform: "linux/amd64", Condition: "cpu", RouteID: "whisper-small", Phase: "warm", LatencyMs: 5, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
			{Platform: "linux/amd64", Condition: "cpu", RouteID: "whisper-small", Phase: "peak", LatencyMs: 20, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
		},
	}}}
	matrix, err := BuildPortabilityMatrix(decl, receipts)
	if err != nil {
		t.Fatal(err)
	}
	if len(matrix.Rows) != 3 {
		t.Fatalf("rows = %d", len(matrix.Rows))
	}
	if matrix.Rows[0].Status != "qualified" || !matrix.Rows[0].Qualified {
		t.Fatalf("linux row = %+v", matrix.Rows[0])
	}
	for _, row := range matrix.Rows[1:] {
		if row.Status != NoNodeStatus {
			t.Fatalf("%s status = %q, want %q", row.Platform, row.Status, NoNodeStatus)
		}
		if row.Qualified {
			t.Fatalf("%s qualified without a node", row.Platform)
		}
	}
	for name, mutate := range map[string]func(*PortabilityReceipt){
		"relabel":              func(r *PortabilityReceipt) { r.Platform = "Windows" },
		"missing platform":     func(r *PortabilityReceipt) { r.Profiles[0].Platform = "" },
		"missing condition":    func(r *PortabilityReceipt) { r.Profiles[0].Condition = "" },
		"predates measurement": func(r *PortabilityReceipt) { r.ObservedAt = "2026-12-21T23:59:59Z" },
		"missing observation":  func(r *PortabilityReceipt) { r.ObservedAt = "" },
	} {
		r := receipts.Receipts[0]
		r.Profiles = append([]ProfileSample(nil), r.Profiles...)
		mutate(&r)
		got, err := BuildPortabilityMatrix(decl, PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{r}})
		if err == nil {
			for _, row := range got.Rows {
				if row.Qualified {
					t.Errorf("%s qualified %+v", name, row)
				}
			}
		}
	}
	for _, scope := range [][2]string{{"cuda", "amd64"}, {"", "amd64"}, {"cpu", "arm64"}} {
		invalid := receipts.Receipts[0]
		invalid.Condition, invalid.Arch = scope[0], scope[1]
		result, err := BuildPortabilityMatrix(decl, PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{invalid}})
		if err != nil || result.Rows[0].Qualified {
			t.Fatalf("invalid receipt scope %v: %+v %v", scope, result, err)
		}
	}
	for name, mutate := range map[string]func(*ProfileSample){
		"mixed":     func(p *ProfileSample) { p.Source = "other" },
		"untimed":   func(p *ProfileSample) { p.LatencyMs = 0 },
		"bad date":  func(p *ProfileSample) { p.MeasuredAt = "bad" },
		"duplicate": func(p *ProfileSample) { p.Phase = "cold" },
	} {
		invalid := receipts.Receipts[0]
		invalid.Profiles = append([]ProfileSample(nil), invalid.Profiles...)
		mutate(&invalid.Profiles[1])
		result, err := BuildPortabilityMatrix(decl, PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{invalid}})
		if err == nil || !strings.Contains(err.Error(), "receipt for linux route whisper-small") {
			t.Errorf("%s: %+v %v", name, result, err)
		}
	}
	// Negative control: a receipt with an empty node cannot qualify a platform.
	receipts.Receipts[0].Node = ""
	matrix2, err := BuildPortabilityMatrix(decl, receipts)
	if err != nil {
		t.Fatal(err)
	}
	if matrix2.Rows[0].Status != NoNodeStatus {
		t.Fatalf("empty node qualified: %+v", matrix2.Rows[0])
	}
	// Negative control: missing a phase cannot qualify.
	receipts.Receipts[0].Node = "host-a"
	receipts.Receipts[0].Profiles = receipts.Receipts[0].Profiles[:2]
	matrix3, err := BuildPortabilityMatrix(decl, receipts)
	if err != nil {
		t.Fatal(err)
	}
	if matrix3.Rows[0].Qualified {
		t.Fatalf("incomplete profiles qualified: %+v", matrix3.Rows[0])
	}
}

func TestPortabilityMatrixRejectsUnknownOrDuplicatePlatformReceipts(t *testing.T) {
	decl := PortabilityDeclaration{SchemaVersion: 1, Condition: "cpu", Platforms: []PortabilityTarget{{ID: "linux", OS: "linux", Arch: "amd64"}}, RequiredRoutes: []string{"r"}}
	if _, err := BuildPortabilityMatrix(decl, PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{Platform: "mars"}}}); err == nil {
		t.Fatal("undeclared platform accepted")
	}
	dup := PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{Platform: "linux"}, {Platform: "linux"}}}
	if _, err := BuildPortabilityMatrix(decl, dup); err == nil {
		t.Fatal("duplicate platform accepted")
	}
}

func TestMatrixRejectsBadRefreshBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	decl := filepath.Join(dir, "plan.json")
	receipt := filepath.Join(dir, "receipts.json")
	plan := fmt.Sprintf(`{"schema_version":1,"condition":"cpu","platforms":[{"id":"host","os":%q,"arch":%q}],"required_routes":["test"]}`, runtime.GOOS, runtime.GOARCH)
	if err := os.WriteFile(decl, []byte(plan), 0600); err != nil {
		t.Fatal(err)
	}
	const before = `{"schema_version":1,"receipts":[{"platform":"host","node":"prior"}]}`
	if err := os.WriteFile(receipt, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	for condition, want := range map[string]string{"cuda": "condition", "": "condition", "cpu": "incomplete host profiles"} {
		_, err := runMatrix([]string{"--record-linux", "--condition", condition, "--declaration", decl, "--receipts", receipt, "--db", filepath.Join(dir, "missing.db")})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("condition %q: %v", condition, err)
		}
		if got, err := os.ReadFile(receipt); err != nil || string(got) != before {
			t.Fatalf("receipt changed: %s %v", got, err)
		}
	}
}

func TestCatalogDoesNotUseLocalProbesForForeignPlatforms(t *testing.T) {
	_, err := runCatalog([]string{"--platform", "foreign/other", "--db", filepath.Join(t.TempDir(), "missing.db")})
	if err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("foreign host probes: %v", err)
	}
}
