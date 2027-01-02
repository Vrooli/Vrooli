package apppackage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/applist"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type compareAppSpec struct {
	Name       string
	Version    string
	Publisher  string
	ReleasedAt string
	Content    string
}

type compareCatalogSpec struct {
	Key          releasetest.Key
	OS           string
	Arch         string
	Private      bool
	Unqualified  bool
	EmbedStartup bool
	CheckSeed    string
	CheckedAt    time.Time
	PublicPEM    []byte
	Apps         []compareAppSpec
}

type compareBuilt struct {
	root    string
	pin     string
	key     releasetest.Key
	layout  applist.DesktopLayout
	digests map[string]string
	entries map[string]component.SignedEntry
}

func buildCompareCatalog(t *testing.T, spec compareCatalogSpec) compareBuilt {
	t.Helper()
	if spec.OS == "" {
		spec.OS = "windows"
	}
	if spec.Arch == "" {
		spec.Arch = "amd64"
	}
	publicPEM := spec.PublicPEM
	if publicPEM == nil {
		publicPEM = spec.Key.PublicPEM
	}
	root := filepath.Join(t.TempDir(), "catalog")
	fixed := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	checkedAt := spec.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	}
	seed := spec.CheckSeed
	if seed == "" {
		seed = "base"
	}
	built := compareBuilt{root: root, key: spec.Key, digests: map[string]string{}, entries: map[string]component.SignedEntry{}}
	layout := applist.DesktopLayout{
		Version: 1, OS: spec.OS, Arch: spec.Arch, Scenarios: "scenarios", Resources: "resources",
		Runtime: json.RawMessage(privateRuntimeSnapshot), Anchor: opaqueDigest(string(publicPEM)),
		Packages: map[string]applist.StagedPackage{}, Private: spec.Private,
	}
	list := &listv1.AppList{Sequence: 1, PublishedAt: timestamppb.New(fixed)}
	apps := append([]compareAppSpec(nil), spec.Apps...)
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	for _, app := range apps {
		version, publisher, releasedAt := app.Version, app.Publisher, app.ReleasedAt
		if version == "" {
			version = "0.0.1"
		}
		if publisher == "" {
			publisher = "Vrooli"
		}
		if releasedAt == "" {
			releasedAt = "2026-12-29T00:00:00Z"
		}
		tree := filepath.Join(t.TempDir(), app.Name)
		putFixtureFile(t, filepath.Join(tree, ".vrooli", "service.json"), []byte(`{"service":{"name":"`+app.Name+`"},"components":{"api":{"role":"api"},"ui":{"role":"ui"}}}`))
		content := app.Content
		if content == "" {
			content = "program for " + app.Name
		}
		binary := "api/" + app.Name + "-api"
		if spec.OS == "windows" {
			binary += ".exe"
		}
		putFixtureFile(t, filepath.Join(tree, filepath.FromSlash(binary)), []byte(content))
		putFixtureFile(t, filepath.Join(tree, "ui", "index.html"), []byte("<html>"+app.Name+"</html>"))
		archivePath := filepath.Join(t.TempDir(), app.Name+".tar.gz")
		entry, err := component.PackApp(tree, archivePath, component.Entry{
			Version: version, Publisher: publisher, OS: spec.OS, Arch: spec.Arch,
			License: "Private test only", ReleasedAt: releasedAt,
			Desktop: &component.DesktopLaunch{SchemaVersion: 1, Binary: binary, UI: "ui", Health: "/health"},
		})
		if err != nil {
			t.Fatal(err)
		}
		entry.ArtifactURL = "https://private-catalog.invalid/api/v1/apps/" + app.Name + "/releases/" + entry.SHA256 + "/file"
		var check component.StartCheck
		if !spec.Unqualified {
			check = component.StartCheck{
				SchemaVersion: 2, SHA256: entry.SHA256, Started: true, CheckedAt: checkedAt,
				OS: spec.OS, Arch: spec.Arch, TreeSHA256: entry.TreeSHA256, Isolation: component.DesktopIsolation(spec.OS),
			}
			if spec.OS == "windows" {
				check.Windows = component.WindowsIsolation{
					HostBuild: 26100, CheckerSHA256: opaqueDigest("checker:" + seed), SandboxSHA256: opaqueDigest("sandbox:" + seed),
					ConfigurationSHA256: opaqueDigest("configuration:" + seed), SessionSHA256: opaqueDigest("session:" + seed),
				}
			}
			if spec.EmbedStartup {
				entry.Startup = &check
			}
		}
		signed := spec.Key.Entry(t, entry)
		encoded, err := json.Marshal(signed)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := os.ReadFile(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Join("packages", entry.SHA256)
		putFixtureFile(t, filepath.Join(root, base+".entry.json"), encoded)
		putFixtureFile(t, filepath.Join(root, base+".tar.gz"), archive)
		part := applist.StagedPackage{Entry: opaqueDigest(string(encoded))}
		if !spec.Unqualified {
			started, err := json.MarshalIndent(check, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			started = append(started, '\n')
			putFixtureFile(t, filepath.Join(root, base, component.StartCheckFile), started)
			part.Started = opaqueDigest(string(started))
		}
		layout.Packages[entry.SHA256] = part
		built.digests[app.Name] = entry.SHA256
		built.entries[app.Name] = signed
		released, err := entry.Released()
		if err != nil {
			t.Fatal(err)
		}
		list.Apps = append(list.Apps, &listv1.ListedApp{Id: app.Name, Name: "The " + app.Name, Tagline: "Fixture.", Publisher: entry.Publisher,
			Price: listv1.AppPrice_APP_PRICE_INCLUDED, Packages: []*listv1.AppPackage{{Os: entry.OS, Arch: entry.Arch, Version: entry.Version,
				ReleasedAt: timestamppb.New(released), DownloadBytes: uint64(entry.Size), Sha256: entry.SHA256,
				EntryUrl: "https://private-catalog.invalid/api/v1/apps/" + app.Name + "/releases/" + entry.SHA256}}})
	}
	listBytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(spec.Key.List(t, list))
	if err != nil {
		t.Fatal(err)
	}
	layout.List = opaqueDigest(string(listBytes))
	putFixtureFile(t, filepath.Join(root, filepath.FromSlash(privateDesktopTrustFile)), publicPEM)
	putFixtureFile(t, filepath.Join(root, privateDesktopListFile), listBytes)
	written, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	putFixtureFile(t, filepath.Join(root, privateDesktopLayoutFile), written)
	built.layout = layout
	built.pin = opaqueDigest(string(written))
	return built
}

func compareInputs(from, to compareBuilt) CompareDesktopCatalogsRequest {
	return CompareDesktopCatalogsRequest{
		From: DesktopCatalogInput{Catalog: from.root, LayoutSHA256: from.pin},
		To:   DesktopCatalogInput{Catalog: to.root, LayoutSHA256: to.pin},
	}
}

func requireCompareRefusal(t *testing.T, result DesktopCatalogComparison, err error, code DesktopCatalogRefusalCode) *DesktopCatalogRefusal {
	t.Helper()
	if err == nil {
		t.Fatalf("comparison succeeded, want refusal %s: %+v", code, result)
	}
	var refusal *DesktopCatalogRefusal
	if !errors.As(err, &refusal) || refusal.Code != code {
		t.Fatalf("refusal = %#v, want code %s (err %v)", refusal, code, err)
	}
	if result.Allowed || result.TransferAuthorized || result.Refusal == nil || result.Refusal.Code != code {
		t.Fatalf("refused result = %+v", result)
	}
	return refusal
}

func TestCompareDesktopCatalogsClassifiesContinuityReadOnly(t *testing.T) {
	key := releasetest.NewKey(t)
	base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{
		{Name: "alpha"},
		{Name: "beta"},
		{Name: "delta", Content: "old delta"},
	}})
	candidate := buildCompareCatalog(t, compareCatalogSpec{Key: key, Private: true, Apps: []compareAppSpec{
		{Name: "gamma"},
		{Name: "alpha"},
		{Name: "delta", Version: "0.0.2", ReleasedAt: "2026-12-30T00:00:00Z", Content: "new delta"},
	}})
	beforeBase, beforeCandidate := fixtureSnapshot(t, base.root), fixtureSnapshot(t, candidate.root)
	result, err := CompareDesktopCatalogs(t.Context(), compareInputs(base, candidate))
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || !result.ReadOnly || result.TransferAuthorized || result.Refusal != nil || result.SchemaVersion != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(result.From.LayoutSHA256) != 64 || result.From.LayoutSHA256 != base.pin || result.To.LayoutSHA256 != candidate.pin ||
		result.From.OS != "windows" || result.From.Arch != "amd64" || result.From.Private || !result.To.Private ||
		result.From.Packages != 3 || result.To.Packages != 3 {
		t.Fatalf("summaries = %+v / %+v", result.From, result.To)
	}
	wantAuthority := sha256.Sum256(key.PublicPEM)
	if result.From.AuthoritySHA256 != hex.EncodeToString(wantAuthority[:]) || result.To.AuthoritySHA256 != result.From.AuthoritySHA256 {
		t.Fatalf("authority digests = %+v / %+v, want %x", result.From.AuthoritySHA256, result.To.AuthoritySHA256, wantAuthority)
	}
	want := []struct{ app, status, reason string }{
		{"alpha", "unchanged", "same_release"},
		{"beta", "removed", "not_in_candidate"},
		{"delta", "upgraded", "newer_release"},
		{"gamma", "added", "not_in_installed"},
	}
	if len(result.Apps) != len(want) {
		t.Fatalf("apps = %+v", result.Apps)
	}
	for i, row := range want {
		got := result.Apps[i]
		if got.App != row.app || got.Status != row.status || got.Reason != row.reason {
			t.Fatalf("app %d = %+v, want %+v", i, got, row)
		}
	}
	if result.Apps[2].FromVersion != "0.0.1" || result.Apps[2].ToVersion != "0.0.2" ||
		result.Apps[0].FromSHA256 != result.Apps[0].ToSHA256 || result.Apps[0].FromPublisher != "Vrooli" {
		t.Fatalf("app details = %+v", result.Apps)
	}
	again, err := CompareDesktopCatalogs(t.Context(), compareInputs(base, candidate))
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, _ := json.Marshal(result)
	secondJSON, _ := json.Marshal(again)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("comparison is not deterministic:\n%s\n%s", firstJSON, secondJSON)
	}
	if !mapsEqual(beforeBase, fixtureSnapshot(t, base.root)) || !mapsEqual(beforeCandidate, fixtureSnapshot(t, candidate.root)) {
		t.Fatal("comparison modified a catalog")
	}
}

