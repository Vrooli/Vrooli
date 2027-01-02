package deployments

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/servicetoken"
	s2cdeploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	identityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/identity"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestListScenarioDeploymentsUsesScopedIdentityAndReturnsExactTargetKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vrooli.scenario_to_cloud.v1.deployments.DeploymentsService/ListDeployments" {
			t.Errorf("path=%q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer s2c-read-token" {
			t.Errorf("authorization=%q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("decode request: %v", err)
		}
		var request s2cdeploymentsv1.ListDeploymentsRequest
		if err := proto.Unmarshal(body, &request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if request.GetScenarioId() != "landing-page-business-suite" || request.GetPageSize() != 100 {
			t.Errorf("request=%+v", &request)
		}
		response, err := proto.Marshal(&s2cdeploymentsv1.ListDeploymentsResponse{SchemaVersion: "1", Deployments: []*s2cdeploymentsv1.DeploymentSummary{{Ref: &identityv1.DeploymentRef{Id: "dep-1", ScenarioId: "landing-page-business-suite", Environment: "production", Target: &identityv1.TargetRef{MachineId: "node-1", Locator: &identityv1.TargetLocator{Host: "198.51.100.4", User: "root", Workdir: "/srv/app"}}}, Name: "LPBS production", Status: "healthy", Domain: "example.test", LastDeployedAt: timestamppb.New(time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC))}}})
		if err != nil {
			t.Errorf("encode response: %v", err)
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(response)
	}))
	defer server.Close()

	client := NewHTTPCloudHealthClientAt(server.URL, nil)
	client.serviceTokens = servicetoken.New(servicetoken.Config{
		Name:       "test S2C reader",
		Expect:     servicetoken.ExpectIdentity(deploymentManagerS2CReadPrincipal, deploymentManagerS2CAudience, "scenario-to-cloud:read"),
		Credential: func(context.Context) (string, error) { return "principal-credential", nil },
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{
			AccessToken: "s2c-read-token", ExpiresAt: time.Now().Add(time.Minute),
			Subject: deploymentManagerS2CReadPrincipal, Audience: deploymentManagerS2CAudience,
			Scopes: []string{"scenario-to-cloud:read"},
		}, nil
	}))
	got, err := client.ListScenarioDeployments(context.Background(), "landing-page-business-suite")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].DeploymentID != "dep-1" || got[0].TargetID != "machine:node-1" || got[0].ScenarioID != "landing-page-business-suite" || got[0].Environment != "production" {
		t.Fatalf("deployments=%+v", got)
	}
	if got[0].LastDeployed == nil || !got[0].LastDeployed.Equal(time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("last deployed=%v", got[0].LastDeployed)
	}
}

func TestListScenarioDeploymentsFailsWithoutScopedCredentialBeforeNetwork(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := NewHTTPCloudHealthClientAt(server.URL, nil)
	client.serviceTokens = deploymentManagerScenarioToCloudTokens()
	_, err := client.ListScenarioDeployments(context.Background(), "app")
	if err == nil || called {
		t.Fatalf("missing principal err=%v, network called=%v", err, called)
	}
}
