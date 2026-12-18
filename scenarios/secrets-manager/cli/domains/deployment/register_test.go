package deployment

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestDeploymentCommandsPreserveAPIResponseInJSON(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, response, humanEvidence string
		run                                     func(*cliapp.ScenarioApp, []string) error
	}{
		{"plan", "secrets", `{"scenario":"demo","tier":"tier-2-desktop","bundle_secrets":[{"id":"fixture","field":"token"}],"summary":{"analyzer_status":"stale","blocking_secrets":["redis:TOKEN"]}}`, "Blocking: redis:TOKEN", runPlan},
		{"readiness", "readiness", `{"scenario":"demo","tier":"tier-2-desktop","summary":{"analyzer_stale":true,"blocking_required_secrets":2,"blocking_secret_details":[{"secret":"redis:TOKEN","source":"analyzer","dependency_path":["demo","redis"]}]}}`, "redis:TOKEN | analyzer | demo → redis", runReadiness},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/deployment/"+tc.endpoint {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			args := []string{"--scenario", "demo"}
			got := cliapptest.CaptureStdout(t, func() error { return tc.run(core, append(args, "--json")) })
			var compact bytes.Buffer
			if err := json.Compact(&compact, []byte(got)); err != nil || compact.String() != tc.response {
				t.Fatalf("JSON response = %q, err = %v, want %s", got, err, tc.response)
			}
			human := cliapptest.CaptureStdout(t, func() error { return tc.run(core, args) })
			for _, want := range []string{"Analyzer evidence: stale", tc.humanEvidence} {
				if !strings.Contains(human, want) {
					t.Fatalf("missing %q in %q", want, human)
				}
			}
			if strings.Contains(human, "Required blockers: 2") != (tc.name == "readiness") {
				t.Fatalf("required blocker count did not reflect API evidence in %q", human)
			}
		})
	}
}
