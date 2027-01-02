package deployment

import (
	"context"
	"testing"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/secrets"
)

func TestEnsureSecretsAvailableHydratesExplicitlyEmptyManifest(t *testing.T) {
	fetcher := &secretsFetcherForHydrationTest{
		response: &secrets.ManagerResponse{BundleSecrets: []domain.BundleSecretPlan{{
			ID:         "service-secret",
			Class:      domain.SecretClassPerInstallGenerated,
			Required:   true,
			Target:     domain.BundleSecretTarget{Type: "env", Name: "LPBS_SERVICE_SECRET"},
			Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/app", Field: "service-secret"},
		}}},
	}
	o := &Orchestrator{secretsFetcher: fetcher}
	manifest := domain.CloudManifest{
		Scenario: domain.ManifestScenario{ID: "app"},
		Secrets:  &domain.ManifestSecrets{},
	}

	if err := o.ensureSecretsAvailable(context.Background(), &manifest, nil, "dep-1", func(string, string, string) {}); err != nil {
		t.Fatalf("ensure secrets: %v", err)
	}
	if fetcher.calls != 1 {
		t.Fatalf("secrets fetch calls = %d, want 1", fetcher.calls)
	}
	if manifest.Secrets == nil || len(manifest.Secrets.BundleSecrets) != 1 {
		t.Fatalf("manifest was not hydrated: %+v", manifest.Secrets)
	}
}

type secretsFetcherForHydrationTest struct {
	response *secrets.ManagerResponse
	calls    int
}

func (f *secretsFetcherForHydrationTest) FetchBundleSecrets(context.Context, string, string, []string) (*secrets.ManagerResponse, error) {
	f.calls++
	return f.response, nil
}

func (*secretsFetcherForHydrationTest) HealthCheck(context.Context) error { return nil }

// The retained manifest can carry a scenario-declared plan that names the same
// credential descriptor as a resource-declared plan under a different id. The
// hydrated result must not declare that descriptor twice, or the credential
// authority refuses the operation before any effect.
func TestEnsureSecretsAvailableDedupesRetainedDescriptorCollision(t *testing.T) {
	fetcher := &secretsFetcherForHydrationTest{
		response: &secrets.ManagerResponse{BundleSecrets: []domain.BundleSecretPlan{{
			ID:         "52bdc1f9-404b-4fd9-aa53-5cbeb9eafdea",
			Class:      domain.SecretClassPerInstallGenerated,
			Required:   true,
			Target:     domain.BundleSecretTarget{Type: "env", Name: "POSTGRES_PASSWORD"},
			Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/postgres", Field: "password"},
		}}},
	}
	o := &Orchestrator{secretsFetcher: fetcher}
	manifest := domain.CloudManifest{
		Scenario: domain.ManifestScenario{ID: "app"},
		Secrets: &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{
			{
				ID: "postgres_postgres_password", Class: domain.SecretClassPerInstallGenerated, Required: true,
				Target:     domain.BundleSecretTarget{Type: "env", Name: "POSTGRES_PASSWORD"},
				Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/postgres", Field: "password"},
			},
			{
				ID: "remote-profile-service-secret", Class: domain.SecretClassPerInstallGenerated, Required: true,
				Target:     domain.BundleSecretTarget{Type: "env", Name: "LPBS_SERVICE_SECRET"},
				Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/landing-page-business-suite", Field: "service-secret"},
			},
		}},
		LocalCredentialHandoffs: []domain.LocalCredentialHandoff{{SecretID: "remote-profile-service-secret"}},
	}

	if err := o.ensureSecretsAvailable(context.Background(), &manifest, nil, "dep-1", func(string, string, string) {}); err != nil {
		t.Fatalf("ensure secrets: %v", err)
	}
	if manifest.Secrets == nil {
		t.Fatal("manifest was not hydrated")
	}
	seen := map[string]int{}
	for _, plan := range manifest.Secrets.BundleSecrets {
		seen[bundleSecretAddress(plan)]++
	}
	if seen["vrooli/postgres:password"] != 1 {
		t.Fatalf("postgres descriptor declared %d times: %+v", seen["vrooli/postgres:password"], manifest.Secrets.BundleSecrets)
	}
	if seen["vrooli/landing-page-business-suite:service-secret"] != 1 {
		t.Fatalf("handoff descriptor missing: %+v", manifest.Secrets.BundleSecrets)
	}
}
