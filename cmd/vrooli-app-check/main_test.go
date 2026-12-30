package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/vrooli/vrooli/internal/apppackage"
	"github.com/vrooli/vrooli/internal/hostreq"
)

func TestWorkerPreflightModePrintsQueryableDeveloperOnlyPlan(t *testing.T) {
	for run := 0; run < 2; run++ {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		original := os.Stdout
		os.Stdout = writer
		execErr := execute(context.Background(), []string{"worker-preflight", "--windows-sandbox", `C:\Windows\System32\wsb.exe`})
		os.Stdout = original
		_ = writer.Close()
		raw, readErr := io.ReadAll(reader)
		_ = reader.Close()
		if execErr != nil {
			t.Fatalf("run %d: %v", run, execErr)
		}
		if readErr != nil {
			t.Fatal(readErr)
		}
		var plan hostreq.WindowsReleaseWorkerPlan
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatalf("run %d: invalid JSON %q: %v", run, raw, err)
		}
		if plan.SchemaVersion != hostreq.WindowsReleaseWorkerPrerequisiteSchema || !plan.DeveloperOnly || plan.Mutates {
			t.Fatalf("run %d: unexpected plan %+v", run, plan)
		}
		if plan.Overall.Ready && plan.Overall.Status != "ready" {
			t.Fatalf("run %d: inconsistent verdict %+v", run, plan.Overall)
		}
	}
}

func TestCompareDesktopCatalogsModePrintsTypedRefusalJSON(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	execErr := execute(context.Background(), []string{"compare-desktop-catalogs"})
	os.Stdout = original
	_ = writer.Close()
	raw, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if execErr == nil {
		t.Fatal("missing catalog inputs were accepted")
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	var comparison apppackage.DesktopCatalogComparison
	if err := json.Unmarshal(raw, &comparison); err != nil {
		t.Fatalf("invalid JSON %q: %v", raw, err)
	}
	if comparison.SchemaVersion != 1 || !comparison.ReadOnly || comparison.TransferAuthorized || comparison.Allowed ||
		comparison.Refusal == nil || comparison.Refusal.Code != apppackage.DesktopCatalogInvalidInput {
		t.Fatalf("comparison refusal = %+v", comparison)
	}
}