func TestCompareDesktopCatalogsRefusesAuthorityChangesWithMatchingFacts(t *testing.T) {
	apps := []compareAppSpec{{Name: "alpha"}}
	base := buildCompareCatalog(t, compareCatalogSpec{Key: releasetest.NewKey(t), Apps: apps})
	other := buildCompareCatalog(t, compareCatalogSpec{Key: releasetest.NewKey(t), Apps: apps})
	if base.digests["alpha"] != other.digests["alpha"] {
		t.Fatalf("fixture package digests differ: %s / %s", base.digests["alpha"], other.digests["alpha"])
	}
	result, err := CompareDesktopCatalogs(t.Context(), compareInputs(base, other))
	refusal := requireCompareRefusal(t, result, err, DesktopCatalogAuthorityChanged)
	if refusal.Reason == "" || result.From.AuthoritySHA256 == result.To.AuthoritySHA256 {
		t.Fatalf("authority refusal = %+v, summaries %+v / %+v", refusal, result.From, result.To)
	}

	key := releasetest.NewKey(t)
	exactBase := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: apps})
	sameKeyChangedBytes := append(append([]byte{}, key.PublicPEM...), '\n')
	exactOther := buildCompareCatalog(t, compareCatalogSpec{Key: key, PublicPEM: sameKeyChangedBytes, Apps: apps})
	if exactBase.digests["alpha"] != exactOther.digests["alpha"] {
		t.Fatalf("exact-bytes fixture package digests differ: %s / %s", exactBase.digests["alpha"], exactOther.digests["alpha"])
	}
	result, err = CompareDesktopCatalogs(t.Context(), compareInputs(exactBase, exactOther))
	requireCompareRefusal(t, result, err, DesktopCatalogAuthorityChanged)
	if result.From.AuthoritySHA256 == result.To.AuthoritySHA256 {
		t.Fatalf("changed key bytes kept the same authority digest %s", result.From.AuthoritySHA256)
	}
}

