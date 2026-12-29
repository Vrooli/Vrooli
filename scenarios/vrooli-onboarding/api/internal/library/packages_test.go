package library

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
)

type fakeSourceOperator struct {
	inspectApp, inspectLocation string
	offer                       appinstall.SourcePackage
	provenance                  appinstall.Provenance
	planWish                    appinstall.Wish
	applyWish                   appinstall.Wish
	applyDigest                 string
}

func (f *fakeSourceOperator) Refresh(context.Context) (appinstall.SiteStatus, error) {
	return appinstall.SiteStatus{}, nil
}
func (f *fakeSourceOperator) Plan(_ context.Context, wish appinstall.Wish) (appinstall.Plan, error) {
	f.planWish = wish
	return appinstall.Plan{Wish: wish, Digest: "digest", Sentences: []string{"Added."}}, nil
}
func (f *fakeSourceOperator) Apply(_ context.Context, wish appinstall.Wish, digest string, _ func(appinstall.Progress)) (appinstall.Outcome, error) {
	f.applyWish, f.applyDigest = wish, digest
	return appinstall.Outcome{App: wish.App, Sentence: "Done."}, nil
}
func (f *fakeSourceOperator) InspectSource(_ context.Context, app, location string) (appinstall.SourcePackage, error) {
	f.inspectApp, f.inspectLocation = app, location
	return f.offer, nil
}
func (f *fakeSourceOperator) Provenance(_ context.Context, app string) (appinstall.Provenance, error) {
	return f.provenance, nil
}

type nonSourceOperator struct{ appinstall.Operator }

