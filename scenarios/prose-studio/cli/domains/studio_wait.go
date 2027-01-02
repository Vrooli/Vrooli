package domains

import (
	"encoding/json"
	"fmt"
	"time"
)

// Only GET after submission. A lost connection must never duplicate a run.
func waitForWriting(response []byte, limit time.Duration, read func(string) ([]byte, error)) ([]byte, error) {
	deadline := time.Now().Add(limit)
	interval := time.Second
	id := ""
	for {
		var run struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if err := json.Unmarshal(response, &run); err != nil {
			return nil, fmt.Errorf("read writing run %q: %w", id, err)
		}
		_, path := studioEndpoint("status", run.ID)
		if path == "" || id != "" && id != run.ID {
			return nil, fmt.Errorf("unexpected writing run ID %q", run.ID)
		}
		id = run.ID
		switch run.Status {
		case "done", "failed":
			return response, nil
		case "queued", "running":
		default:
			return nil, fmt.Errorf("writing run %s has unknown status %q", id, run.Status)
		}
		if err := waitForPoll(deadline, interval, id); err != nil {
			return nil, err
		}
		next, err := read(path)
		if err != nil {
			return nil, fmt.Errorf("resume with prose-studio write status %s --wait: %w", id, err)
		}
		response = next
		interval = min(5*time.Second, interval*2)
	}
}

func waitForPoll(deadline time.Time, interval time.Duration, id string) error {
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return fmt.Errorf("wait expired. Resume with prose-studio write status %s --wait", id)
	}
	time.Sleep(min(interval, remaining))
	if !time.Now().Before(deadline) {
		return fmt.Errorf("wait expired. Resume with prose-studio write status %s --wait", id)
	}
	return nil
}
