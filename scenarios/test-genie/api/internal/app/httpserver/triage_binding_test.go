package httpserver

import (
	"context"
	"errors"
	"strings"
	"testing"

	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"test-genie/internal/remediation"
)

type stubTriageBindingCatalog struct {
	profiles     *apipb.ListProfilesResponse
	roles        *apipb.GetRolePolicyCatalogResponse
	profilesErr  error
	rolesErr     error
	profileCalls *int
	roleCalls    *int
}

func (s stubTriageBindingCatalog) ListProfiles(context.Context) (*apipb.ListProfilesResponse, error) {
	if s.profileCalls != nil {
		*s.profileCalls = *s.profileCalls + 1
	}
	return s.profiles, s.profilesErr
}

func (s stubTriageBindingCatalog) GetRoleCatalog(context.Context) (*apipb.GetRolePolicyCatalogResponse, error) {
	if s.roleCalls != nil {
		*s.roleCalls = *s.roleCalls + 1
	}
	return s.roles, s.rolesErr
}

func validTriageBindingCatalog() stubTriageBindingCatalog {
	return stubTriageBindingCatalog{
		profiles: &apipb.ListProfilesResponse{Total: 1, Profiles: []*domainpb.AgentProfile{{
			Id: "profile-id", ProfileKey: "demo/fixer", OwnerScenario: "demo", RoleRef: "code.smart",
			SkillPack: []string{"demo-fixer"}, SourcePath: ".vrooli/agent-manager/fixer.json",
			SourceHash: "source-hash", LastAppliedHash: "source-hash",
		}}},
		roles: &apipb.GetRolePolicyCatalogResponse{Catalog: &apipb.RolePolicyCatalog{
			Metadata: &apipb.RolePolicyCatalogMetadata{CatalogId: "roles-v1", UpdatedAt: "2026-12-12T17:00:00Z"},
			Roles:    []*apipb.RolePolicyDefinition{{RoleRef: "code.smart"}},
		}},
	}
}

func validTriageBindingOwner() *remediation.TriageOwner {
	return &remediation.TriageOwner{SkillID: "demo-fixer", ProfileKey: "demo/fixer", RoleRef: "code.smart"}
}

func TestResolveTriageOwnerValidatesScenarioProfileSkillAndRole(t *testing.T) {
	validation := resolveTriageOwner(context.Background(), validTriageBindingCatalog(), "demo", validTriageBindingOwner())
	if validation.Status != remediation.TriageStatusBound {
		t.Fatalf("validation = %+v, want bound", validation)
	}
	for _, evidence := range []string{"demo/fixer", "profile-id", "source-hash", "roles-v1", "2026-12-12T17:00:00Z"} {
		if !strings.Contains(validation.Source, evidence) {
			t.Errorf("validation source %q does not retain %q", validation.Source, evidence)
		}
	}
}

func TestResolveTriageOwnerKeepsDeclaredMemberUnknownWithoutMemberAuthority(t *testing.T) {
	owner := validTriageBindingOwner()
	owner.MemberRef = "scenario-qa/bug-investigator"
	validation := resolveTriageOwner(context.Background(), validTriageBindingCatalog(), "demo", owner)
	if validation.Status != remediation.TriageStatusUnknown || !strings.Contains(validation.Reason, "member identity") {
		t.Fatalf("validation = %+v, want unknown until member authority is available", validation)
	}
}

func TestResolveTriageOwnerRejectsMismatchedSourceDeclarations(t *testing.T) {
	tests := []struct {
		name   string
		owner  *remediation.TriageOwner
		change func(*apipb.ListProfilesResponse)
	}{
		{name: "wrong scenario", change: func(p *apipb.ListProfilesResponse) { p.Profiles[0].OwnerScenario = "other" }},
		{name: "wrong role", change: func(p *apipb.ListProfilesResponse) { p.Profiles[0].RoleRef = "analysis" }},
		{name: "skill not allowed", owner: &remediation.TriageOwner{SkillID: "other-skill", ProfileKey: "demo/fixer", RoleRef: "code.smart"}},
		{name: "role absent", change: func(p *apipb.ListProfilesResponse) { p.Profiles[0].RoleRef = "unknown.role" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			catalog := validTriageBindingCatalog()
			if tc.change != nil {
				tc.change(catalog.profiles)
			}
			owner := tc.owner
			if owner == nil {
				owner = validTriageBindingOwner()
			}
			validation := resolveTriageOwner(context.Background(), catalog, "demo", owner)
			if validation.Status != remediation.TriageStatusUnbound {
				t.Fatalf("validation = %+v, want unbound", validation)
			}
		})
	}
}

func TestResolveTriageOwnerPreservesUnknownForUnavailableOrAmbiguousCatalogs(t *testing.T) {
	tests := []struct {
		name    string
		prepare func() stubTriageBindingCatalog
	}{
		{name: "profile read failed", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.profilesErr = errors.New("offline")
			return c
		}},
		{name: "role read failed", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.rolesErr = errors.New("offline")
			return c
		}},
		{name: "duplicate profile key", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.profiles.Profiles = append(c.profiles.Profiles, c.profiles.Profiles[0])
			return c
		}},
		{name: "partial profile page", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.profiles.HasMore = true
			return c
		}},
		{name: "role catalog lacks revision provenance", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.roles.Catalog.Metadata.CatalogId = ""
			return c
		}},
		{name: "unreconciled profile source", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.profiles.Profiles[0].LastAppliedHash = "stale-source-hash"
			return c
		}},
		{name: "locally overridden profile", prepare: func() stubTriageBindingCatalog {
			c := validTriageBindingCatalog()
			c.profiles.Profiles[0].LocalOverride = true
			return c
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			validation := resolveTriageOwner(context.Background(), tc.prepare(), "demo", validTriageBindingOwner())
			if validation.Status != remediation.TriageStatusUnknown {
				t.Fatalf("validation = %+v, want unknown", validation)
			}
		})
	}
}

func TestResolveTriageOwnerRequiresCompleteReferences(t *testing.T) {
	validation := resolveTriageOwner(context.Background(), validTriageBindingCatalog(), "demo", &remediation.TriageOwner{ProfileKey: "demo/fixer"})
	if validation.Status != remediation.TriageStatusUnknown || !strings.Contains(validation.Reason, "requires explicit") {
		t.Fatalf("validation = %+v, want unknown with missing-reference reason", validation)
	}
}

func TestTriageBindingSnapshotReadsOwnerCatalogsOnceForManyFindings(t *testing.T) {
	profileCalls, roleCalls := 0, 0
	catalog := validTriageBindingCatalog()
	catalog.profileCalls, catalog.roleCalls = &profileCalls, &roleCalls
	snapshot := loadTriageBindingSnapshot(context.Background(), catalog)
	for i := 0; i < 20; i++ {
		validation := snapshot.resolve("demo", validTriageBindingOwner())
		if validation.Status != remediation.TriageStatusBound {
			t.Fatalf("finding %d validation = %+v, want bound", i, validation)
		}
	}
	if profileCalls != 1 || roleCalls != 1 {
		t.Fatalf("catalog reads = profiles:%d roles:%d, want one each", profileCalls, roleCalls)
	}
}
