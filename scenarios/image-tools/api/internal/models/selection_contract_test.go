package models

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"image-tools/internal/opid"
)

func TestImportedModelCannotDisplaceSeedDefaultByDeclaringItselfDefault(t *testing.T) {
	r := testRegistry(t)
	custom, _ := r.ByID("cpu-default")
	custom.ID = "a-custom"
	merged, err := r.WithCustom([]Model{custom})
	if err != nil {
		t.Fatal(err)
	}
	req := SelectRequest{Operation: opid.Upscale, Host: cpuHost(), RightsEvaluator: allowRightsForTest, QualityPolicy: "fast"}
	winner, err := merged.Select(req, nil)
	if err != nil || winner.Model.ID != "cpu-default" {
		t.Fatalf("fast selected %q, want the seeded default, err=%v", winner.Model.ID, err)
	}
	pinned, _ := merged.ByID(custom.ID)
	if pinned.IsDefaultFor(req.Operation) || !custom.IsDefaultFor(req.Operation) {
		t.Error("custom input was mutated or still advertises the seed's default")
	}
	req.OverrideID = custom.ID
	if sel, err := merged.Select(req, nil); err != nil || sel.Model.ID != custom.ID {
		t.Errorf("cannot select custom model explicitly: %s %v", sel.Model.ID, err)
	}
	if _, ok := r.ByID(custom.ID); ok {
		t.Error("merge mutated original registry")
	}
}

func TestForceCPUStillChecksMinimumSystemMemory(t *testing.T) {
	r := testRegistry(t)
	h := cpuHost()
	h.TotalMemoryBytes = 1 << 30
	req := SelectRequest{Operation: opid.Upscale, Host: h, RightsEvaluator: allowRightsForTest, ForceCPU: true}
	if _, err := r.Select(req, nil); !errors.Is(err, ErrNotRunnable) {
		t.Errorf("automatic CPU above RAM budget: %v", err)
	}
	req.OverrideID = "cpu-default"
	if _, err := r.Select(req, nil); !errors.Is(err, ErrOverrideInvalid) {
		t.Errorf("override above RAM budget: %v", err)
	}
}

func TestCandidateAssessmentIsSingleUseAndFailsClosed(t *testing.T) {
	r := testRegistry(t)
	for _, pin := range []string{"", "cpu-default"} {
		calls := 0
		req := SelectRequest{Operation: opid.Upscale, OverrideID: pin, Host: cpuHost()}
		req.RightsEvaluator = func(ctx context.Context, _ json.RawMessage, use string) (RightsDecision, error) {
			calls++
			if ctx == nil || use != RightsUseLocalInference {
				t.Fatalf("wrong admission context or use: %v %s", ctx, use)
			}
			return RightsDecision{Status: "allowed", Reason: "current proof"}, nil
		}
		sel, err := r.Select(req, nil)
		if err != nil || calls != 1 || sel.Rights.Reason != "current proof" {
			t.Fatalf("admission count %d, result %+v, err %v", calls, sel.Rights, err)
		}
		req.RightsEvaluator = func(context.Context, json.RawMessage, string) (RightsDecision, error) {
			return RightsDecision{Status: "allowed"}, errors.New("evaluation incomplete")
		}
		if _, err := r.Select(req, nil); err == nil || !strings.Contains(err.Error(), "evaluation incomplete") {
			t.Fatalf("accepted failed evaluation or hid cause: %v", err)
		}
	}
}

func TestUnavailableHostAndCPUHaveDistinctGuidance(t *testing.T) {
	r := testRegistry(t)
	custom, _ := r.ByID("gpu-quality")
	custom.ID = "other-host"
	custom.Hardware.OSArch = []string{"elsewhere/amd64"}
	merged, err := r.WithCustom([]Model{custom})
	if err != nil {
		t.Fatal(err)
	}
	req := SelectRequest{Operation: opid.Upscale, Host: gpuHost(16), RightsEvaluator: allowRightsForTest}
	onlyOther := func(id string) bool { return id == custom.ID }
	if _, err := merged.Select(req, onlyOther); !errors.Is(err, ErrNotRunnable) || !strings.Contains(err.Error(), "declared for host") {
		t.Fatalf("auto: %v", err)
	}
	req.OverrideID = custom.ID
	if _, err := merged.Select(req, onlyOther); !errors.Is(err, ErrOverrideInvalid) || !strings.Contains(err.Error(), "declared build") {
		t.Fatalf("override: %v", err)
	}
	req.OverrideID = ""
	req.ForceCPU = true
	if _, err := merged.Select(req, func(id string) bool { return id == "gpu-quality" }); !errors.Is(err, ErrNotRunnable) || !strings.Contains(err.Error(), "CPU-capable") {
		t.Fatalf("CPU: %v", err)
	}
}
