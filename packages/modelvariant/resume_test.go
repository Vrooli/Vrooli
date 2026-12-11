package modelvariant

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFindResumeCheckpointChoosesHighestStep(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	checkpoints := filepath.Join(plan.Output.Path, ".checkpoints")
	for _, name := range []string{"checkpoint-2", "checkpoint-10", "checkpoint-9"} {
		if err := os.MkdirAll(filepath.Join(checkpoints, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := FindResumeCheckpoint(plan)
	if err != nil {
		t.Fatalf("FindResumeCheckpoint: %v", err)
	}
	if filepath.Base(got) != "checkpoint-10" {
		t.Fatalf("checkpoint = %s, want checkpoint-10", got)
	}
}

func TestFindResumeCheckpointAcceptsReferenceTrainerStepLayout(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	checkpoints := filepath.Join(plan.Output.Path, "checkpoints")
	for _, name := range []string{"step-000004", "step-000012", "step-000009"} {
		if err := os.MkdirAll(filepath.Join(checkpoints, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := FindResumeCheckpoint(plan)
	if err != nil {
		t.Fatalf("FindResumeCheckpoint: %v", err)
	}
	if filepath.Base(got) != "step-000012" {
		t.Fatalf("checkpoint = %s, want step-000012", got)
	}
}

func TestFindResumeCheckpointRefusesMissing(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FindResumeCheckpoint(plan); err == nil {
		t.Fatal("missing checkpoint was accepted")
	}
}

// [REQ:MS-RESUME-001]
func TestResumeInterruptedIncrementsAttempt(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	record, err := NewRecord(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.Now = func() time.Time { return now }
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	for _, transition := range [][2]State{
		{StatePlanned, StateAdmitted}, {StateAdmitted, StateRunning}, {StateRunning, StateInterrupted},
	} {
		if _, err := store.Transition(context.Background(), record.JobID, transition[0], transition[1], "test", "", "", now); err != nil {
			t.Fatalf("transition %s -> %s: %v", transition[0], transition[1], err)
		}
	}
	resumed, err := store.ResumeInterrupted(context.Background(), record.JobID, "resume from checkpoint-3", "", "", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ResumeInterrupted: %v", err)
	}
	if resumed.State != StateAdmitted || resumed.Attempt != 2 {
		t.Fatalf("resumed record = %+v", resumed)
	}
	if resumed.Events[len(resumed.Events)-1].From != StateInterrupted || resumed.Events[len(resumed.Events)-1].To != StateAdmitted {
		t.Fatalf("resume event = %+v", resumed.Events[len(resumed.Events)-1])
	}
	if _, err := store.ResumeInterrupted(context.Background(), record.JobID, "again", "", "", now.Add(2*time.Minute)); err == nil {
		t.Fatal("second resume from admitted was accepted")
	}
}

func TestEngineArgvCarriesResumeCheckpoint(t *testing.T) {
	tool := testExecutable(t, "resume-trainer")
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", tool)
	invocation, err := NewRegistry().BuildStepWithOptions(plan, plan.Steps[0], StepOptions{ResumeFrom: "/tmp/checkpoint-4"})
	if err != nil {
		t.Fatalf("BuildStepWithOptions: %v", err)
	}
	foundArg := false
	for i, arg := range invocation.Args {
		if arg == "--resume-from" && i+1 < len(invocation.Args) && invocation.Args[i+1] == "/tmp/checkpoint-4" {
			foundArg = true
		}
	}
	if !foundArg {
		t.Fatalf("resume arg missing: %v", invocation.Args)
	}
	foundEnv := false
	for _, value := range invocation.Env {
		if value == "MODEL_FORGE_RESUME_FROM=/tmp/checkpoint-4" {
			foundEnv = true
		}
	}
	if !foundEnv {
		t.Fatalf("resume env missing: %v", invocation.Env)
	}
}
