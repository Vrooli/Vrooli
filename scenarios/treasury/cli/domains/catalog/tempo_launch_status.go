package catalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Admission alone does not mean the harness launched. Read only the
// submitted run, and never resubmit when observation fails.
func observeReadiness(call managerCall, id, task, profile string, pause func(time.Duration)) (string, error) {
	inspect := "agent-manager run report " + id
	for attempt := 0; attempt < 8; attempt++ {
		if attempt > 0 {
			pause(2 * time.Second)
		}
		raw, err := call("run", "get", id)
		var env struct {
			Run struct {
				ID, Status string
				Task       string `json:"task_id"`
				Profile    string `json:"agent_profile_id"`
				Session    string `json:"session_id"`
				Failure    string `json:"error_msg"`
			}
		}
		if err != nil || json.Unmarshal(raw, &env) != nil || env.Run.ID != id || env.Run.Task != task || env.Run.Profile != profile {
			return "", fmt.Errorf("run accepted but status unconfirmed. Do not relaunch. Inspect %s", inspect)
		}
		switch env.Run.Status {
		case "RUN_STATUS_COMPLETE":
			return "Readiness run completed. Review " + inspect + " before commissioning a payment.", nil
		case "RUN_STATUS_RUNNING":
			if strings.TrimSpace(env.Run.Session) != "" {
				return "Readiness session started. Check " + inspect + " for the outcome before commissioning a payment.", nil
			}
		case "RUN_STATUS_PENDING", "RUN_STATUS_STARTING":
		case "RUN_STATUS_FAILED":
			if strings.Contains(env.Run.Failure, "native Codex launch cannot enforce localhost-only networking") {
				return "", fmt.Errorf("native Codex rejected localhost-only networking before startup. No readiness check ran. Inspect %s", inspect)
			}
			return "", fmt.Errorf("Treasury readiness run failed. Inspect %s", inspect)
		default:
			return "", fmt.Errorf("Treasury run needs review. Inspect %s", inspect)
		}
	}
	return "", fmt.Errorf("run accepted but session startup still unconfirmed. Do not relaunch. Inspect %s", inspect)
}