func TestCompareDesktopCatalogsRefusesTargetQualificationAndInputChanges(t *testing.T) {
	ctx := t.Context()
	key := releasetest.NewKey(t)
	apps := []compareAppSpec{{Name: "alpha"}}
	base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: apps})
	t.Run("wrong target", func(t *testing.T) {
		other := buildCompareCatalog(t, compareCatalogSpec{Key: key, OS: "linux", Arch: "amd64", Apps: apps})
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, other))
		requireCompareRefusal(t, result, err, DesktopCatalogWrongTarget)
		if result.From.OS != "windows" || result.To.OS != "linux" {
			t.Fatalf("targets = %+v / %+v", result.From, result.To)
		}
	})
	t.Run("unqualified candidate", func(t *testing.T) {
		other := buildCompareCatalog(t, compareCatalogSpec{Key: key, Private: true, Unqualified: true, Apps: apps})
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, other))
		refusal := requireCompareRefusal(t, result, err, DesktopCatalogUnqualified)
		if refusal.Side != "to" || refusal.App != "alpha" {
			t.Fatalf("unqualified refusal = %+v", refusal)
		}
	})
	t.Run("layout pin changed", func(t *testing.T) {
		req := compareInputs(base, base)
		req.From.LayoutSHA256 = strings.Repeat("0", 64)
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInputChanged)
	})
	t.Run("layout bytes changed under pin", func(t *testing.T) {
		root := copyFixtureDir(t, base.root)
		path := filepath.Join(root, privateDesktopLayoutFile)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
			t.Fatal(err)
		}
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInputChanged)
	})
	t.Run("missing pin", func(t *testing.T) {
		req := compareInputs(base, base)
		req.To.LayoutSHA256 = ""
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInvalidInput)
	})
	t.Run("invalid archive bytes", func(t *testing.T) {
		root := copyFixtureDir(t, base.root)
		path := filepath.Join(root, "packages", base.digests["alpha"]+".tar.gz")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		raw[len(raw)-1] ^= 1
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: root, LayoutSHA256: base.pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInvalid)
	})
}

