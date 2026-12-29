package wiring

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
)

func TestManagedReleaseSourcesComeFromServerConfigurationOnly(t *testing.T) {
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Other/Repo")
	sources := managedReleaseSources()
	if len(sources) != 1 || sources[0].ID != "signed" || sources[0].BaseURL != "https://github.com/Other/Repo/releases/download" ||
		!strings.Contains(sources[0].Detail, "publisher sha256:") {
		t.Fatalf("sources = %+v", sources)
	}
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "bad repo with spaces")
	if got := managedReleaseSources()[0].BaseURL; got != "https://github.com/Vrooli/Vrooli/releases/download" {
		t.Fatalf("unsafe repository accepted: %q", got)
	}
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", "relative/folder")
	if len(managedReleaseSources()) != 1 {
		t.Fatal("relative media path accepted")
	}
	dir := t.TempDir()
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", dir)
	sources = managedReleaseSources()
	if len(sources) != 2 || sources[1].ID != "media" || sources[1].Files != dir {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestCurrentAccountAuthorityNeedsAVerifiedHumanWhoMayChange(t *testing.T) {
	if currentAccountAuthority(context.Background()) == nil {
		t.Fatal("anonymous caller could confirm a release")
	}
	person := func(scopes ...string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "person", Verified: true,
			Source: identity.SourcePersonalLocal, Scopes: scopes,
		})
	}
	if currentAccountAuthority(person("vrooli-onboarding:read")) == nil {
		t.Fatal("a look-only person could confirm a release")
	}
	agent := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "agent", Verified: true,
		Source: identity.SourceAgentProvenance, Scopes: []string{authz.MutationCapability},
	})
	if currentAccountAuthority(agent) == nil {
		t.Fatal("an agent could confirm a release")
	}
	if err := currentAccountAuthority(person(authz.MutationCapability)); err != nil {
		t.Fatalf("a person who may change was refused: %v", err)
	}
}

func TestManagedSuggestsTheInstalledReleaseTagOnDesktopBundles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Desktop app bundles do not receive VROOLI_ROOT.
	t.Setenv("VROOLI_ROOT", "")
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: "v1.2.3", Revision: strings.Repeat("a", 40),
		InstallDir: filepath.Join(home, "release"), BinaryPath: filepath.Join(home, "release", "vrooli"),
		RunsFrom: filepath.Join(home, "release"),
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	service := Managed(nil)
	if service.SuggestedVersion == nil {
		t.Fatal("production wiring did not supply the release tag resolver")
	}
	if got := service.SuggestedVersion(); got != "v1.2.3" {
		t.Fatalf("suggested release = %q, want v1.2.3", got)
	}
}
