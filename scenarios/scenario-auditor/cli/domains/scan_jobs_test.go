package domains

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
)

func TestScanJobCommands(t *testing.T) {
	for _, tc := range []struct {
		domain, start, jobs, body, detail, maturity string
	}{
		{"security", "/scenarios/all/scan", "/scenarios/scan/jobs/job-1",
			`{"include_unstable":false,"skip_test_validation":false,"targeted_checks":[],"type":"quick"}`,
			"Current Scanner: gosec", ""},
		{"standards", "/standards/check/all", "/standards/check/jobs/job-1",
			`{"force_disabled":false,"standards":[],"type":"full"}`,
			"Current File: main.go", `"local_maturity": "current=1 next=2"`},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			var requests []string
			polls := 0
			core := cliapptest.NewInProcessTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				path := strings.TrimPrefix(r.URL.Path, "/api/v1")
				if path == "/health" {
					io.WriteString(w, `{"status":"healthy"}`)
					return
				}
				requests = append(requests, r.Method+" "+path)
				switch path {
				case tc.start, tc.jobs + "/cancel":
					want, reply := tc.body, `{"job_id":"job-1"}`
					if path != tc.start {
						want, reply = "{}", `{"status":"cancelling"}`
					}
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != want {
						t.Errorf("request body = %q, error = %v, want %q", body, err, want)
					}
					io.WriteString(w, reply)
				case tc.jobs:
					states := []string{"cancelling", "completed", "running"}
					io.WriteString(w, `{"id":"job-1","current_scanner":"gosec","current_file":"main.go","status":"`+states[polls%len(states)]+`"}`)
					polls++
				case tc.jobs + "/summary":
					if got := r.URL.Query().Encode(); got != "group_by=rule&limit=3&min_severity=high" {
						t.Errorf("summary query = %q", got)
					}
					io.WriteString(w, `{"summary":{"assessment":{"local":{"current_level":1,"next_level":2}}}}`)
				default:
					http.NotFound(w, r)
				}
			}))
			// Rebind the versioned client to the in-process transport on first use.
			core.APIClient = nil
			core.SetCommandsWithSubgroups(nil, SubcommandGroups(core))
			run := func(args ...string) string {
				return cliapptest.CaptureStdout(t, func() error {
					return core.CLI.Run(append([]string{tc.domain}, args...))
				})
			}
			started := run("scan", "--json")
			wait := run("scan", "--wait", "--interval=1ms", "--timeout=1s", "--json")
			status := run("status", "job-1")
			summary := run("summary", "job-1", "--limit=3", "--min-severity=high", "--group-by=rule", "--json")
			cancel := run("cancel", "job-1")
			if !strings.Contains(started, `"job_id": "job-1"`) || !strings.Contains(wait, `"status": "completed"`) || !strings.Contains(status, tc.detail) ||
				!strings.Contains(status, tc.domain+" summary job-1") ||
				!strings.Contains(cancel, "scan cancellation requested") || !strings.Contains(cancel, tc.domain+" status job-1") {
				t.Fatalf("unexpected command output: wait=%q status=%q cancel=%q", wait, status, cancel)
			}
			if strings.Contains(summary, "local_maturity") != (tc.maturity != "") || !strings.Contains(summary, tc.maturity) {
				t.Fatalf("unexpected summary projection: %s", summary)
			}
			if err := core.CLI.Run([]string{tc.domain, "status", "missing"}); err == nil || !strings.Contains(err.Error(), "404") {
				t.Fatalf("missing job error = %v", err)
			}
			want := []string{"POST " + tc.start, "POST " + tc.start, "GET " + tc.jobs, "GET " + tc.jobs, "GET " + tc.jobs,
				"GET " + tc.jobs + "/summary", "POST " + tc.jobs + "/cancel", "GET " + strings.TrimSuffix(tc.jobs, "job-1") + "missing"}
			if !slices.Equal(requests, want) {
				t.Fatalf("requests = %v, want %v", requests, want)
			}
		})
	}
}
