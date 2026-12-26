package artifactsapp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBudgetReadsTheDeclaredRuntimeHomeArtifactsRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	contract := `{"storage":{"roots":[{"id":"runtime-home-artifacts","max_bytes":"12GiB"}]}}`
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), []byte(contract), 0o644); err != nil {
		t.Fatal(err)
	}
	budget, err := (Service{Root: root}).Budget()
	if err != nil || budget != 12<<30 {
		t.Fatalf("budget = %d, %v", budget, err)
	}
	if missing, err := (Service{Root: t.TempDir()}).Budget(); err != nil || missing != DefaultBudgetBytes {
		t.Fatalf("missing budget = %d, %v", missing, err)
	}
}

func TestPlanTokenBindsTheSelection(t *testing.T) {
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	base := Plan{
		Cache: "/tmp/artifacts", StoreID: "store", BudgetBytes: 1 << 30,
		ReclaimableBytes: 100, GeneratedAt: now,
		Stores: []StorePlan{{ID: "react-component-library", Owner: rclOwner, Root: "/tmp/artifacts/rcl", ReclaimableBytes: 100, RemovedEntries: 2}},
	}
	first := planToken(base)
	base.GeneratedAt = now.Add(time.Hour)
	if again := planToken(base); again != first {
		t.Fatal("token must not depend on the plan timestamp")
	}
	base.Stores[0].ReclaimableBytes = 101
	if changed := planToken(base); changed == first {
		t.Fatal("token must change when the selection changes")
	}
}

func TestReclaimRejectsAStaleToken(t *testing.T) {
	root := t.TempDir()
	artifacts := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(filepath.Join(artifacts, "react-component-library"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "packages", "react-component-library", "tooling", "prune-artifacts.mjs")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("// fake owner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed := int64(100)
	service := Service{Root: root, Now: func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) }, Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		dryRun := false
		for _, arg := range args {
			if arg == "--dry-run" {
				dryRun = true
			}
		}
		value := removed
		if !dryRun {
			value = removed
		}
		return json.Marshal(rclResult{
			Root: artifacts, Keep: 3, DryRun: dryRun, Kept: 3, Removed: 2,
			StoreBytes: 200, ReclaimableBytes: value, RemovedBytes: value,
		})
	}}
	plan, err := service.Plan(context.Background(), PlanOptions{Cache: artifacts, Keep: 3})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Token == "" || plan.ReclaimableBytes != 100 {
		t.Fatalf("plan = %+v", plan)
	}
	removed = 200
	if _, err := service.Reclaim(context.Background(), ReclaimOptions{Cache: artifacts, Keep: 3, Token: plan.Token}); err == nil || !strings.Contains(err.Error(), "plan changed") {
		t.Fatalf("stale token err = %v", err)
	}
}

func TestReclaimAppliesTheOwnerSelection(t *testing.T) {
	root := t.TempDir()
	artifacts := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(filepath.Join(artifacts, "react-component-library"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "packages", "react-component-library", "tooling", "prune-artifacts.mjs")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("// fake owner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := Service{Root: root, Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		dryRun := false
		for _, arg := range args {
			if arg == "--dry-run" {
				dryRun = true
			}
		}
		return json.Marshal(rclResult{
			Root: artifacts, Keep: 3, DryRun: dryRun, Kept: 3, Removed: 2,
			StoreBytes: 200, ReclaimableBytes: 100, RemovedBytes: 100,
		})
	}}
	plan, err := service.Plan(context.Background(), PlanOptions{Cache: artifacts, Keep: 3})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := service.Reclaim(context.Background(), ReclaimOptions{Cache: artifacts, Keep: 3, Token: plan.Token})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.FreedBytes != 100 || receipt.RemovedEntries != 2 || len(receipt.Receipts) != 1 {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.ReceiptFile == "" {
		t.Fatal("receipt file is required for an owner reclaim")
	}
}