func rewriteCatalogLayout(t *testing.T, root string, mutate func(*applist.DesktopLayout)) string {
	t.Helper()
	path := filepath.Join(root, privateDesktopLayoutFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var layout applist.DesktopLayout
	if err := json.Unmarshal(raw, &layout); err != nil {
		t.Fatal(err)
	}
	mutate(&layout)
	written, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	putFixtureFile(t, path, written)
	return opaqueDigest(string(written))
}

func TestCompareDesktopCatalogsRequalificationKeepsUnchanged(t *testing.T) {
	ctx := t.Context()
	key := releasetest.NewKey(t)
	t.Run("public signed startup proof", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, EmbedStartup: true, CheckSeed: "worker-one",
			CheckedAt: time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC), Apps: []compareAppSpec{{Name: "alpha"}}})
		candidate := buildCompareCatalog(t, compareCatalogSpec{Key: key, EmbedStartup: true, CheckSeed: "worker-two",
			CheckedAt: time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC), Apps: []compareAppSpec{{Name: "alpha"}}})
		if base.digests["alpha"] != candidate.digests["alpha"] {
			t.Fatalf("fixture package digests differ: %s / %s", base.digests["alpha"], candidate.digests["alpha"])
		}
		if base.entries["alpha"].Entry.Startup == nil || candidate.entries["alpha"].Entry.Startup == nil ||
			*base.entries["alpha"].Entry.Startup == *candidate.entries["alpha"].Entry.Startup {
			t.Fatal("fixture did not carry distinct validated startup proofs")
		}
		beforeBase, beforeCandidate := fixtureSnapshot(t, base.root), fixtureSnapshot(t, candidate.root)
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, candidate))
		if err != nil {
			t.Fatal(err)
		}
		if !result.Allowed || result.TransferAuthorized || len(result.Apps) != 1 ||
			result.Apps[0].Status != "unchanged" || result.Apps[0].Reason != "same_release" ||
			result.Apps[0].FromSHA256 != result.Apps[0].ToSHA256 {
			t.Fatalf("requalified comparison = %+v", result)
		}
		if !mapsEqual(beforeBase, fixtureSnapshot(t, base.root)) || !mapsEqual(beforeCandidate, fixtureSnapshot(t, candidate.root)) {
			t.Fatal("requalified comparison modified a catalog")
		}
	})
	t.Run("private stage receipt", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Private: true, CheckSeed: "worker-one",
			CheckedAt: time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC), Apps: []compareAppSpec{{Name: "alpha"}}})
		candidate := buildCompareCatalog(t, compareCatalogSpec{Key: key, Private: true, CheckSeed: "worker-two",
			CheckedAt: time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC), Apps: []compareAppSpec{{Name: "alpha"}}})
		if base.digests["alpha"] != candidate.digests["alpha"] || base.pin == candidate.pin {
			t.Fatalf("fixture did not requalify the same archive: %s / %s", base.digests["alpha"], candidate.digests["alpha"])
		}
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, candidate))
		if err != nil {
			t.Fatal(err)
		}
		if !result.Allowed || len(result.Apps) != 1 || result.Apps[0].Status != "unchanged" || result.Apps[0].Reason != "same_release" {
			t.Fatalf("requalified private comparison = %+v", result)
		}
	})
}

