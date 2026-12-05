package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"agent-manager/cli/internal/support"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

func (a *App) taskPlannerReview(args []string) error {
	flags := flag.NewFlagSet("task planner-review", flag.ContinueOnError)
	minutes := flags.Int("minutes", 0, "Estimated human review minutes, from 1 to 480. Omit for unknown.")
	zone := flags.String("timezone", "UTC", "IANA timezone for the review")
	includeCompletion := flags.Bool("include-completion", false, "Identify observed completion for Planner versions that support it")
	if err := support.ParseFlags(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: agent-manager task planner-review <id> [--minutes <minutes>] [--timezone <zone>] [--include-completion]")
	}
	_, task, err := a.services.Tasks.Get(flags.Arg(0))
	if err != nil {
		return err
	}
	intake, err := plannerReviewIntent(task, *minutes, *zone, *includeCompletion)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(intake)
}

// plannerReviewIntent exports only the task's stable identity, title, owner
// observation and the requested human attention. Execution settings, prompts,
// attachments, and run authority stay with Agent Manager.
func plannerReviewIntent(task *domainpb.Task, minutes int, zone string, includeCompletion bool) (map[string]any, error) {
	if task == nil || task.GetId() == "" || task.GetUpdatedAt() == nil || !task.GetUpdatedAt().IsValid() {
		return nil, fmt.Errorf("the task has no authoritative update timestamp")
	}
	if minutes < 0 || minutes > 480 {
		return nil, fmt.Errorf("review minutes must be from 1 to 480, or omitted")
	}
	if _, err := time.LoadLocation(zone); zone == "" || zone == "Local" || err != nil {
		return nil, fmt.Errorf("review timezone must be an IANA timezone")
	}

	observed := task.GetUpdatedAt().AsTime()
	sequence := observed.UnixMicro()
	if sequence <= 0 || sequence > 1<<53-1 {
		return nil, fmt.Errorf("the task update timestamp is outside the supported revision range")
	}
	revision := observed.Format("20060102T150405.000000000Z")
	commandKey := fmt.Sprintf("agent-review-%x", sha256.Sum256([]byte(task.GetId()+"/"+revision)))
	source := map[string]any{
		"appId": "agent-manager", "objectType": "run_review", "objectId": task.GetId(),
		"sourceRevision": revision, "sequence": sequence,
	}
	intent := map[string]any{"schemaVersion": 1, "source": source}
	out := map[string]any{"idempotencyKey": commandKey, "intent": intent}
	switch task.GetStatus() {
	case domainpb.TaskStatus_TASK_STATUS_CANCELLED:
		intent["removed"] = true
		return out, nil
	case domainpb.TaskStatus_TASK_STATUS_COMPLETED, domainpb.TaskStatus_TASK_STATUS_APPROVED:
		intent["removed"] = true
		if includeCompletion {
			intent["outcome"] = "completed"
		}
		return out, nil
	}

	title := strings.Join(strings.Fields(task.GetTitle()), " ")
	if title == "" || strings.ContainsRune(title, '\x00') {
		return nil, fmt.Errorf("the task has no usable title")
	}
	if utf8.RuneCountInString(title) > 140 {
		title = strings.TrimSpace(string([]rune(title)[:140]))
	}
	var estimate *int
	if minutes > 0 {
		estimate = &minutes
	}
	intent["title"] = title
	intent["kind"] = "human_work"
	intent["attention"] = "exclusive"
	intent["effort"] = map[string]any{"basis": "source", "remaining": map[string]any{"centralMinutes": estimate}}
	intent["timing"] = map[string]any{"zone": zone}
	intent["constraints"] = map[string]any{
		"version": revision, "validatedAt": observed, "validUntil": observed.AddDate(0, 0, 30),
		"allowedActions": []string{"reserve_review"},
	}
	return out, nil
}
