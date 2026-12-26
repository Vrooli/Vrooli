package main

import "testing"

func TestPortabilityMatrixReportsNoNodeTruthfully(t *testing.T) {
	decl := PortabilityDeclaration{
		SchemaVersion: 1, Condition: "cpu",
		Platforms:      []PortabilityTarget{{ID: "linux", OS: "linux", Arch: "amd64"}, {ID: "macOS", OS: "darwin", Arch: "arm64"}, {ID: "Windows", OS: "windows", Arch: "amd64"}},
		RequiredRoutes: []string{"whisper-small"},
	}
	receipts := PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{
		Platform: "linux", Node: "host-a", OSVersion: "Linux", Arch: "amd64", Outcome: "passed", ObservedAt: "2026-12-22T00:00:00Z",
		Profiles: []ProfileSample{
			{RouteID: "whisper-small", Phase: "cold", LatencyMs: 10, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
			{RouteID: "whisper-small", Phase: "warm", LatencyMs: 5, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
			{RouteID: "whisper-small", Phase: "peak", LatencyMs: 20, Source: "measure", MeasuredAt: "2026-12-22T00:00:00Z"},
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
	decl := PortabilityDeclaration{SchemaVersion: 1, Platforms: []PortabilityTarget{{ID: "linux", OS: "linux", Arch: "amd64"}}, RequiredRoutes: []string{"r"}}
	if _, err := BuildPortabilityMatrix(decl, PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{Platform: "mars"}}}); err == nil {
		t.Fatal("undeclared platform accepted")
	}
	dup := PortabilityReceiptFile{SchemaVersion: 1, Receipts: []PortabilityReceipt{{Platform: "linux"}, {Platform: "linux"}}}
	if _, err := BuildPortabilityMatrix(decl, dup); err == nil {
		t.Fatal("duplicate platform accepted")
	}
}
