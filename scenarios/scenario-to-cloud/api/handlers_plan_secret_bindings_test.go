package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
	manifestpkg "scenario-to-cloud/manifest"
	"scenario-to-cloud/release"
	"scenario-to-cloud/releasesvc"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

// gitFixtureRepo lays out the release fixture repository and commits it, so a
// release built from it records a clean source commit. A release-based
// candidate update refuses a release whose source commit or cleanliness is
// unknown, which is the provenance the review binds.
func gitFixtureRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeRepoContractFixture(t, root)
	writeFileBytes(t, root, ".vrooli/service.json", []byte(`{"version":"2.0.0"}`))
	writeFileBytes(t, root, "go.mod", []byte("module fixture\n\ngo 1.24.0\n"))
	writeFileBytes(t, root, "go.work", []byte("go 1.24.0\n"))
	writeFileBytes(t, root, "scenarios/app/README.md", []byte("app\n"))
	writeFileBytes(t, root, "scenarios/app/.vrooli/service.json", []byte(`{"version":"2.0.0"}`))
	writeFileBytes(t, root, "scenarios/vrooli-autoheal/README.md", []byte("autoheal\n"))
	writeFileBytes(t, root, "scenarios/vrooli-autoheal/.vrooli/service.json", []byte(`{"version":"2.0.0","service":{"name":"vrooli-autoheal"}}`))
	writeFileBytes(t, root, "resources/store/README.md", []byte("store\n"))
	writeFileBytes(t, root, "resources/store/resource.json", []byte(`{"name":"store"}`))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.test",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("add", "--all")
	git("commit", "--quiet", "--message", "fixture")
	return root
}

