package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExperienceAgeDispatchShowsNeverRunAndStaleVerdicts(t *testing.T) {
	tests := []struct {
		name string
		args []string
		path string
		body string
	}{
		{"never run", []string{"--scenario", "brand-manager"}, "brand-manager",
			`{"scenarioName":"brand-manager","experienceFreshness":"never_run"}`},
		{"stale", []string{"image-tools"}, "image-tools",
			`{"scenarioName":"image-tools","experienceFreshness":"older_than_last_ui_change","lastExperienceStatus":"not_evaluated","lastExperienceAt":"2026-12-06T00:18:49Z","lastExperienceRunId":"run-1","lastUIChangeAt":"2026-12-06T23:06:14Z"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					fmt.Fprint(w, `{"status":"ok","service":"test-genie"}`)
					return
				}
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/scenarios/"+tt.path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			t.Setenv("TEST_GENIE_API_BASE", server.URL)
			app := newTestApp(t)
			var runErr error
			output := captureStdout(t, func() {
				args := append([]string{"runs", "experience-age"}, tt.args...)
				runErr = app.Run(append(args, "--json"))
			})
			var coded interface{ ExitCode() int }
			if !errors.As(runErr, &coded) || coded.ExitCode() != 1 {
				t.Fatalf("expected stale/never-run exit 1, got %v", runErr)
			}
			if !json.Valid([]byte(strings.TrimSpace(output))) || !strings.Contains(output, tt.path) {
				t.Fatalf("expected typed verdict-age output for %s, got %s", tt.path, output)
			}
		})
	}
}
