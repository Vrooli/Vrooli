package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPlannerReviewIntentPreservesSourceIdentity(t *testing.T) {
	updated := time.Date(2026, 12, 2, 10, 30, 0, 12345000, time.UTC)
	task := &domainpb.Task{
		Id: "task-id", Title: "  Human\nreview  ", Description: "A private prompt",
		UpdatedAt: timestamppb.New(updated), Status: domainpb.TaskStatus_TASK_STATUS_QUEUED,
	}
	export := func(minutes int) (map[string]any, []byte) {
		t.Helper()
		delivery, err := plannerReviewIntent(task, minutes, "UTC", false)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(delivery)
		if err != nil {
			t.Fatal(err)
		}
		return delivery, raw
	}
	first, raw := export(30)
	_, replay := export(30)
	if string(replay) != string(raw) || strings.Contains(string(raw), task.Description) {
		t.Fatalf("export changed during replay or included a private prompt: %s", raw)
	}
	intent := first["intent"].(map[string]any)
	reference := intent["source"].(map[string]any)
	if intent["title"] != "Human review" || reference["objectId"] != task.Id || reference["sequence"] != updated.UnixMicro() {
		t.Fatalf("unexpected source identity: %s", raw)
	}
	_, unknown := export(0)
	if !strings.Contains(string(unknown), `"centralMinutes":null`) {
		t.Fatalf("unknown effort became a duration: %s", unknown)
	}

	task.Status = domainpb.TaskStatus_TASK_STATUS_CANCELLED
	task.UpdatedAt = timestamppb.New(updated.Add(time.Millisecond))
	withdrawn, raw := export(30)
	intent = withdrawn["intent"].(map[string]any)
	reference = intent["source"].(map[string]any)
	if len(intent) != 3 || intent["removed"] != true || reference["objectId"] != task.Id ||
		reference["sequence"] != task.UpdatedAt.AsTime().UnixMicro() || withdrawn["idempotencyKey"] == first["idempotencyKey"] {
		t.Fatalf("withdrawal must carry only the updated source reference: %s", raw)
	}
}

func TestPlannerReviewCompletionObservationUsesCanonicalStatus(t *testing.T) {
	task := &domainpb.Task{
		Id: "task-id", Title: "Review", Description: "private execution brief",
		UpdatedAt: timestamppb.New(time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)),
	}
	check := func(status domainpb.TaskStatus, include, completed bool) {
		t.Helper()
		task.Status = status
		delivery, err := plannerReviewIntent(task, 30, "UTC", include)
		if err != nil {
			t.Fatal(err)
		}
		intent := delivery["intent"].(map[string]any)
		_, hasOutcome := intent["outcome"]
		if hasOutcome != completed || (completed && (intent["outcome"] != "completed" || intent["removed"] != true)) {
			t.Fatalf("unexpected status projection for %s: %v", status, intent)
		}
	}
	check(domainpb.TaskStatus_TASK_STATUS_NEEDS_REVIEW, true, false)
	check(domainpb.TaskStatus_TASK_STATUS_CANCELLED, true, false)
	check(domainpb.TaskStatus_TASK_STATUS_COMPLETED, false, false)
	check(domainpb.TaskStatus_TASK_STATUS_COMPLETED, true, true)
	check(domainpb.TaskStatus_TASK_STATUS_APPROVED, true, true)
}