// TestReleaseCandidateUpdatePreservesDeploymentSecretBindings is the
// regression test for WS-52 b2: the `--release-digest` route proposes the
// bundle's manifest, and a bundle never carries secret material by design, so
// the reviewed plan dropped credentials.provision and the staged record lost
// the deployment's runtime bindings. The deployment's own bindings are the
// authority and must survive a release-based update.
func TestReleaseCandidateUpdatePreservesDeploymentSecretBindings(t *testing.T) {
	srv, repo, db, _ := planTestServer(t, "release-secret-bindings")
	root := gitFixtureRepo(t)
	native, err := filepath.Abs(filepath.Join("release", "testdata", "nativecli"))
	if err != nil {
		t.Fatal(err)
	}
	srv.releaseSvc = releasesvc.New(releasesvc.Config{
		RepoRoot: root, StoreDir: t.TempDir(),
		NativeCLI: release.NativeCLIOptions{ModuleDir: native, Package: "."},
		TrustMode: release.TrustDevelopmentLocal,
	})

	// The deployment's configuration, and the bindings the deployment owns.
	// The candidate release is built from the same configuration with no
	// secret plan, exactly as a bundle is.
	configuration := domain.CloudManifest{
		Version:      "1.0.0",
		Environment:  "production",
		Target:       domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10", Port: 22, User: "root", Workdir: "/root/Vrooli"}},
		Scenario:     domain.ManifestScenario{ID: "app"},
		Dependencies: domain.ManifestDependencies{Scenarios: []string{"app"}, Resources: []string{"store"}, ClosureDigest: "sha256:" + strings.Repeat("c", 64)},
		Bundle:       domain.ManifestBundle{IncludePackages: true, IncludeAutoheal: true, Scenarios: []string{"app"}, Resources: []string{"store"}},
		Ports:        domain.ManifestPorts{"ui": 3000, "api": 3001},
		Edge:         domain.ManifestEdge{Domain: "app.example.test", Caddy: domain.ManifestCaddy{Enabled: true}},
	}
	deploymentManifest := configuration
	deploymentManifest.Secrets = &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{
		{
			ID: "postgres-password", Class: "per_install_generated", Required: true,
			Target:     domain.BundleSecretTarget{Type: "env", Name: "POSTGRES_PASSWORD"},
			Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/postgres", Field: "password"},
		},
		{
			ID: "service-secret", Class: "per_install_generated", Required: true,
			Target:     domain.BundleSecretTarget{Type: "env", Name: "SERVICE_SECRET"},
			Descriptor: &domain.DescriptorAddress{LogicalID: "vrooli/app", Field: "service-secret"},
			Generator:  map[string]any{"type": "random", "length": 64, "charset": "hex"},
		},
	}}

	rel, err := srv.releaseSvc.Build(context.Background(), releasesvc.BuildRequest{Manifest: configuration, GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatalf("build release: %v", err)
	}
	if rel.Inputs.Source.Dirty || rel.Inputs.Source.Commit == "" {
		t.Fatalf("the fixture release must be clean and revision-pinned: %+v", rel.Inputs.Source)
	}
	// The release's own configuration digest must not carry secrets: the
	// deployed configuration is preserved by definition, not by copying.
	if rel.Manifest.ConfigurationDigest != mustConfigurationDigest(t, configuration) {
		t.Fatal("the fixture release configuration digest changed with the secret plan")
	}

	manifestRaw, err := json.Marshal(deploymentManifest)
	if err != nil {
		t.Fatal(err)
	}
	currentBundle := strings.Repeat("a", 64)
	observedAt := time.Now().UTC().Add(-time.Minute)
	if err := repo.CreateDeployment(context.Background(), &domain.Deployment{
		ID: "dep-release-bindings", Name: "app", ScenarioID: "app", Environment: "production",
		Status: domain.StatusDeployed, Manifest: manifestRaw, BundleSHA256: &currentBundle,
		LastDeployedAt: &observedAt, CreatedAt: observedAt, UpdatedAt: observedAt,
	}); err != nil {
		t.Fatalf("seed deployment: %v", err)
	}
	stored, err := repo.GetDeployment(context.Background(), "dep-release-bindings")
	if err != nil {
		t.Fatal(err)
	}
	stored.BundleSHA256, stored.LastDeployedAt = &currentBundle, &observedAt
	if err := repo.UpdateDeployment(context.Background(), stored); err != nil {
		t.Fatalf("record the serving observation: %v", err)
	}

	compiled, apiErr := srv.compileCandidateUpdate(context.Background(), &deploymentsv1.PreviewDeploymentUpdateRequest{
		DeploymentId: "dep-release-bindings", TargetId: "host:203.0.113.10",
		CandidateId: "release-candidate-bindings", CandidateReleaseDigest: rel.Digest,
		CandidateSourceRevision: rel.Inputs.Source.Commit, DataCompatibility: "unknown",
	})
	if apiErr != nil {
		t.Fatalf("compile release candidate update: %v", apiErr)
	}
	if compiled.Manifest.Secrets == nil || len(compiled.Manifest.Secrets.BundleSecrets) != 2 {
		t.Fatalf("the deployment's runtime secret bindings were dropped: %+v", compiled.Manifest.Secrets)
	}
	if got, want := string(mustJSON(t, compiled.Manifest.Secrets)), string(mustJSON(t, deploymentManifest.Secrets)); got != want {
		t.Fatalf("the deployment's bindings changed:\n got %s\nwant %s", got, want)
	}
	// Preserving the bindings must not move the configuration identity: the
	// digest excludes secrets, so the reviewed configuration is the release's.
	if digest := mustConfigurationDigest(t, compiled.Manifest); digest != rel.Manifest.ConfigurationDigest {
		t.Fatalf("preserving the bindings changed the configuration digest: %s vs %s", digest, rel.Manifest.ConfigurationDigest)
	}
	// The plan must still provision them.
	provisioned := ""
	for _, action := range compiled.Plan.Actions {
		if action.ID == execplan.OpCredentialsProvision {
			provisioned = action.Inputs["descriptors"]
		}
	}
	if !strings.Contains(provisioned, "postgres-password") || !strings.Contains(provisioned, "service-secret") {
		t.Fatalf("the reviewed plan does not provision the deployment's bindings: %q", provisioned)
	}
	if n := countOperations(t, db); n != 0 {
		t.Fatalf("a preview admitted %d operations", n)
	}
}

// TestReleaseCandidateUpdateKeepsACandidateThatDeclaresItsOwnBindings proves
// the preservation rule only fills a gap: a candidate that declares bindings
// keeps them.
func TestReleaseCandidateUpdateKeepsACandidateThatDeclaresItsOwnBindings(t *testing.T) {
	bound := domain.CloudManifest{Secrets: &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{{ID: "deployment-binding"}}}}
	proposed := domain.CloudManifest{Secrets: &domain.ManifestSecrets{BundleSecrets: []domain.BundleSecretPlan{{ID: "candidate-binding"}}}}
	preserveDeploymentSecretBindings(&proposed, bound)
	if len(proposed.Secrets.BundleSecrets) != 1 || proposed.Secrets.BundleSecrets[0].ID != "candidate-binding" {
		t.Fatalf("a declared candidate binding was replaced: %+v", proposed.Secrets)
	}
	empty := domain.CloudManifest{}
	preserveDeploymentSecretBindings(&empty, bound)
	if empty.Secrets == nil || empty.Secrets.BundleSecrets[0].ID != "deployment-binding" {
		t.Fatalf("an undeclared candidate binding was not filled from the deployment: %+v", empty.Secrets)
	}
	preserveDeploymentSecretBindings(nil, bound)
}

func mustConfigurationDigest(t *testing.T, manifest domain.CloudManifest) string {
	t.Helper()
	// The build normalizes the manifest before it digests it, so the
	// comparison must use the same normalized form.
	normalized, _ := manifestpkg.ValidateAndNormalize(manifest)
	digest, err := release.ConfigurationDigest(normalized)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}
