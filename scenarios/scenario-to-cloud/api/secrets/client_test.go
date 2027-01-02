package secrets

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"scenario-to-cloud/domain"
)

func TestTransformSecretsPreservesGeneratedCredentialIdentity(t *testing.T) {
	plans := transformSecrets([]ManagerSecret{{
		ID:               "postgres-password",
		SecretKey:        "POSTGRES_PASSWORD",
		SecretType:       "password",
		Classification:   "infrastructure",
		HandlingStrategy: "generate",
		LogicalID:        "vrooli/postgres",
		Field:            "password",
		Required:         true,
	}}, "tier-4-saas")

	if len(plans) != 1 {
		t.Fatalf("got %d plans, want 1", len(plans))
	}
	plan := plans[0]
	if plan.Class != domain.SecretClassPerInstallGenerated {
		t.Fatalf("class = %q, want %q", plan.Class, domain.SecretClassPerInstallGenerated)
	}
	if plan.Descriptor == nil {
		t.Fatal("generated plan lost its credential descriptor")
	}
	if plan.Descriptor.LogicalID != "vrooli/postgres" || plan.Descriptor.Field != "password" {
		t.Fatalf("descriptor = %+v, want logical_id=vrooli/postgres field=password", plan.Descriptor)
	}
	if got, want := plan.Target.Name, "POSTGRES_PASSWORD"; got != want {
		t.Fatalf("target = %q, want %q", got, want)
	}
}

type planResolver struct{ base string }

func (r planResolver) ResolveScenarioURLDefault(_ context.Context, name string) (string, error) {
	if name != "deployment-manager" {
		return "", fmt.Errorf("unexpected plan owner %q", name)
	}
	return r.base, nil
}

func TestCloudReadsDeploymentManagerPlan(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/deployment/secrets/demo" || r.URL.Query().Get("tier") != "tier-4-saas" || r.URL.Query().Get("resources") != "postgres" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected plan request %v", r.URL)
		}
		_, _ = w.Write([]byte(`{"scenario":"demo","tier":"tier-4-saas","secrets":[{"id":"postgres_postgres_password","secret_key":"POSTGRES_PASSWORD","secret_type":"password","logical_id":"vrooli/postgres","field":"password","handling_strategy":"generate","generator_template":{"type":"random","length":25}}]}`))
	}))
	defer s.Close()
	client := &Client{httpClient: s.Client(), resolver: planResolver{s.URL}}
	m, err := client.FetchBundleSecrets(context.Background(), "demo", "", []string{"postgres"})
	if err != nil || len(m.BundleSecrets) != 1 || m.BundleSecrets[0].Descriptor == nil || m.BundleSecrets[0].Descriptor.Field != "password" {
		t.Fatal(m, err)
	}
}

func TestDelegatedTierNeverGeneratesReplacement(t *testing.T) {
	plans := transformSecrets([]ManagerSecret{{ID: "vault_token", SecretKey: "VAULT_TOKEN", Classification: "infrastructure", HandlingStrategy: "delegate"}}, "tier-4-saas")
	if len(plans) != 1 || plans[0].Class != "remote_fetch" {
		t.Fatalf("delegated plan %+v", plans)
	}
}
