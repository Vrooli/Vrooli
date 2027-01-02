package scenarioruntime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apihealth "github.com/vrooli/api-core/health"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestArtifactHealthUsesEachDeclaredResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity := "selected"
		if r.URL.Path == "/old" {
			identity = "stale"
		}
		_ = json.NewEncoder(w).Encode(apihealth.Response{
			Service: "transfer", Timestamp: time.Now().Format(time.RFC3339), Status: apihealth.StatusHealthy, Readiness: true,
			BuildIdentity: "selected", ArtifactBuildIdentity: identity, StartOperationID: "start",
		})
	}))
	defer server.Close()
	for _, tc := range []struct {
		name     string
		bindings map[int]string
		stale    bool
	}{
		{"first response unrelated", map[int]string{1: "relay"}, false},
		{"unrelated current cannot hide stale", map[int]string{2: "relay"}, true},
		{"two current", map[int]string{0: "render", 1: "relay"}, false},
		{"stale second", map[int]string{0: "render", 2: "relay"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &scenario.HealthConfig{Checks: []scenario.HealthCheck{
				{Target: server.URL + "/current"},
				{Target: server.URL + "/current"},
				{Target: server.URL + "/old"},
			}}
			if tc.name == "first response unrelated" {
				h.Checks[0].Target = server.URL + "/old"
			}
			snapshot := (HealthProbe{}).Probe(t.Context(), HealthProbeInput{HealthConfig: h, ExpectedBuildIdentity: "selected", ExpectedStartOperationID: "start", ArtifactChecks: tc.bindings})
			if snapshot.Status != HealthStatusHealthy {
				t.Fatalf("unexpected health: %+v", snapshot)
			}
			err := snapshot.VerifyArtifacts(tc.bindings, "selected")
			if tc.stale {
				if err == nil || !strings.Contains(err.Error(), "relay") {
					t.Fatalf("wrong rejection: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
