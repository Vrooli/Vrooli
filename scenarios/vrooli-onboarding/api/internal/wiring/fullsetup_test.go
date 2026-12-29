package wiring

import (
	"context"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/fullsetup"
)

func TestFullSetupSourcesReuseManagedServerConfigurationOnly(t *testing.T) {
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Other/Repo")
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", "")
	sources := fullSetupSources()
	if len(sources) != 1 || sources[0].ID != "signed" || sources[0].ReleaseURL != "https://github.com/Other/Repo/releases/download" || sources[0].Files != "" {
		t.Fatalf("sources = %+v", sources)
	}
	dir := t.TempDir()
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", dir)
	sources = fullSetupSources()
	if len(sources) != 2 || sources[1].ID != "media" || sources[1].Files != dir || sources[1].ReleaseURL != "" {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestFullSetupConfirmUsesCurrentAccountAuthority(t *testing.T) {
	service := FullSetup(nil)
	if service == nil || service.Driver == nil || service.Authorize == nil {
		t.Fatal("production full setup wiring is incomplete")
	}
	if _, ok := service.Driver.(*fullsetup.LocalDriver); !ok {
		t.Fatalf("driver = %T, want releaseinstall-backed local driver", service.Driver)
	}
	if err := service.Authorize(context.Background()); err == nil {
		t.Fatal("anonymous caller could confirm a full setup")
	}
	person := func(scopes ...string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "person", Verified: true,
			Source: identity.SourcePersonalLocal, Scopes: scopes,
		})
	}
	if err := service.Authorize(person("vrooli-onboarding:read")); err == nil {
		t.Fatal("a look-only person could confirm a full setup")
	}
	agent := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "agent", Verified: true,
		Source: identity.SourceAgentProvenance, Scopes: []string{authz.MutationCapability},
	})
	if err := service.Authorize(agent); err == nil {
		t.Fatal("an agent could confirm a full setup")
	}
	if err := service.Authorize(person(authz.MutationCapability)); err != nil {
		t.Fatalf("a person who may change was refused: %v", err)
	}
}
