package apppackage

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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

const privateRuntimeSnapshot = `{"version":1,"runtime_home":{"dir_name":".vrooli","env_overrides":[],"entries":{"state":{"path":"state","kind":"dir","regenerable":false,"owner":"control_plane","protected":true,"cleanup":"never"}},"scoped":{}}}`

type privateFixture struct {
	root     string
	sha256   string
	pin      string
	key      releasetest.Key
	digests  map[string]string
	archives map[string][]byte
}

func putFixtureFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func makePrivateFixture(t *testing.T) *privateFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "catalog")
	key := releasetest.NewKey(t)
	fixed := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	f := &privateFixture{root: root, key: key, digests: map[string]string{}, archives: map[string][]byte{}}
	layout := privateDesktopLayout{Version: 1, OS: "windows", Arch: "amd64", Scenarios: "scenarios", Resources: "resources",
		Runtime: json.RawMessage(privateRuntimeSnapshot), Anchor: opaqueDigest(string(key.PublicPEM)), Packages: map[string]privateStagedPackage{}, Private: true}
	list := &listv1.AppList{Sequence: 1, PublishedAt: timestamppb.New(fixed)}
	for _, name := range []string{"alpha", "beta"} {
		tree := filepath.Join(t.TempDir(), name)
		putFixtureFile(t, filepath.Join(tree, ".vrooli", "service.json"), []byte(`{"service":{"name":"`+name+`"},"components":{"api":{"role":"api"},"ui":{"role":"ui"}}}`))
		putFixtureFile(t, filepath.Join(tree, "api", name+"-api.exe"), []byte("program for "+name))
		putFixtureFile(t, filepath.Join(tree, "ui", "index.html"), []byte("<html>"+name+"</html>"))
		archivePath := filepath.Join(t.TempDir(), name+".tar.gz")
		entry, err := component.PackApp(tree, archivePath, component.Entry{Version: "0.0.1", Publisher: "Vrooli", OS: "windows", Arch: "amd64",
			License: "Private test only", ReleasedAt: "2026-12-29T00:00:00Z",
			Desktop: &component.DesktopLaunch{SchemaVersion: 1, Binary: "api/" + name + "-api.exe", UI: "ui", Health: "/health"}})
		if err != nil {
			t.Fatal(err)
		}
		entry.ArtifactURL = "https://private-catalog.invalid/api/v1/apps/" + name + "/releases/" + entry.SHA256 + "/file"
		signed := key.Entry(t, entry)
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
		f.digests[name] = entry.SHA256
		f.archives[entry.SHA256] = archive
		layout.Packages[entry.SHA256] = privateStagedPackage{Entry: opaqueDigest(string(encoded))}
		released, err := entry.Released()
		if err != nil {
			t.Fatal(err)
		}
		list.Apps = append(list.Apps, &listv1.ListedApp{Id: name, Name: "The " + name, Tagline: "Fixture.", Publisher: entry.Publisher,
			Price: listv1.AppPrice_APP_PRICE_INCLUDED, Packages: []*listv1.AppPackage{{Os: entry.OS, Arch: entry.Arch, Version: entry.Version,
				ReleasedAt: timestamppb.New(released), DownloadBytes: uint64(entry.Size), Sha256: entry.SHA256,
				EntryUrl: "https://private-catalog.invalid/api/v1/apps/" + name + "/releases/" + entry.SHA256}}})
	}
	listBytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(key.List(t, list))
	if err != nil {
		t.Fatal(err)
	}
	layout.List = opaqueDigest(string(listBytes))
	putFixtureFile(t, filepath.Join(root, "install", "vrooli-release.pub"), key.PublicPEM)
	putFixtureFile(t, filepath.Join(root, "app-list.pb"), listBytes)
	written, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	putFixtureFile(t, filepath.Join(root, "desktop.v1.json"), written)
	f.sha256 = opaqueDigest(string(written))
	f.pin = opaqueDigest(string(written))
	return f
}

func fixtureSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = opaqueDigest(string(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func copyFixtureDir(t *testing.T, source string) string {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "catalog")
	err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil || rel == "." {
			return err
		}
		if entry.Name() == ".started.lock" {
			return nil
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(dest, rel), 0700)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dest
}

func TestPrivateCatalogPrepareExtractsExactUnsignedStages(t *testing.T) {
	ctx := t.Context()
	f := makePrivateFixture(t)
	before := fixtureSnapshot(t, f.root)
	out := filepath.Join(t.TempDir(), "stages")
	result, err := PreparePrivateDesktopCatalog(ctx, f.root, f.pin, out)
	if err != nil {
		t.Fatal(err)
	}
	if result.LayoutSHA256 != f.pin || result.OS != "windows" || result.Arch != "amd64" || len(result.Stages) != 2 {
		t.Fatalf("prepare result = %+v", result)
	}
	for i, name := range []string{"alpha", "beta"} {
		stage := result.Stages[i]
		if stage.App != name || stage.SHA256 != f.digests[name] || stage.Stage != filepath.Join(out, name) {
			t.Fatalf("stage %d = %+v", i, stage)
		}
		entries, err := os.ReadDir(stage.Stage)
		if err != nil || len(entries) != 2 {
			t.Fatalf("stage contents = %v, %v", entries, err)
		}
		rawEntry, err := os.ReadFile(filepath.Join(stage.Stage, EntryFile))
		if err != nil {
			t.Fatal(err)
		}
		var entry component.Entry
		if err := json.Unmarshal(rawEntry, &entry); err != nil {
			t.Fatal(err)
		}
		if entry.ArtifactURL != "" || entry.StandaloneURL != "" || entry.Startup != nil || entry.Desktop == nil {
			t.Fatalf("staged entry was not cleared: %+v", entry)
		}
		if err := entry.ValidateStagedApp(); err != nil {
			t.Fatal(err)
		}
		archive, err := os.ReadFile(filepath.Join(stage.Stage, ArchiveFile))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(archive, f.archives[f.digests[name]]) {
			t.Fatalf("%s archive bytes changed", name)
		}
	}
	if after := fixtureSnapshot(t, f.root); !mapsEqual(before, after) {
		t.Fatal("prepare modified the original private catalog")
	}
	if _, err := PreparePrivateDesktopCatalog(ctx, f.root, f.pin, out); err == nil {
		t.Fatal("prepare replaced an existing output")
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func TestPrivateCatalogRejectsMalformedAndMismatchedInputs(t *testing.T) {
	ctx := t.Context()
	base := makePrivateFixture(t)
	prepare := func(t *testing.T, root, pin string) error {
		t.Helper()
		_, err := PreparePrivateDesktopCatalog(ctx, root, pin, filepath.Join(t.TempDir(), "out"))
		return err
	}
	if err := prepare(t, base.root, strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong layout digest accepted")
	}
	nonPrivate := copyFixtureDir(t, base.root)
	raw, err := os.ReadFile(filepath.Join(nonPrivate, "desktop.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var layout privateDesktopLayout
	if err := json.Unmarshal(raw, &layout); err != nil {
		t.Fatal(err)
	}
	layout.Private = false
	changed, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	putFixtureFile(t, filepath.Join(nonPrivate, "desktop.v1.json"), changed)
	if err := prepare(t, nonPrivate, opaqueDigest(string(changed))); err == nil || !strings.Contains(err.Error(), "authorized release signing") {
		t.Fatalf("non-private catalog = %v", err)
	}
	for name, change := range map[string]func(string){
		"layout": func(root string) {
			path := filepath.Join(root, "desktop.v1.json")
			raw, _ := os.ReadFile(path)
			_ = os.WriteFile(path, append(raw, ' '), 0600)
		},
		"entry": func(root string) {
			path := filepath.Join(root, "packages", base.digests["alpha"]+".entry.json")
			raw, _ := os.ReadFile(path)
			_ = os.WriteFile(path, append(raw, ' '), 0600)
		},
		"archive": func(root string) {
			path := filepath.Join(root, "packages", base.digests["alpha"]+".tar.gz")
			raw, _ := os.ReadFile(path)
			raw[len(raw)-1] ^= 1
			_ = os.WriteFile(path, raw, 0600)
		},
		"list": func(root string) {
			path := filepath.Join(root, "app-list.pb")
			raw, _ := os.ReadFile(path)
			raw[len(raw)-1] ^= 1
			_ = os.WriteFile(path, raw, 0600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyFixtureDir(t, base.root)
			change(root)
			if err := prepare(t, root, base.pin); err == nil {
				t.Fatalf("changed %s accepted", name)
			}
		})
	}
}

func TestPrivateCatalogReassemblePinsAcceptedProof(t *testing.T) {
	ctx := t.Context()
	f := makePrivateFixture(t)
	base := t.TempDir()
	stagesRoot := filepath.Join(base, "stages")
	prepared, err := PreparePrivateDesktopCatalog(ctx, f.root, f.pin, stagesRoot)
	if err != nil {
		t.Fatal(err)
	}
	stages := []string{prepared.Stages[0].Stage, prepared.Stages[1].Stage}
	w := workerIdentity{SchemaVersion: 1, OS: "windows", Arch: "amd64", WorkerSHA256: opaqueDigest("approved host"),
		CheckerSHA256: opaqueDigest("approved checker"), HostBuild: 26100, SandboxSHA256: opaqueDigest("signed sandbox")}
	workerFile := filepath.Join(base, "worker.json")
	identity := handoffFile(t, workerFile, w)
	packet := filepath.Join(base, "request")
	requestSHA, err := PrepareDesktopHandoff(ctx, stages, workerFile, identity, packet)
	if err != nil {
		t.Fatal(err)
	}
	r, err := openRequest(ctx, packet, requestSHA)
	if err != nil {
		t.Fatal(err)
	}
	checkedAt := time.Now().UTC().Truncate(time.Second)
	result := workerResult{SchemaVersion: 1, RequestSHA256: requestSHA, Worker: w}
	for _, entry := range r.entries {
		result.Checks = append(result.Checks, component.StartCheck{SchemaVersion: 2, SHA256: entry.SHA256, Started: true,
			CheckedAt: checkedAt, OS: w.OS, Arch: w.Arch, TreeSHA256: entry.TreeSHA256, Isolation: component.DesktopIsolation(w.OS),
			Windows: component.WindowsIsolation{HostBuild: w.HostBuild, CheckerSHA256: w.CheckerSHA256, SandboxSHA256: w.SandboxSHA256,
				ConfigurationSHA256: opaqueDigest("configuration"), SessionSHA256: opaqueDigest(entry.ID)}})
	}
	resultFile := filepath.Join(base, "result.json")
	resultSHA := handoffFile(t, resultFile, result)
	before := fixtureSnapshot(t, f.root)

	reassemble := func(t *testing.T, out string, actualStages []string, resultHash string) (PrivateDesktopCatalog, error) {
		t.Helper()
		return ReassemblePrivateDesktopCatalog(ctx, f.root, f.pin, packet, requestSHA, resultFile, resultHash, actualStages, out)
	}
	if _, err := reassemble(t, filepath.Join(base, "before-accept"), stages, resultSHA); err == nil {
		t.Fatal("reassembled without accepted startup evidence")
	}
	if err := AcceptDesktopHandoff(ctx, packet, requestSHA, resultFile, resultSHA, stages); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDesktopHandoffAcceptance(ctx, packet, requestSHA, resultFile, resultSHA, stages); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(base, "qualified")
	assembled, err := reassemble(t, out, stages, resultSHA)
	if err != nil {
		t.Fatal(err)
	}
	if assembled.Catalog != out || assembled.SourceLayoutSHA256 != f.pin || assembled.LayoutSHA256 == f.pin ||
		assembled.Included != 2 || assembled.Started != 2 || !assembled.Private || assembled.OS != "windows" || assembled.Arch != "amd64" {
		t.Fatalf("reassemble result = %+v", assembled)
	}
	if after := fixtureSnapshot(t, f.root); !mapsEqual(before, after) {
		t.Fatal("reassemble modified the original private catalog")
	}
	checked, err := applist.CheckDesktop(ctx, out, assembled.LayoutSHA256, "windows", "amd64")
	if err != nil || !checked.Private {
		t.Fatalf("reassembled catalog check = %v", err)
	}
	for name, digest := range f.digests {
		if !checked.Qualified(digest) {
			t.Fatalf("%s is not qualified", name)
		}
		if _, err := checked.Entry(digest); err != nil {
			t.Fatalf("%s entry: %v", name, err)
		}
	}
	for _, path := range []string{"install/vrooli-release.pub", "app-list.pb", "packages/" + f.digests["alpha"] + ".entry.json",
		"packages/" + f.digests["alpha"] + ".tar.gz"} {
		original, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		copied, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(original, copied) {
			t.Fatalf("%s changed during reassembly", path)
		}
	}
	for name, digest := range f.digests {
		started, err := os.ReadFile(filepath.Join(out, "packages", digest, component.StartCheckFile))
		if err != nil {
			t.Fatal(err)
		}
		layoutRaw, err := os.ReadFile(filepath.Join(out, "desktop.v1.json"))
		if err != nil {
			t.Fatal(err)
		}
		var layout privateDesktopLayout
		if err := json.Unmarshal(layoutRaw, &layout); err != nil {
			t.Fatal(err)
		}
		if layout.Packages[digest].Started != opaqueDigest(string(started)) {
			t.Fatalf("%s started digest is not pinned", name)
		}
		var check component.StartCheck
		if err := json.Unmarshal(started, &check); err != nil || check.SHA256 != digest || !check.Started {
			t.Fatalf("%s started evidence = %+v, %v", name, check, err)
		}
	}
	if _, err := reassemble(t, out, stages, resultSHA); err == nil {
		t.Fatal("reassemble replaced an existing catalog")
	}
	if _, err := reassemble(t, filepath.Join(base, "wrong-order"), []string{stages[1], stages[0]}, resultSHA); err == nil {
		t.Fatal("reassemble accepted reordered stages")
	}
	if _, err := reassemble(t, filepath.Join(base, "wrong-result"), stages, strings.Repeat("0", 64)); err == nil {
		t.Fatal("reassemble accepted an unchecked result digest")
	}
	if _, err := reassemble(t, filepath.Join(base, "missing-stage"), stages[:1], resultSHA); err == nil {
		t.Fatal("reassemble accepted an incomplete stage group")
	}

	tamperedStarted := copyFixtureDir(t, stages[0])
	startedPath := filepath.Join(tamperedStarted, component.StartCheckFile)
	startedRaw, err := os.ReadFile(startedPath)
	if err != nil {
		t.Fatal(err)
	}
	var check component.StartCheck
	if err := json.Unmarshal(startedRaw, &check); err != nil {
		t.Fatal(err)
	}
	check.Started = false
	changedStarted, err := json.MarshalIndent(check, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	putFixtureFile(t, startedPath, append(changedStarted, '\n'))
	if _, err := reassemble(t, filepath.Join(base, "tampered-started"), []string{tamperedStarted, stages[1]}, resultSHA); err == nil {
		t.Fatal("reassemble accepted changed startup evidence")
	}
}
