package inspection

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
)

// Task IDs are opaque path components, never URLs or paths supplied by clients.
var pangramTaskIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

func validPangramTaskID(id string) bool { return pangramTaskIDPattern.MatchString(id) }

// PollTask retrieves one existing task without submitting text or creating a scan.
func (p Pangram) PollTask(ctx context.Context, taskID string) DetectorResult {
	if !validPangramTaskID(taskID) {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Invalid Pangram task ID."}
	}
	if !p.Available() {
		return DetectorResult{Name: p.Name(), Status: "unavailable", TaskID: taskID, Detail: "PANGRAM_API_KEY is not configured."}
	}
	result, _ := p.readTask(ctx, detectorClient(p.Client), taskID)
	result.TaskID = taskID
	return result
}

func (h *Handler) pangramTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		TaskID string `json:"taskId"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil || !validPangramTaskID(in.TaskID) {
		http.Error(w, "valid taskId is required", http.StatusBadRequest)
		return
	}
	// Reject trailing JSON as well as accidental document fields.
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	for _, d := range h.detectors {
		if d.Name() == "pangram" {
			if p, ok := d.(interface {
				PollTask(context.Context, string) DetectorResult
			}); ok {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(p.PollTask(r.Context(), in.TaskID))
				return
			}
		}
	}
	http.Error(w, "Pangram recovery is not configured", http.StatusServiceUnavailable)
}
