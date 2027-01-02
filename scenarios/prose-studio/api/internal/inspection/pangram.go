package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

const pangramBaseURL = "https://text.external-api.pangram.com"

type Pangram struct {
	Client *http.Client
	APIKey string
}

func (p Pangram) Available() bool { return strings.TrimSpace(p.APIKey) != "" }
func (p Pangram) Name() string    { return "pangram" }
func (p Pangram) Detect(ctx context.Context, text string) DetectorResult {
	if !p.Available() {
		return DetectorResult{Name: p.Name(), Status: "unavailable", Detail: "PANGRAM_API_KEY is not configured; no text was sent."}
	}
	c := detectorClient(p.Client)
	body, _ := json.Marshal(map[string]any{"text": text, "public_dashboard_link": false})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pangramBaseURL+"/task", bytes.NewReader(body))
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Could not prepare request."}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", p.APIKey)
	resp, err := c.Do(req)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram request failed."}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned HTTP " + resp.Status}
	}
	var accepted struct {
		TaskID string `json:"task_id"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&accepted) != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response was not understood."}
	}
	if accepted.TaskID != "" {
		if !validPangramTaskID(accepted.TaskID) {
			return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response contained an invalid task ID."}
		}
		return p.waitForTask(ctx, c, accepted.TaskID)
	}
	return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response contained no task ID."}
}

func (p Pangram) readTask(ctx context.Context, c *http.Client, taskID string) (DetectorResult, string) {
	url := pangramBaseURL + "/task/" + taskID
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Could not prepare result request."}, "error"
	}
	req.Header.Set("x-api-key", p.APIKey)
	resp, err := c.Do(req)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result request failed."}, "error"
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result returned HTTP " + resp.Status}, "error"
	}
	var result pangramResult
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result was not understood."}, "error"
	}
	return p.outcome(result)
}

type pangramResult struct {
	Stage            string   `json:"stage"`
	Headline         string   `json:"headline"`
	Prediction       string   `json:"prediction"`
	FractionAI       *float64 `json:"fraction_ai"`
	FractionAssisted *float64 `json:"fraction_ai_assisted"`
}

func (p Pangram) outcome(result pangramResult) (DetectorResult, string) {
	switch result.Stage {
	case "STAGE_SUCCESS":
		if !result.valid() {
			return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned an incomplete or invalid result. Check the task again."}, "error"
		}
		detail := result.Headline
		if detail == "" {
			detail = result.Prediction
		}
		if result.FractionAI != nil {
			detail += " · AI segments " + formatPercent(*result.FractionAI)
		}
		if result.FractionAssisted != nil {
			detail += " · AI-assisted segments " + formatPercent(*result.FractionAssisted)
		}
		return DetectorResult{Name: p.Name(), Status: "complete", Summary: "Pangram result", Detail: detail}, "complete"
	case "STAGE_FAILED":
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram could not complete the scan."}, "error"
	case "":
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned no task stage. Check the task again."}, "error"
	default:
		return DetectorResult{Name: p.Name(), Status: "pending", Detail: "Pangram is processing the scan."}, "running"
	}
}

func (p Pangram) waitForTask(ctx context.Context, c *http.Client, id string) DetectorResult {
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		result, status := p.readTask(ctx, c, id)
		result.TaskID = id
		if status != "running" {
			return result
		}
		select {
		case <-ctx.Done():
			return DetectorResult{Name: p.Name(), Status: "pending", TaskID: id, Detail: "Pangram accepted the scan, but the request ended before a result was ready. Task " + id}
		case <-deadline.C:
			return DetectorResult{Name: p.Name(), Status: "pending", TaskID: id, Detail: "Pangram scan is still processing. Task " + id}
		case <-ticker.C:
		}
	}
}

func (result pangramResult) valid() bool {
	for _, f := range []*float64{result.FractionAI, result.FractionAssisted} {
		if f != nil && (*f < 0 || *f > 1) {
			return false
		}
	}
	return strings.TrimSpace(result.Headline) != "" || strings.TrimSpace(result.Prediction) != "" || result.FractionAI != nil || result.FractionAssisted != nil
}
