package builds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/discovery"
)

// Preview generation works on any host. IPA export requires a separate
// store operation with an authorized signing identity.
func appleBuild(ctx context.Context, plan Build, t BuildTrack, report func(BuildTrack)) {
	t.State = "running"
	t.Steps = queuedSteps(t.ID)
	t.Steps[0].State = "running"
	t.Message = "Checking Apple build capabilities"
	report(t)
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	port, err := discovery.ResolveScenarioPortDefault(ctx, "scenario-to-ios")
	if err != nil {
		t.State = "unknown"
		t.Message = "Connect the iOS builder and check again."
		t.Steps[0].State = t.State
		report(t)
		return
	}
	runApple(ctx, fmt.Sprintf("http://127.0.0.1:%d/api/v1/ios/", port), plan, t, report)
}

func runApple(ctx context.Context, base string, plan Build, t BuildTrack, report func(BuildTrack)) {
	call := appleCaller(ctx, base)
	var readiness struct{ Rungs []struct{ ID, State string } }
	if !call("readiness", nil, &readiness) {
		t.State = "unknown"
		t.Message = "Couldn’t check the Apple build host."
		t.Steps[0].State = t.State
		report(t)
		return
	}
	t.Steps[0].State = "completed"
	t.Steps[1].State = "running"
	t.Message = "Preparing Xcode project"
	report(t)
	projectID, ok := generateProject(call, plan)
	if !ok {
		t.State = "failed"
		t.Message = "Check the web bundle and iOS project settings."
		t.Steps[1].State = t.State
		report(t)
		return
	}
	t.JobID = projectID
	t.Steps[1].State = "completed"
	t.State = "failed"
	t.Message = "Project ready. Export the IPA with an approved App Store identity."
	for i, id := range []string{"macos-build-host", "signing-reference"} {
		state := "unknown"
		for _, r := range readiness.Rungs {
			if r.ID == id {
				if r.State == "ready" {
					state = "completed"
				} else if r.State == "unavailable" {
					state = "failed"
				}
				break
			}
		}
		t.Steps[i+2].State = state
	}
	if t.Steps[2].State != "completed" {
		t.Message = "Project ready. Connect a Mac with Xcode to export the IPA."
	} else if t.Steps[3].State != "completed" {
		t.Message = "Project ready. Complete Apple signing setup."
	} else {
		t.State = "completed"
	}
	report(t)
}

type appleRequest func(string, io.Reader, any) bool

func appleCaller(ctx context.Context, base string) appleRequest {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(path string, body io.Reader, out any) bool {
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, body)
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) == nil
	}
}

func generateProject(call appleRequest, plan Build) (string, bool) {
	_, dir, err := scenarioSource(plan.Scenario)
	source := filepath.Join(dir, "ui", "dist")
	payload, _ := json.Marshal(map[string]any{"source_ref": source, "parameters": map[string]string{"app_name": plan.Scenario, "version_name": plan.Version}})
	var project struct {
		Name    string `json:"app_name"`
		Version string `json:"version_name"`
		Source  string `json:"source_ref"`
		Path    string `json:"project_path"`
	}
	if err != nil || !call("generate", bytes.NewReader(payload), &project) || project.Name != plan.Scenario || project.Version != plan.Version || project.Source != source || project.Path == "" {
		return "", false
	}
	return filepath.Base(project.Path), true
}
