package deployments

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type cloudDeploymentReaderFake struct {
	items  []CloudDeploymentOption
	sample string
}

func (f *cloudDeploymentReaderFake) ListScenarioDeployments(_ context.Context, scenarioID string) ([]CloudDeploymentOption, error) {
	f.sample = scenarioID
	return f.items, nil
}

func TestCloudDeploymentsRequiresReadAndExactScenario(t *testing.T) {
	last := time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)
	reader := &cloudDeploymentReaderFake{items: []CloudDeploymentOption{{DeploymentID: "dep-1", ScenarioID: "landing-page-business-suite", Environment: "production", TargetID: "machine:node-1", Name: "LPBS", Status: "healthy", LastDeployed: &last}}}
	h := NewCloudDeploymentsHandler(CloudInventory{Reader: reader}, func(*http.Request) error { return errors.New("denied") })
	request := httptest.NewRequest(http.MethodGet, "/api/v1/cloud/deployments?scenario_id=landing-page-business-suite", nil)
	response := httptest.NewRecorder()
	h.List(response, request)
	if response.Code != http.StatusForbidden || reader.sample != "" {
		t.Fatalf("unauthorized list status=%d forwarded scenario=%q", response.Code, reader.sample)
	}

	h = NewCloudDeploymentsHandler(CloudInventory{Reader: reader}, nil)
	request = httptest.NewRequest(http.MethodGet, "/api/v1/cloud/deployments", nil)
	response = httptest.NewRecorder()
	h.List(response, request)
	if response.Code != http.StatusBadRequest || reader.sample != "" {
		t.Fatalf("missing scenario status=%d forwarded scenario=%q", response.Code, reader.sample)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/cloud/deployments?scenario_id=landing-page-business-suite", nil)
	response = httptest.NewRecorder()
	h.List(response, request)
	if response.Code != http.StatusOK || reader.sample != "landing-page-business-suite" {
		t.Fatalf("authorized list status=%d forwarded scenario=%q body=%s", response.Code, reader.sample, response.Body.String())
	}
	body := response.Body.String()
	for _, want := range []string{`"deployment_id":"dep-1"`, `"target_id":"machine:node-1"`, `"last_deployed_at":"2026-12-09T01:00:00Z"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("response %q missing %q", body, want)
		}
	}
	for _, forbidden := range []string{"private-key", "password", "locator"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked forbidden locator detail %q: %s", forbidden, body)
		}
	}
}

func TestCloudSetupReceivesEmptyInventoryArray(t *testing.T) {
	w := httptest.NewRecorder()
	NewCloudDeploymentsHandler(CloudInventory{Reader: &cloudDeploymentReaderFake{}}, nil).List(w, httptest.NewRequest(http.MethodGet, "/api/v1/cloud/deployments?scenario_id=web-console", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"deployments":[]`) {
		t.Fatalf("setup inventory %s", w.Body.String())
	}
}

type missingCloudReader struct{}

func (missingCloudReader) ListScenarioDeployments(context.Context, string) ([]CloudDeploymentOption, error) {
	return nil, errors.Join(errCloudReaderIdentity, errors.New("sensitive provider details"))
}

func TestMissingCloudReaderAsksForAccessWithoutExposingCredentials(t *testing.T) {
	w := httptest.NewRecorder()
	NewCloudDeploymentsHandler(CloudInventory{Reader: missingCloudReader{}}, nil).List(w, httptest.NewRequest(http.MethodGet, "/api/v1/cloud/deployments?scenario_id=landing-page-business-suite", nil))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "sensitive") || !strings.Contains(w.Body.String(), "read access") {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
}
