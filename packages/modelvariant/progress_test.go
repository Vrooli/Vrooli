package modelvariant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// [REQ:MS-WATCH-001]
func TestAppendProgressIsDurableAndBounded(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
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
	if _, err := store.AppendProgress(context.Background(), record.JobID, ProgressEvent{
		Kind: ProgressStep, StepID: "adapter_train", Message: "trainer started", Percent: 25,
	}, now.Add(time.Minute)); err != nil {
		t.Fatalf("AppendProgress: %v", err)
	}
	loaded, err := store.Get(context.Background(), record.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Progress) != 1 || loaded.Progress[0].Message != "trainer started" || loaded.Progress[0].Percent != 25 {
		t.Fatalf("progress = %+v", loaded.Progress)
	}
	if _, err := store.AppendProgress(context.Background(), record.JobID, ProgressEvent{
		Kind: ProgressStep, Message: "bad percent", Percent: 101,
	}, now.Add(2*time.Minute)); err == nil || !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("invalid percent error = %v", err)
	}
	if _, err := store.AppendProgress(context.Background(), record.JobID, ProgressEvent{
		Kind: ProgressStep, Message: strings.Repeat("x", MaxProgressMessageBytes+1), Percent: 50,
	}, now.Add(2*time.Minute)); err == nil || !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("oversized message error = %v", err)
	}
}

func TestValidateRecordRejectsOutOfOrderProgress(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, now))
	if err != nil {
		t.Fatal(err)
	}
	record, err := NewRecord(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	record.Progress = []ProgressEvent{
		{At: now.Add(2 * time.Minute), Kind: ProgressStep, Message: "second"},
		{At: now.Add(time.Minute), Kind: ProgressStep, Message: "first"},
	}
	if err := ValidateRecord(record); err == nil || !strings.Contains(err.Error(), "predates") {
		t.Fatalf("out-of-order progress error = %v", err)
	}
}
