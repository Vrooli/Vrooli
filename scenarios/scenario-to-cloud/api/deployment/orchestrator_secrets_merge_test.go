package deployment

import (
	"testing"

	"scenario-to-cloud/domain"
)

func plan(id string, logicalID, field string) domain.BundleSecretPlan {
	return domain.BundleSecretPlan{
		ID:         id,
		Class:      "per_install_generated",
		Required:   true,
		Descriptor: &domain.DescriptorAddress{LogicalID: logicalID, Field: field},
		Target:     domain.BundleSecretTarget{Type: "env", Name: field},
	}
}

// A resource-declared plan and a manifest-declared plan can name the same
// descriptor with different ids. Declaring both collides at binding time, so
// the merge must drop the retained duplicate by address, not just by id.
func TestMergeBundleSecretsDropsDescriptorCollision(t *testing.T) {
	base := []domain.BundleSecretPlan{plan("52bdc1f9-404b-4fd9-aa53-5cbeb9eafdea", "vrooli/postgres", "password")}
	retained := &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{
		plan("postgres_postgres_password", "vrooli/postgres", "password"),
		plan("remote-profile-service-secret", "vrooli/landing-page-business-suite", "service-secret"),
	}}
	merged := mergeBundleSecrets(base, retained)
	if len(merged) != 2 {
		t.Fatalf("merged count = %d, want 2 (base + one retained): %+v", len(merged), merged)
	}
	seen := map[string]int{}
	for _, p := range merged {
		seen[bundleSecretAddress(p)]++
	}
	for address, count := range seen {
		if count != 1 {
			t.Fatalf("descriptor %s declared %d times", address, count)
		}
	}
	if seen["vrooli/postgres:password"] != 1 {
		t.Fatalf("postgres descriptor missing or duplicated: %v", seen)
	}
	if seen["vrooli/landing-page-business-suite:service-secret"] != 1 {
		t.Fatalf("handoff descriptor missing: %v", seen)
	}
}

func TestMergeBundleSecretsDropsDuplicateID(t *testing.T) {
	base := []domain.BundleSecretPlan{plan("dup", "scenario/a", "field")}
	retained := &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{plan("dup", "scenario/b", "other")}}
	merged := mergeBundleSecrets(base, retained)
	if len(merged) != 1 || merged[0].ID != "dup" {
		t.Fatalf("duplicate id was not deduped: %+v", merged)
	}
}

func TestMergeBundleSecretsWithoutRetainedReturnsBaseCopy(t *testing.T) {
	base := []domain.BundleSecretPlan{plan("a", "scenario/a", "field")}
	merged := mergeBundleSecrets(base, nil)
	if len(merged) != 1 {
		t.Fatalf("merged count = %d, want 1", len(merged))
	}
	merged[0].ID = "mutated"
	if base[0].ID != "a" {
		t.Fatal("merge mutated the input slice")
	}
}
