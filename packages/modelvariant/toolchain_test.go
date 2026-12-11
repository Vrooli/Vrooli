package modelvariant

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// [REQ:MS-TOOLCHAIN-001]
func TestBuildPinAndVerifyToolchain(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tool := testExecutable(t, "trainer")
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	env := EngineEnv{
		Getenv: func(key string) string {
			if key == "MODEL_FORGE_PEFT_TRAINER" {
				return tool
			}
			return ""
		},
		LookPath: func(string) (string, error) { return "", os.ErrNotExist },
	}
	receipt, err := BuildToolchainReceipt(plan, NewRegistry(), env, "linux/amd64", true, now)
	if err != nil {
		t.Fatalf("BuildToolchainReceipt: %v", err)
	}
	if !receipt.Ready || len(receipt.Tools) == 0 || receipt.Tools[0].SHA256 == "" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.PlanSHA256 != plan.PlanSHA256 {
		t.Fatal("receipt did not bind the input plan")
	}
	pinned, updatedReceipt, err := PinPlanTools(plan, receipt)
	if err != nil {
		t.Fatalf("PinPlanTools: %v", err)
	}
	if pinned.PlanSHA256 == plan.PlanSHA256 {
		t.Fatal("pinned plan digest was not recomputed")
	}
	if pinned.Tools[0].SHA256 != receipt.Tools[0].SHA256 || pinned.Tools[0].Bytes == 0 {
		t.Fatalf("pinned tool = %+v", pinned.Tools[0])
	}
	if updatedReceipt.PlanSHA256 != pinned.PlanSHA256 || updatedReceipt.OriginalPlanSHA256 != plan.PlanSHA256 {
		t.Fatalf("updated receipt = %+v", updatedReceipt)
	}
	count, unpinned, err := VerifyPinnedTools(pinned)
	if err != nil {
		t.Fatalf("VerifyPinnedTools: %v", err)
	}
	if count != 1 || len(unpinned) != 0 {
		t.Fatalf("verified=%d unpinned=%v", count, unpinned)
	}

	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexit 0\n# changed\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyPinnedTools(pinned); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("drifted tool error = %v", err)
	}
}

func TestVerifyPinnedToolsReportsUnpinned(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	count, unpinned, err := VerifyPinnedTools(plan)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || len(unpinned) != 1 || unpinned[0] != "peft-trainer" {
		t.Fatalf("count=%d unpinned=%v", count, unpinned)
	}
}

func TestPinPlanToolsRefusesMissingDigest(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	receipt := ToolchainReceipt{Tools: []ToolReceipt{{StepID: "adapter_train", Tool: "peft-trainer", Found: false}}}
	if _, _, err := PinPlanTools(plan, receipt); err == nil {
		t.Fatal("missing executable digest was accepted")
	}
}

func TestToolchainExecutableHashIsStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("stable bytes"), 0o700); err != nil {
		t.Fatal(err)
	}
	first, bytes, err := hashExecutable(path)
	if err != nil {
		t.Fatal(err)
	}
	second, bytes2, err := hashExecutable(path)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || bytes != bytes2 || bytes == 0 {
		t.Fatalf("hash = %s/%s bytes=%d/%d", first, second, bytes, bytes2)
	}
}
