package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

const readinessTitle = "Check Treasury Tempo readiness"
const readinessScope = "scenarios/treasury"

type readinessTask struct {
	ID, Title, Description, Status string
	Root                           string `json:"project_root"`
	Scope                          string `json:"scope_path"`
}

func (t readinessTask) matches(root string) bool {
	return root != "" && t.Root == root && t.Scope == readinessScope && t.Title == readinessTitle && t.Description == launchPrompt
}

// Agent Manager owns tasks and submissions. Reuse only the exact fixed
// readiness task and its original idempotency key, never a title alone.
func pendingReadiness(call managerCall, root, explicit string) (string, error) {
	if explicit != "" {
		if !launchID.MatchString(explicit) {
			return "", errors.New(launchUsage)
		}
		raw, err := call("task", "get", explicit)
		var result struct{ Task readinessTask }
		if err != nil || json.Unmarshal(raw, &result) != nil || result.Task.ID != explicit || !result.Task.matches(root) {
			return "", errors.New("cannot verify the requested Treasury readiness task in this repository")
		}
		if err := checkSubmission(call, explicit); err != nil {
			return "", err
		}
		if result.Task.Status != "TASK_STATUS_QUEUED" {
			return "", errors.New("the selected Treasury task is no longer queued")
		}
		return explicit, nil
	}
	raw, err := call("task", "list", "--status", "queued", "--limit", "100")
	var page struct {
		Tasks []readinessTask
		Total *int
	}
	// ListTasks uses protobuf JSON and omits both fields for an empty queue.
	if err == nil && bytes.Equal(bytes.TrimSpace(raw), []byte("{}")) {
		return "", nil
	}
	if err != nil || json.Unmarshal(raw, &page) != nil || page.Total == nil || *page.Total != len(page.Tasks) || len(page.Tasks) >= 100 {
		return "", errors.New("queued task inventory incomplete. Inspect agent-manager task list --status queued before using --resume TASK_ID")
	}
	var match string
	for _, task := range page.Tasks {
		if !task.matches(root) {
			continue
		}
		if !launchID.MatchString(task.ID) || task.Status != "TASK_STATUS_QUEUED" {
			return "", errors.New("invalid queued Treasury task")
		}
		if match != "" {
			return "", errors.New("multiple Treasury readiness tasks found. Inspect agent-manager task list --status queued and choose --resume TASK_ID")
		}
		match = task.ID
	}
	if match != "" {
		return pendingReadiness(call, root, match)
	}
	return "", nil
}

func checkSubmission(call managerCall, task string) error {
	raw, err := call("run", "list", "--task-id", task, "--limit", "1")
	var result struct {
		Total *int
		Runs  []struct{ ID string }
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Total == nil || *result.Total < 0 || result.Runs == nil {
		return errors.New("could not confirm existing runs for " + task)
	}
	if len(result.Runs) > 0 && launchID.MatchString(result.Runs[0].ID) {
		return fmt.Errorf("task already has a run. Inspect agent-manager run get %s", result.Runs[0].ID)
	}
	if *result.Total != 0 || len(result.Runs) > 0 {
		return errors.New("ambiguous run history for " + task)
	}
	return nil
}

func checkExistingReadiness(call managerCall, profile string) error {
	raw, err := call("run", "list", "--profile-id", profile, "--status", "running", "--limit", "1")
	var page struct {
		Total *int
		Runs  []struct{ ID string }
	}
	if err != nil || json.Unmarshal(raw, &page) != nil || page.Total == nil || page.Runs == nil {
		return errors.New("cannot confirm active Treasury runs")
	}
	if len(page.Runs) > 0 && launchID.MatchString(page.Runs[0].ID) {
		return fmt.Errorf("Treasury readiness already running. Inspect agent-manager run get %s", page.Runs[0].ID)
	}
	if *page.Total != 0 || len(page.Runs) > 0 {
		return errors.New("ambiguous active Treasury run inventory")
	}
	return nil
}
