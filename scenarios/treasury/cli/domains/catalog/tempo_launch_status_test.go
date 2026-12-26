package catalog

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestObserveReadiness(t *testing.T) {
	for _, mode := range []string{"FAILED", "RUNNING", "STARTING", "CANCELLED", "mismatch"} {
		calls := 0
		msg, err := observeReadiness(func(args ...string) ([]byte, error) {
			if strings.Join(args, " ") != "run get runid" {
				t.Fatal(args)
			}
			calls++
			if mode == "mismatch" {
				return []byte(`{"run":{"id":"another","status":"RUN_STATUS_COMPLETE"}}`), nil
			}
			session := ""
			if calls == 2 && mode == "RUNNING" {
				session = "native"
			}
			return []byte(fmt.Sprintf(`{"run":{"id":"runid","task_id":"task","agent_profile_id":"profile","session_id":"%s","status":"RUN_STATUS_%s","error_msg":"native Codex launch cannot enforce localhost-only networking private-fixture"}}`, session, mode)), nil
		}, "runid", "task", "profile", func(time.Duration) {})
		if mode == "RUNNING" {
			if err != nil || calls != 2 || !strings.Contains(msg, "session started") {
				t.Fatal(msg, err)
			}
			continue
		}
		if err == nil || strings.Contains(err.Error(), "private-fixture") || !strings.Contains(err.Error(), "runid") || (mode == "FAILED" && !strings.Contains(err.Error(), "localhost")) || (mode == "STARTING" && calls != 8) {
			t.Fatal(mode, calls, err)
		}
	}
}
