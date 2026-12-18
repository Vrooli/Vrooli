package security

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestSecurityFindingQuery(t *testing.T) {
	for _, tc := range []struct {
		path, query string
		args        []string
		run         func(*cliapp.ScenarioApp, []string) error
	}{
		{"vulnerabilities", "quick=true", []string{"--quick"}, runVulnerabilities},
		{"scan", "component=sample&component_type=scenario&severity=high",
			[]string{"--component", " sample ", "--component-type", "scenario", "--severity", "high"}, runScan},
	} {
		t.Run(tc.path, func(t *testing.T) {
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/security/"+tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("unexpected request %s %s, want query %q", r.Method, r.URL, tc.query)
				}
				_, _ = io.WriteString(w, "{}")
			}))
			cliapptest.CaptureStdout(t, func() error { return tc.run(core, append(tc.args, "--json")) })
		})
	}
}

func TestSecurityReportsPreserveIncompleteCoverage(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		run        func(*cliapp.ScenarioApp, []string) error
	}{
		{"vulnerabilities", `{"scan_metadata":{"scan_complete":false}}`, runVulnerabilities},
		{"compliance", `{"scan_complete":false}`, runCompliance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			human := cliapptest.CaptureStdout(t, func() error { return tc.run(core, nil) })
			machine := cliapptest.CaptureStdout(t, func() error { return tc.run(core, []string{"--json"}) })
			if !strings.Contains(human, "Scan complete: no") || !strings.Contains(machine, `"scan_complete": false`) {
				t.Fatalf("incomplete coverage not reported: human=%q machine=%q", human, machine)
			}
		})
	}
}