func TestCompareDesktopCatalogsRefusesChangedSameReleaseDowngradeAndPublisher(t *testing.T) {
	ctx := t.Context()
	key := releasetest.NewKey(t)
	t.Run("same digest with changed signed metadata", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{Name: "alpha"}}})
		root := copyFixtureDir(t, base.root)
		digest := base.digests["alpha"]
		signed := base.entries["alpha"]
		signed.Entry.License = "Changed metadata only"
		changed := key.Entry(t, signed.Entry)
		encoded, err := json.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		putFixtureFile(t, filepath.Join(root, "packages", digest+".entry.json"), encoded)
		pin := rewriteCatalogLayout(t, root, func(layout *applist.DesktopLayout) {
			part := layout.Packages[digest]
			part.Entry = opaqueDigest(string(encoded))
			layout.Packages[digest] = part
		})
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: root, LayoutSHA256: pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		refusal := requireCompareRefusal(t, result, err, DesktopCatalogSameReleaseChange)
		if refusal.App != "alpha" || len(result.Apps) != 1 || result.Apps[0].Status != "incompatible" || result.Apps[0].Reason != string(DesktopCatalogSameReleaseChange) {
			t.Fatalf("same-release result = %+v, refusal = %+v", result.Apps, refusal)
		}
		if result.Apps[0].FromSHA256 != result.Apps[0].ToSHA256 {
			t.Fatal("fixture did not keep the same package digest")
		}
	})
	t.Run("tampered signed entry", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{Name: "alpha"}}})
		root := copyFixtureDir(t, base.root)
		digest := base.digests["alpha"]
		signed := base.entries["alpha"]
		signed.Entry.Publisher = "Tampered"
		encoded, err := json.Marshal(signed)
		if err != nil {
			t.Fatal(err)
		}
		putFixtureFile(t, filepath.Join(root, "packages", digest+".entry.json"), encoded)
		pin := rewriteCatalogLayout(t, root, func(layout *applist.DesktopLayout) {
			part := layout.Packages[digest]
			part.Entry = opaqueDigest(string(encoded))
			layout.Packages[digest] = part
		})
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: root, LayoutSHA256: pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInvalid)
	})
	t.Run("mismatched stage proof", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, EmbedStartup: true, Apps: []compareAppSpec{{Name: "alpha"}}})
		root := copyFixtureDir(t, base.root)
		digest := base.digests["alpha"]
		startedPath := filepath.Join(root, "packages", digest, component.StartCheckFile)
		startedRaw, err := os.ReadFile(startedPath)
		if err != nil {
			t.Fatal(err)
		}
		var check component.StartCheck
		if err := json.Unmarshal(startedRaw, &check); err != nil {
			t.Fatal(err)
		}
		check.CheckedAt = check.CheckedAt.Add(time.Hour)
		changedStarted, err := json.MarshalIndent(check, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		changedStarted = append(changedStarted, '\n')
		putFixtureFile(t, startedPath, changedStarted)
		pin := rewriteCatalogLayout(t, root, func(layout *applist.DesktopLayout) {
			part := layout.Packages[digest]
			part.Started = opaqueDigest(string(changedStarted))
			layout.Packages[digest] = part
		})
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: root, LayoutSHA256: pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInvalid)
	})
	t.Run("invalid stage proof", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Private: true, Apps: []compareAppSpec{{Name: "alpha"}}})
		root := copyFixtureDir(t, base.root)
		digest := base.digests["alpha"]
		startedPath := filepath.Join(root, "packages", digest, component.StartCheckFile)
		startedRaw, err := os.ReadFile(startedPath)
		if err != nil {
			t.Fatal(err)
		}
		var check component.StartCheck
		if err := json.Unmarshal(startedRaw, &check); err != nil {
			t.Fatal(err)
		}
		check.Windows.SessionSHA256 = "not-a-digest"
		changedStarted, err := json.MarshalIndent(check, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		changedStarted = append(changedStarted, '\n')
		putFixtureFile(t, startedPath, changedStarted)
		pin := rewriteCatalogLayout(t, root, func(layout *applist.DesktopLayout) {
			part := layout.Packages[digest]
			part.Started = opaqueDigest(string(changedStarted))
			layout.Packages[digest] = part
		})
		req := CompareDesktopCatalogsRequest{
			From: DesktopCatalogInput{Catalog: base.root, LayoutSHA256: base.pin},
			To:   DesktopCatalogInput{Catalog: root, LayoutSHA256: pin},
		}
		result, err := CompareDesktopCatalogs(ctx, req)
		requireCompareRefusal(t, result, err, DesktopCatalogInvalid)
	})
	t.Run("equal release time with changed package", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{Name: "alpha", Content: "old"}}})
		other := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{Name: "alpha", Content: "new"}}})
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, other))
		requireCompareRefusal(t, result, err, DesktopCatalogSameReleaseChange)
	})
	t.Run("downgrade", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{
			Name: "alpha", Version: "0.0.2", ReleasedAt: "2026-12-30T00:00:00Z", Content: "new",
		}}})
		other := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{
			Name: "alpha", Version: "0.0.1", ReleasedAt: "2026-12-29T00:00:00Z", Content: "old",
		}}})
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, other))
		requireCompareRefusal(t, result, err, DesktopCatalogDowngrade)
	})
	t.Run("publisher change", func(t *testing.T) {
		base := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{Name: "alpha"}}})
		other := buildCompareCatalog(t, compareCatalogSpec{Key: key, Apps: []compareAppSpec{{
			Name: "alpha", Publisher: "Other", ReleasedAt: "2026-12-30T00:00:00Z", Content: "new",
		}}})
		result, err := CompareDesktopCatalogs(ctx, compareInputs(base, other))
		refusal := requireCompareRefusal(t, result, err, DesktopCatalogPublisherChanged)
		if refusal.App != "alpha" || len(result.Apps) != 1 || result.Apps[0].Status != "incompatible" {
			t.Fatalf("publisher result = %+v, refusal = %+v", result.Apps, refusal)
		}
	})
}