func TestPackageSourcesAdapterMapsAndKeepsLocationPrivate(t *testing.T) {
	if NewPackageSources(nil) != nil || NewPackageSources(nonSourceOperator{}) != nil {
		t.Fatal("an operator without source support exposed package sources")
	}
	released := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	operator := &fakeSourceOperator{
		offer: appinstall.SourcePackage{AppID: "tides", Name: "Tides", Publisher: "A", Version: "1.0.0",
			Kind: appinstall.SourceHTTPSLink, Fingerprint: "fp", ReleasedAt: released, DownloadBytes: 10, ExpandedBytes: 20,
			Compatible: true, Proof: true, Installed: true, CanUpdate: true},
		provenance: appinstall.Provenance{App: "tides", Installed: true, Kind: appinstall.SourceLocalFile, Fingerprint: "fp",
			Publisher: "A", Version: "1.0.0", ReleaseID: "1.0.0-abc"},
	}
	sources := NewPackageSources(operator)
	offer, err := sources.InspectPackageSource(context.Background(), PackageSourceRequest{AppID: "tides", Location: "/private/pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if operator.inspectApp != "tides" || operator.inspectLocation != "/private/pkg" {
		t.Fatalf("inspect asked for %q, %q", operator.inspectApp, operator.inspectLocation)
	}
	if offer.Kind != PackageSourceHTTPSLink || offer.Fingerprint != "fp" || !offer.Compatible || !offer.Proof || !offer.Installed || !offer.CanUpdate {
		t.Fatalf("offer = %+v", offer)
	}
	encoded, _ := json.Marshal(offer)
	if strings.Contains(string(encoded), "/private/pkg") || strings.Contains(string(encoded), "https://") {
		t.Fatalf("offer leaked locator: %s", encoded)
	}
	provenance, err := sources.PackageProvenance(context.Background(), "tides")
	if err != nil || provenance.Kind != PackageSourceLocalFile || provenance.Fingerprint != "fp" || !provenance.Installed || provenance.ReleaseID != "1.0.0-abc" {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}
	wish := appinstall.Wish{Action: appinstall.ActionUpdate, App: "tides"}
	if _, err := sources.PlanPackageSource(context.Background(), wish, "/private/newer"); err != nil {
		t.Fatal(err)
	}
	if operator.planWish.Source != "/private/newer" || operator.planWish.App != "tides" {
		t.Fatalf("plan wish = %+v", operator.planWish)
	}
	if _, err := sources.ApplyPackageSource(context.Background(), wish, "/private/newer", "digest", nil); err != nil {
		t.Fatal(err)
	}
	if operator.applyWish.Source != "/private/newer" || operator.applyDigest != "digest" {
		t.Fatalf("apply wish = %+v, digest %q", operator.applyWish, operator.applyDigest)
	}
	if _, err := sources.PackageProvenance(context.Background(), "missing"); err != nil {
		t.Fatalf("unexpected provenance error: %v", err)
	}
}

type capturingSourcePlans struct {
	got appinstall.Wish
	err error
}

func (p *capturingSourcePlans) Plan(_ context.Context, wish appinstall.Wish) (appinstall.Plan, error) {
	p.got = wish
	if p.err != nil {
		return appinstall.Plan{}, p.err
	}
	made := appinstall.Plan{Wish: wish, Digest: "package", Sentences: []string{"Added from source."},
		To: &appinstall.Release{DownloadBytes: 40, SourceKind: appinstall.SourceLocalFile, SourceFingerprint: "fp"}}
	return made, nil
}

type fakePackageSources struct {
	offer PackageSourceOffer
	err   error
}

func (f fakePackageSources) InspectPackageSource(context.Context, PackageSourceRequest) (PackageSourceOffer, error) {
	return f.offer, f.err
}
func (f fakePackageSources) PlanPackageSource(context.Context, appinstall.Wish, string) (appinstall.Plan, error) {
	return appinstall.Plan{}, f.err
}
func (f fakePackageSources) ApplyPackageSource(context.Context, appinstall.Wish, string, string, func(appinstall.Progress)) (appinstall.Outcome, error) {
	return appinstall.Outcome{}, f.err
}
func (f fakePackageSources) PackageProvenance(context.Context, string) (PackageProvenance, error) {
	return PackageProvenance{}, f.err
}

func TestPlannerSourceAddIntroducesUnknownAppWithoutCatalog(t *testing.T) {
	w := newWorld(t)
	capturing := &capturingSourcePlans{}
	p := planner(w)
	p.Packages = capturing
	p.Library.Sources = fakePackageSources{offer: PackageSourceOffer{
		AppID: "poet", Name: "Poet", Publisher: "Vrooli", Version: "1.0.0",
		Kind: PackageSourceLocalFile, Fingerprint: "fp", Compatible: true, Proof: true,
	}}
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "poet", Source: "/private/source/stage"}}}
	plan := w.plan(p, wish)
	if len(plan.Blockers) != 0 || capturing.got.Source != "/private/source/stage" {
		t.Fatalf("blockers = %v, installer wish = %+v", plan.Blockers, capturing.got)
	}
	var found *Step
	for i := range plan.Steps {
		if plan.Steps[i].Action == apply.AddPackage {
			found = &plan.Steps[i]
			break
		}
	}
	if found == nil || found.Change.GetSubjectName() != "Poet" || found.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE || found.Change.GetSourceFingerprint() != "fp" {
		t.Fatalf("step = %+v", found)
	}
	var public []*libraryv1.Change
	for _, step := range plan.Steps {
		public = append(public, step.Change)
	}
	encoded, err := json.Marshal(public)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "/private/source") {
		t.Fatalf("public plan leaked source: %s", encoded)
	}
}

func TestPlannerKeepsPrivateSourceForMediaButRedactsOutput(t *testing.T) {
	w := newWorld(t)
	w.offer("poet", "Vrooli", "", "", 40)
	p := planner(w)
	capturing := &capturingSourcePlans{}
	p.Packages = capturing
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "poet", Source: "/private/source/stage"}}}
	plan := w.plan(p, wish)
	if len(plan.Blockers) != 0 || capturing.got.Source != "/private/source/stage" {
		t.Fatalf("blockers = %v, installer wish = %+v", plan.Blockers, capturing.got)
	}
	var step *Step
	for i := range plan.Steps {
		if plan.Steps[i].Action == apply.AddPackage {
			step = &plan.Steps[i]
			break
		}
	}
	if step == nil || step.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE || step.Change.GetSourceFingerprint() != "fp" {
		t.Fatalf("step = %+v", step)
	}
	if strings.Contains(step.Change.GetSentence(), "/private/source") {
		t.Fatalf("change sentence leaked source: %q", step.Change.GetSentence())
	}
	agreed, err := apply.ReadAgreedPackage(step.Value)
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Wish != capturing.got || agreed.Wish.Source != "/private/source/stage" || agreed.Digest != "package" {
		t.Fatalf("agreed = %+v", agreed)
	}
	// The private locator is only in the server-side apply record; the public
	// change carries only the opaque fingerprint.
	encoded, err := json.Marshal(step.Change)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "/private/source") {
		t.Fatalf("public change leaked source: %s", encoded)
	}
}
