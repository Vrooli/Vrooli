package readiness

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestManifestReadinessCarriesBlockersToBothProcessModes(t *testing.T) {
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"READINESS_STATE_MISSING","target":"local","blockers":[{"kind":"credential","name":"calendar:jwt","reason":"secret is not configured","remediation":"Provide it in Credentials."}],"degraded":[]}`))
	}))
	handler := ManifestHandlers(core)["ReadinessService.GetReadiness"]
	modes := cliapptest.RunPrimitiveHandlerModes(t, handler, cliapp.ArgSchema{}, nil, core)
	for name, err := range map[string]error{"human": modes.HumanErr, "json": modes.JSONErr} {
		exit, ok := err.(*ExitError)
		if !ok || exit.Code != 2 || !strings.Contains(exit.Error(), "calendar:jwt") {
			t.Fatalf("%s mode error = %#v; want readiness exit 2 with blocker", name, err)
		}
	}
	if !strings.Contains(modes.Human, "Required blockers") || !strings.Contains(modes.Human, "Provide it in Credentials") {
		t.Fatalf("human readiness report omitted actionable blocker: %q", modes.Human)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(modes.JSON), &document); err != nil {
		t.Fatalf("JSON output invalid: %q: %v", modes.JSON, err)
	}
	if strings.Contains(modes.JSON, "Required blockers") {
		t.Fatalf("human report leaked into JSON output: %q", modes.JSON)
	}
}

func TestOnlySomethingRequiredStopsReady(t *testing.T) {
	for name, body := range map[string]string{
		"ready":             `{"status":"READINESS_STATE_READY","target":"local","blockers":[],"degraded":[]}`,
		"something is less": `{"status":"READINESS_STATE_DEGRADED","target":"local","blockers":[],"degraded":[{"kind":"host","name":"optional-engine","reason":"not installed","remediation":"Install only if needed."}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			modes := cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)["ReadinessService.GetReadiness"], cliapp.ArgSchema{}, nil, core)
			if modes.HumanErr != nil || modes.JSONErr != nil {
				t.Errorf("human = %v, json = %v", modes.HumanErr, modes.JSONErr)
			}
			if strings.Contains(body, "optional-engine") != strings.Contains(modes.Human, "optional-engine") {
				t.Errorf("what is less is not told:\n%s", modes.Human)
			}
		})
	}
}

func TestReadinessAsksForOneSettledReport(t *testing.T) {
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var options struct {
			Wait   bool   `json:"waitForChecks"`
			Target string `json:"target"`
		}
		if err := json.NewDecoder(req.Body).Decode(&options); err != nil || !options.Wait || options.Target != "local" {
			t.Errorf("readiness request = %+v, error = %v", options, err)
		}
		_, _ = w.Write([]byte(`{"status":"READINESS_STATE_READY","target":"local"}`))
	}))
	modes := cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)["ReadinessService.GetReadiness"], cliapp.ArgSchema{}, nil, core)
	if modes.HumanErr != nil || modes.JSONErr != nil {
		t.Fatalf("human = %v, json = %v", modes.HumanErr, modes.JSONErr)
	}
}
