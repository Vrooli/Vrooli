package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appinstall"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
)

type sourceOffers struct{ apps *appinstall.Apps }

func (o sourceOffers) Library(ctx context.Context) (appinstall.Library, error) {
	return o.apps.Library(ctx)
}

type quietRuntime struct{}

func (quietRuntime) Running(context.Context, string) (bool, error)              { return false, nil }
func (quietRuntime) Start(context.Context, string, string) error                { return nil }
func (quietRuntime) Stop(context.Context, string) error                         { return nil }
func (quietRuntime) EnsureCommand(context.Context, string) error                { return nil }
func (quietRuntime) RemoveCommand(context.Context, string) error                { return nil }
func (quietRuntime) Missing(context.Context, []byte) ([]appinstall.Need, error) { return nil, nil }
func (quietRuntime) Provide(context.Context, []byte, []appinstall.Need) error   { return nil }
func (quietRuntime) Refusal(context.Context, string) (string, error)            { return "", nil }

func sourceStage(t *testing.T, key releasetest.Key, day int, says string) string {
	t.Helper()
	tree := filepath.Join(t.TempDir(), "tree")
	write := func(rel, content string) {
		path := filepath.Join(tree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".vrooli/service.json", `{"service":{"name":"poet"},"components":{"api":{}}}`)
	write("says", says)
	archive := filepath.Join(t.TempDir(), "component.tar.gz")
	entry, err := component.PackApp(tree, archive, component.Entry{
		Version: "1.0.0", Publisher: "Vrooli", OS: "linux", Arch: "amd64", License: "MIT",
		ArtifactURL: "https://example.test/package", ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := json.Marshal(key.Entry(t, entry))
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(t.TempDir(), "stage")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "component.tar.gz"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "entry.signed.json"), signed, 0o600); err != nil {
		t.Fatal(err)
	}
	return stage
}

func TestOnboardingPlannerAndInstallerAcquireLocalSourceWithoutCatalog(t *testing.T) {
	w := newWorld(t)
	repocontracttest.WriteRepoContract(t, w.root, "scenarios")
	key := releasetest.NewKey(t)
	site := releasetest.NewSite(t, key)
	apps, err := appinstall.Open(appinstall.Options{
		Root: w.root, Home: w.library.Files.Home, Runtime: quietRuntime{},
		Key: site.Key.PublicPEM, Site: site.URL, OS: "linux", Arch: "amd64",
	})
	if err != nil {
		t.Fatal(err)
	}
	w.library.Offers = sourceOffers{apps: apps}
	w.library.Sources = NewPackageSources(apps)
	location := sourceStage(t, key, 1, "poet")
	planner := &Planner{Library: w.library, Packages: apps, Host: hostGaps{}}
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "poet", Source: location}}}
	plan, err := planner.Plan(t.Context(), []*libraryv1.Wish{wish})
	if err != nil || len(plan.Blockers) != 0 {
		t.Fatalf("plan blockers = %v, err = %v", plan.Blockers, err)
	}
	var packageStep *Step
	for i := range plan.Steps {
		if plan.Steps[i].Action == apply.AddPackage {
			packageStep = &plan.Steps[i]
		}
	}
	if packageStep == nil || packageStep.Change.GetSubjectName() != "poet" || packageStep.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE {
		t.Fatalf("package step = %+v", packageStep)
	}
	encoded, err := json.Marshal(packageStep.Change)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), location) {
		t.Fatalf("public change leaked locator: %s", encoded)
	}
	agreed, err := apply.ReadAgreedPackage(packageStep.Value)
	if err != nil {
		t.Fatal(err)
	}
	if outcome, err := apps.Apply(t.Context(), agreed.Wish, agreed.Digest, nil); err != nil || outcome.Sentence == "" {
		t.Fatalf("apply = %+v, %v", outcome, err)
	}
	provenance, err := apps.Provenance(t.Context(), "poet")
	if err != nil || !provenance.Installed || provenance.Kind != appinstall.SourceLocalFile {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}
	// A real update from a newer signed package works without any catalog list.
	newer := sourceStage(t, key, 2, "poet updated")
	updateWish := &libraryv1.Wish{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "poet", Source: newer}}}
	updated, err := planner.Plan(t.Context(), []*libraryv1.Wish{updateWish})
	if err != nil || len(updated.Blockers) != 0 {
		t.Fatalf("update blockers = %v, err = %v", updated.Blockers, err)
	}
	var updateStep *Step
	for i := range updated.Steps {
		if updated.Steps[i].Action == apply.UpdatePackage {
			updateStep = &updated.Steps[i]
		}
	}
	if updateStep == nil || updateStep.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE {
		t.Fatalf("update step = %+v", updateStep)
	}
	agreed, err = apply.ReadAgreedPackage(updateStep.Value)
	if err != nil {
		t.Fatal(err)
	}
	if outcome, err := apps.Apply(t.Context(), agreed.Wish, agreed.Digest, nil); err != nil || outcome.Sentence == "" {
		t.Fatalf("update apply = %+v, %v", outcome, err)
	}
	after, err := apps.Provenance(t.Context(), "poet")
	if err != nil || !after.Installed || after.ReleaseID == provenance.ReleaseID {
		t.Fatalf("updated provenance = %+v, %v", after, err)
	}
}
