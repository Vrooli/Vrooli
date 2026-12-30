package accounttool

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

type fixture struct {
	t         *testing.T
	home      string
	manifests fstest.MapFS
	inputs    map[string][]byte
	e         *engine
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, home: t.TempDir(), manifests: fstest.MapFS{}, inputs: map[string][]byte{}}
	f.e = &engine{
		os: "linux", arch: "amd64", manifests: f.manifests,
		freeSpace: func(string) (int64, error) { return 1 << 40, nil },
	}
	f.e.fetch = func(ctx context.Context, target binaryfetch.Target, destination string) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		data, ok := f.inputs[target.URL]
		if !ok {
			return errors.New("fixture input missing")
		}
		return os.WriteFile(destination, data, 0o600)
	}
	return f
}

type fixtureTarget struct {
	layout      string
	archive     string
	binPath     string
	url         string
	download    []byte
	expandedMax int64
	entriesMax  int64
	runtimeEnv  map[string]string
}

func (f *fixture) installManifest(name, version string, target fixtureTarget) {
	f.t.Helper()
	sum := sha256.Sum256(target.download)
	spec := map[string]any{
		"when": map[string]string{"os": "linux", "arch": "amd64"},
		"url":  target.url, "sha256": hex.EncodeToString(sum[:]), "download_bytes": len(target.download),
	}
	if target.layout == "dir" {
		spec["layout"] = "dir"
		spec["bin_path"] = target.binPath
		spec["archive"] = target.archive
		spec["max_expanded_bytes"] = target.expandedMax
		spec["max_entries"] = target.entriesMax
		if target.runtimeEnv != nil {
			spec["runtime_env"] = target.runtimeEnv
		}
	} else {
		spec["layout"] = "file"
	}
	manifest := map[string]any{
		"name": name, "version": version, "commands": []string{name},
		"acquisition": map[string]any{"kind": "url", "targets": []any{spec}},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		f.t.Fatal(err)
	}
	f.manifests[name+"/tool.json"] = &fstest.MapFile{Data: data}
	f.inputs[target.url] = target.download
}

func tarGz(t *testing.T, entries []struct {
	name string
	body []byte
	mode int64
	link string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		h := &tar.Header{Name: entry.name, Mode: entry.mode, Size: int64(len(entry.body))}
		h.Typeflag = tar.TypeReg
		if entry.mode == 0 {
			h.Mode = 0o644
		}
		if entry.link != "" {
			h.Typeflag = tar.TypeSymlink
			h.Linkname = entry.link
			h.Size = 0
		}
		if strings.HasSuffix(entry.name, "/") {
			h.Typeflag = tar.TypeDir
			h.Size = 0
			h.Mode = 0o755
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func treeArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	return tarGz(t, []struct {
		name string
		body []byte
		mode int64
		link string
	}{
		{name: "node-fixture/", mode: 0o755},
		{name: "node-fixture/bin/node", body: binary, mode: 0o755},
		{name: "node-fixture/lib/data.txt", body: []byte("fixture data\n"), mode: 0o644},
	})
}

var fixtureBinary = []byte(strings.Repeat("#!/bin/sh\necho fixture binary\n", 100))

func (f *fixture) addTree(name string) {
	f.t.Helper()
	archive := treeArchive(f.t, fixtureBinary)
	f.installManifest(name, "0.0.1-fixture", fixtureTarget{
		layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
		url: "https://fixture.invalid/" + name + ".tar.gz", download: archive,
		expandedMax: 1 << 20, entriesMax: 16,
	})
}

func (f *fixture) addRaw(name string) {
	f.t.Helper()
	f.installManifest(name, "0.0.1-fixture", fixtureTarget{
		layout: "file", url: "https://fixture.invalid/" + name, download: fixtureBinary,
	})
}

func (f *fixture) review(name string) (Plan, error) {
	f.t.Helper()
	return f.e.review(context.Background(), f.home, name)
}

func (f *fixture) apply(name, digest string) (Plan, error) {
	f.t.Helper()
	return f.e.apply(context.Background(), f.home, name, digest)
}

func (f *fixture) install(name string) Plan {
	f.t.Helper()
	plan, err := f.review(name)
	if err != nil || plan.Action != actionInstall {
		f.t.Fatalf("review install %s: plan=%+v err=%v", name, plan, err)
	}
	got, err := f.apply(name, plan.ReviewSHA256)
	if err != nil || got.Action != actionKeep {
		f.t.Fatalf("apply %s: plan=%+v err=%v", name, got, err)
	}
	return got
}

func TestSupportedReadsOnlyEmbeddedPins(t *testing.T) {
	if !Supported("node") {
		t.Fatal("node should be supported on this build")
	}
	for _, name := range []string{"git", "unknown", "../node", "node/x", ""} {
		if Supported(name) {
			t.Fatalf("%q should not be supported", name)
		}
	}
	f := newFixture(t)
	f.addTree("node")
	if !f.e.supported("node") {
		t.Fatal("fixture node should be supported")
	}
	f.e.arch = "plan9"
	if f.e.supported("node") {
		t.Fatal("missing architecture must not be supported")
	}
}

func TestTreeInstallReviewKeepAndRecordsExactPaths(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	plan, err := f.review("node")
	if err != nil || plan.Action != actionInstall || plan.Reason != "" {
		t.Fatalf("review: %+v %v", plan, err)
	}
	if plan.Name != "node" || plan.Version != "0.0.1-fixture" || len(plan.ReviewSHA256) != 64 || len(plan.SHA256) != 64 {
		t.Fatalf("plan identity: %+v", plan)
	}
	if plan.DownloadBytes == 0 || plan.InstalledBytes <= plan.DownloadBytes || plan.RequiredBytes <= plan.InstalledBytes {
		t.Fatalf("plan costs: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli")); !os.IsNotExist(err) {
		t.Fatalf("review wrote to the home: %v", err)
	}
	if _, err := f.apply("node", strings.Repeat("0", 64)); !errors.Is(err, errStaleReview) {
		t.Fatalf("wrong choice error = %v", err)
	}
	kept, err := f.apply("node", plan.ReviewSHA256)
	if err != nil || kept.Action != actionKeep || kept.DownloadBytes != 0 || kept.RequiredBytes != 0 || kept.InstalledBytes == 0 {
		t.Fatalf("apply: %+v %v", kept, err)
	}
	opt := filepath.Join(f.home, ".vrooli", "opt", "node")
	gotBinary, err := os.ReadFile(filepath.Join(opt, "node-fixture", "bin", "node"))
	if err != nil || !bytes.Equal(gotBinary, fixtureBinary) {
		t.Fatalf("installed bytes: %v", err)
	}
	launcher := filepath.Join(f.home, ".vrooli", "bin", "node")
	launcherBytes, err := os.ReadFile(launcher)
	if err != nil || len(launcherBytes) == 0 || !strings.Contains(string(launcherBytes), "node-fixture/bin/node") {
		t.Fatalf("launcher: %q %v", launcherBytes, err)
	}
	record, err := cliinstall.LoadInstallRecord(f.home)
	if err != nil {
		t.Fatal(err)
	}
	foundDir, foundLauncher := false, false
	for _, entry := range record.Entries {
		if entry.Scope == cliinstall.ScopeRuntime && entry.Kind == cliinstall.EntryDirectory && entry.Path == opt && entry.Prefix == opt {
			foundDir = true
		}
		if entry.Scope == cliinstall.ScopeRuntime && entry.Kind == cliinstall.EntryBinary && entry.Path == launcher && entry.Prefix == filepath.Dir(launcher) {
			foundLauncher = true
		}
	}
	if !foundDir || !foundLauncher {
		t.Fatalf("exact record missing: %+v", record.Entries)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "state", "locks", "artifact-node.lock")); err != nil {
		t.Fatalf("tool lock was not used: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.home, ".vrooli", "state", "accounttool", "pending")); len(entries) != 0 {
		t.Fatalf("pending record left behind: %v", entries)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.home, ".vrooli", "state", "accounttool", "stage")); len(entries) != 0 {
		t.Fatalf("stage left behind: %v", entries)
	}
	again, err := f.review("node")
	if err != nil || again.Action != actionKeep {
		t.Fatalf("review keep: %+v %v", again, err)
	}
	res, err := f.apply("node", again.ReviewSHA256)
	if err != nil || res.Action != actionKeep {
		t.Fatalf("apply keep: %+v %v", res, err)
	}
}

func TestRawInstallReviewKeep(t *testing.T) {
	f := newFixture(t)
	f.addRaw("pnpm")
	plan, err := f.review("pnpm")
	if err != nil || plan.Action != actionInstall {
		t.Fatalf("review: %+v %v", plan, err)
	}
	if plan.InstalledBytes <= plan.DownloadBytes || plan.RequiredBytes <= plan.InstalledBytes {
		t.Fatalf("raw costs: %+v", plan)
	}
	kept, err := f.apply("pnpm", plan.ReviewSHA256)
	if err != nil || kept.Action != actionKeep {
		t.Fatalf("apply: %+v %v", kept, err)
	}
	path := filepath.Join(f.home, ".vrooli", "bin", "pnpm")
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, fixtureBinary) {
		t.Fatalf("raw bytes: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("raw executable mode: %v %v", info, err)
	}
	record, err := cliinstall.LoadInstallRecord(f.home)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range record.Entries {
		if entry.Kind == cliinstall.EntryBinary && entry.Path == path && entry.Prefix == filepath.Dir(path) {
			found = true
		}
	}
	if !found {
		t.Fatalf("raw record missing: %+v", record.Entries)
	}
	again, err := f.review("pnpm")
	if err != nil || again.Action != actionKeep {
		t.Fatalf("review keep: %+v %v", again, err)
	}
}

func TestStaleInputAndStateRejected(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	plan, err := f.review("node")
	if err != nil {
		t.Fatal(err)
	}
	// A changed manifest makes the approved review stale.
	f.installManifest("node", "0.0.2-fixture", fixtureTarget{
		layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
		url: "https://fixture.invalid/node.tar.gz", download: treeArchive(t, fixtureBinary),
		expandedMax: 1 << 20, entriesMax: 16,
	})
	if _, err := f.apply("node", plan.ReviewSHA256); !errors.Is(err, errStaleReview) {
		t.Fatalf("stale manifest apply error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
		t.Fatalf("stale apply wrote target: %v", err)
	}
	// A conflict appearing after review also makes the approval stale.
	plan, err = f.review("node")
	if err != nil || plan.Action != actionInstall {
		t.Fatalf("fresh review: %+v %v", plan, err)
	}
	foreign := filepath.Join(f.home, ".vrooli", "opt", "node")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(foreign, "unrelated.txt")
	if err := os.WriteFile(marker, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.apply("node", plan.ReviewSHA256); !errors.Is(err, errStaleReview) {
		t.Fatalf("stale conflict apply error = %v", err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "keep me" {
		t.Fatalf("foreign file changed: %q %v", got, err)
	}
}

func TestConflictingFilesAndAliasesArePreserved(t *testing.T) {
	t.Run("foreign directory", func(t *testing.T) {
		f := newFixture(t)
		f.addTree("node")
		target := filepath.Join(f.home, ".vrooli", "opt", "node")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign := filepath.Join(target, "foreign.txt")
		if err := os.WriteFile(foreign, []byte("foreign"), 0o644); err != nil {
			t.Fatal(err)
		}
		plan, err := f.review("node")
		if err != nil || plan.Action != actionBlocked || plan.Reason != reasonOccupied {
			t.Fatalf("review conflict: %+v %v", plan, err)
		}
		got, err := f.apply("node", plan.ReviewSHA256)
		if err != nil || got.Action != actionBlocked || got.Reason != reasonOccupied {
			t.Fatalf("apply conflict: %+v %v", got, err)
		}
		if data, err := os.ReadFile(foreign); err != nil || string(data) != "foreign" {
			t.Fatalf("foreign changed: %q %v", data, err)
		}
	})
	t.Run("symlinked launcher", func(t *testing.T) {
		f := newFixture(t)
		f.addTree("node")
		bin := filepath.Join(f.home, ".vrooli", "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(f.home, "outside")
		if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(bin, "node")); err != nil {
			t.Fatal(err)
		}
		plan, err := f.review("node")
		if err != nil || plan.Action != actionBlocked || plan.Reason != reasonOccupied {
			t.Fatalf("review symlink: %+v %v", plan, err)
		}
		if _, err := f.apply("node", plan.ReviewSHA256); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(bin, "node")); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Lstat(filepath.Join(bin, "node")); info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("symlink was replaced")
		}
	})
	t.Run("preexisting exact raw file is not adopted", func(t *testing.T) {
		f := newFixture(t)
		f.addRaw("pnpm")
		path := filepath.Join(f.home, ".vrooli", "bin", "pnpm")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, fixtureBinary, 0o755); err != nil {
			t.Fatal(err)
		}
		plan, err := f.review("pnpm")
		if err != nil || plan.Action != actionBlocked || plan.Reason != reasonOccupied {
			t.Fatalf("review preexisting: %+v %v", plan, err)
		}
		if _, err := f.apply("pnpm", plan.ReviewSHA256); err != nil {
			t.Fatal(err)
		}
		record, err := cliinstall.LoadInstallRecord(f.home)
		if err != nil {
			t.Fatal(err)
		}
		if len(record.Entries) != 0 {
			t.Fatalf("preexisting file was recorded as owned: %+v", record.Entries)
		}
	})
}

func TestWrongOrCorruptedInputsNeverCommit(t *testing.T) {
	cases := []struct {
		name  string
		build func(t *testing.T) ([]byte, string)
	}{
		{"hash mismatch", func(t *testing.T) ([]byte, string) {
			return treeArchive(t, fixtureBinary), "hash"
		}},
		{"size mismatch", func(t *testing.T) ([]byte, string) {
			return treeArchive(t, fixtureBinary), "size"
		}},
		{"invalid archive", func(t *testing.T) ([]byte, string) {
			return []byte(strings.Repeat("not an archive ", 200)), ""
		}},
		{"traversal", func(t *testing.T) ([]byte, string) {
			archive := tarGz(t, []struct {
				name string
				body []byte
				mode int64
				link string
			}{{name: "../escape", body: fixtureBinary, mode: 0o755}})
			return archive, ""
		}},
		{"symlink archive", func(t *testing.T) ([]byte, string) {
			archive := tarGz(t, []struct {
				name string
				body []byte
				mode int64
				link string
			}{
				{name: "node-fixture/", mode: 0o755},
				{name: "node-fixture/bin/node", link: "/etc/passwd"},
			})
			return archive, ""
		}},
		{"unexpected tree", func(t *testing.T) ([]byte, string) {
			archive := tarGz(t, []struct {
				name string
				body []byte
				mode int64
				link string
			}{
				{name: "node-fixture/", mode: 0o755},
				{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
				{name: "other/file", body: []byte("extra"), mode: 0o644},
			})
			return archive, ""
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			archive, mutation := tc.build(t)
			f.installManifest("node", "0.0.1-fixture", fixtureTarget{
				layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
				url: "https://fixture.invalid/node.tar.gz", download: archive,
				expandedMax: 1 << 20, entriesMax: 16,
			})
			originalFetch := f.e.fetch
			f.e.fetch = func(ctx context.Context, target binaryfetch.Target, destination string) error {
				data := archive
				switch mutation {
				case "hash":
					data = append([]byte(nil), archive...)
					data[len(data)-1] ^= 0xff
				case "size":
					data = archive[:len(archive)-10]
				}
				return os.WriteFile(destination, data, 0o600)
			}
			_ = originalFetch
			plan, err := f.review("node")
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.apply("node", plan.ReviewSHA256)
			if err != nil || got.Action != actionBlocked || got.Reason != reasonUnavailable {
				t.Fatalf("expected blocked unavailable: plan=%+v err=%v", got, err)
			}
			if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
				t.Fatalf("corrupt input committed target: %v", err)
			}
			if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "bin", "node")); !os.IsNotExist(err) {
				t.Fatalf("corrupt input committed launcher: %v", err)
			}
			state := filepath.Join(f.home, ".vrooli", "state", "accounttool")
			if entries, _ := os.ReadDir(filepath.Join(state, "pending")); len(entries) != 0 {
				t.Fatalf("pending left: %v", entries)
			}
			if entries, _ := os.ReadDir(filepath.Join(state, "stage")); len(entries) != 0 {
				t.Fatalf("stage left: %v", entries)
			}
		})
	}
}

func TestCancellationLeavesNoCommit(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.e.review(ctx, f.home, "node"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled review error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli")); !os.IsNotExist(err) {
		t.Fatalf("canceled review wrote: %v", err)
	}
	plan, err := f.review("node")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	f.e.fetch = func(ctx context.Context, target binaryfetch.Target, destination string) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if _, err := f.e.apply(ctx, f.home, "node", plan.ReviewSHA256); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled apply error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
		t.Fatalf("canceled apply committed: %v", err)
	}
	state := filepath.Join(f.home, ".vrooli", "state", "accounttool")
	if entries, _ := os.ReadDir(filepath.Join(state, "stage")); len(entries) != 0 {
		t.Fatalf("canceled apply left stage: %v", entries)
	}
}

func TestOwnedTamperIsRejectedAndPreserved(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	f.install("node")
	targetFile := filepath.Join(f.home, ".vrooli", "opt", "node", "node-fixture", "bin", "node")
	if err := os.WriteFile(targetFile, []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	keepPlan, err := f.review("node")
	if err != nil || keepPlan.Action != actionBlocked || keepPlan.Reason != reasonChanged {
		t.Fatalf("review tamper: %+v %v", keepPlan, err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "state", "accounttool")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(targetFile); err != nil || string(got) != "tampered" {
		t.Fatalf("tampered file overwritten: %q %v", got, err)
	}
	// A syntactically valid approval from before the tamper is stale.
	if _, err := f.apply("node", strings.Repeat("a", 64)); !errors.Is(err, errStaleReview) {
		t.Fatalf("tamper apply error = %v", err)
	}
}

func TestInterruptedCommitRecoversWithoutAdoptingForeignFiles(t *testing.T) {
	t.Run("partial tree rolls back and reinstalls", func(t *testing.T) {
		f := newFixture(t)
		f.addTree("node")
		plan, err := f.review("node")
		if err != nil {
			t.Fatal(err)
		}
		f.e.failpoint = func(point string) error {
			if point == "afterTarget" {
				return errors.New("interrupted after target")
			}
			return nil
		}
		if _, err := f.apply("node", plan.ReviewSHA256); err == nil {
			t.Fatal("expected interruption error")
		}
		target := filepath.Join(f.home, ".vrooli", "opt", "node")
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("partial target missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "bin", "node")); !os.IsNotExist(err) {
			t.Fatalf("partial launcher unexpectedly present: %v", err)
		}
		f.e.failpoint = nil
		recoveredPlan, err := f.review("node")
		if err != nil || recoveredPlan.Action != actionInstall {
			t.Fatalf("review partial: %+v %v", recoveredPlan, err)
		}
		got, err := f.apply("node", recoveredPlan.ReviewSHA256)
		if err != nil || got.Action != actionKeep {
			t.Fatalf("recover apply: %+v %v", got, err)
		}
		if entries, _ := os.ReadDir(filepath.Join(f.home, ".vrooli", "state", "accounttool", "pending")); len(entries) != 0 {
			t.Fatalf("pending left: %v", entries)
		}
		record, err := cliinstall.LoadInstallRecord(f.home)
		if err != nil || len(record.Entries) != 2 {
			t.Fatalf("recovered record: %+v %v", record.Entries, err)
		}
	})
	t.Run("complete artifacts finalize ownership", func(t *testing.T) {
		f := newFixture(t)
		f.addTree("node")
		plan, err := f.review("node")
		if err != nil {
			t.Fatal(err)
		}
		f.e.failpoint = func(point string) error {
			if point == "afterLauncher" {
				return errors.New("interrupted after launcher")
			}
			return nil
		}
		if _, err := f.apply("node", plan.ReviewSHA256); err == nil {
			t.Fatal("expected interruption error")
		}
		f.e.failpoint = nil
		keepPlan, err := f.review("node")
		if err != nil || keepPlan.Action != actionKeep {
			t.Fatalf("review complete pending: %+v %v", keepPlan, err)
		}
		got, err := f.apply("node", keepPlan.ReviewSHA256)
		if err != nil || got.Action != actionKeep {
			t.Fatalf("finalize apply: %+v %v", got, err)
		}
		record, err := cliinstall.LoadInstallRecord(f.home)
		if err != nil || len(record.Entries) != 2 {
			t.Fatalf("finalized record: %+v %v", record.Entries, err)
		}
		if entries, _ := os.ReadDir(filepath.Join(f.home, ".vrooli", "state", "accounttool", "pending")); len(entries) != 0 {
			t.Fatalf("pending left: %v", entries)
		}
	})
	t.Run("tampered partial is never adopted or deleted", func(t *testing.T) {
		f := newFixture(t)
		f.addTree("node")
		plan, err := f.review("node")
		if err != nil {
			t.Fatal(err)
		}
		f.e.failpoint = func(point string) error {
			if point == "afterTarget" {
				return errors.New("interrupted after target")
			}
			return nil
		}
		if _, err := f.apply("node", plan.ReviewSHA256); err == nil {
			t.Fatal("expected interruption error")
		}
		f.e.failpoint = nil
		entry := filepath.Join(f.home, ".vrooli", "opt", "node", "node-fixture", "bin", "node")
		if err := os.WriteFile(entry, []byte("foreign now"), 0o755); err != nil {
			t.Fatal(err)
		}
		blocked, err := f.review("node")
		if err != nil || blocked.Action != actionBlocked || blocked.Reason != reasonOccupied {
			t.Fatalf("review tampered partial: %+v %v", blocked, err)
		}
		if _, err := f.apply("node", blocked.ReviewSHA256); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(entry); err != nil || string(got) != "foreign now" {
			t.Fatalf("tampered partial changed: %q %v", got, err)
		}
		record, err := cliinstall.LoadInstallRecord(f.home)
		if err != nil || len(record.Entries) != 0 {
			t.Fatalf("tampered partial adopted: %+v %v", record.Entries, err)
		}
	})
}

func TestSpaceCheckBlocksAndIsLive(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	plan, err := f.review("node")
	if err != nil || plan.Action != actionInstall {
		t.Fatalf("review: %+v %v", plan, err)
	}
	f.e.freeSpace = func(string) (int64, error) { return int64(plan.RequiredBytes) - 1, nil }
	blocked, err := f.review("node")
	if err != nil || blocked.Action != actionBlocked || blocked.Reason != reasonSpace {
		t.Fatalf("review space: %+v %v", blocked, err)
	}
	got, err := f.apply("node", blocked.ReviewSHA256)
	if err != nil || got.Action != actionBlocked || got.Reason != reasonSpace {
		t.Fatalf("apply space: %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
		t.Fatalf("space-blocked apply wrote: %v", err)
	}
	f.e.freeSpace = func(string) (int64, error) { return 0, errors.New("no measurement") }
	unavailable, err := f.review("node")
	if err != nil || unavailable.Action != actionBlocked || unavailable.Reason != reasonUnavailable {
		t.Fatalf("review unavailable: %+v %v", unavailable, err)
	}
	f.e.freeSpace = func(string) (int64, error) { return int64(plan.RequiredBytes), nil }
	okPlan, err := f.review("node")
	if err != nil || okPlan.Action != actionInstall {
		t.Fatalf("review sufficient: %+v %v", okPlan, err)
	}
	if _, err := f.apply("node", okPlan.ReviewSHA256); err != nil {
		t.Fatal(err)
	}
}

func TestApplyUsesSharedArtifactLockPath(t *testing.T) {
	f := newFixture(t)
	f.addTree("node")
	plan, err := f.review("node")
	if err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(f.home, ".vrooli", "state", "locks", "artifact-node.lock")
	release, err := artifactlock.AcquireWithPathContext(context.Background(), "node", func(string) (string, error) { return lockPath, nil })
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.e.apply(ctx, f.home, "node", plan.ReviewSHA256); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled apply while locked = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
		t.Fatalf("locked apply wrote: %v", err)
	}
}

func TestTreeWithSafeInternalRelativeSymlinksInstallsAndKeeps(t *testing.T) {
	f := newFixture(t)
	archive := tarGz(t, []struct {
		name string
		body []byte
		mode int64
		link string
	}{
		{name: "node-fixture/", mode: 0o755},
		{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
		{name: "node-fixture/lib/node_modules/npm/bin/npm-cli.js", body: []byte("#!/bin/sh\necho npm helper\n"), mode: 0o755},
		{name: "node-fixture/lib/other.txt", body: []byte("other\n"), mode: 0o644},
		{name: "node-fixture/bin/npm", link: "../lib/node_modules/npm/bin/npm-cli.js"},
		{name: "node-fixture/bin/npx", link: "npm"},
	})
	f.installManifest("node", "0.0.1-fixture", fixtureTarget{
		layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
		url: "https://fixture.invalid/node.tar.gz", download: archive,
		expandedMax: 1 << 20, entriesMax: 16,
	})
	plan, err := f.review("node")
	if err != nil || plan.Action != actionInstall {
		t.Fatalf("review: %+v %v", plan, err)
	}
	kept, err := f.apply("node", plan.ReviewSHA256)
	if err != nil || kept.Action != actionKeep {
		t.Fatalf("apply safe links: %+v %v", kept, err)
	}
	opt := filepath.Join(f.home, ".vrooli", "opt", "node")
	for _, name := range []string{"npm", "npx"} {
		link := filepath.Join(opt, "node-fixture", "bin", name)
		info, err := os.Lstat(link)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s is not the extracted relative symlink: %v %v", name, info, err)
		}
	}
	target, err := os.Readlink(filepath.Join(opt, "node-fixture", "bin", "npm"))
	if err != nil || target != "../lib/node_modules/npm/bin/npm-cli.js" {
		t.Fatalf("npm link target = %q %v", target, err)
	}
	again, err := f.review("node")
	if err != nil || again.Action != actionKeep || again.ReviewSHA256 != kept.ReviewSHA256 {
		t.Fatalf("review keep safe links: %+v %v", again, err)
	}
	// Link bytes are part of the tree digest: retargeting a data link is a
	// tamper and is neither kept nor replaced.
	npmLink := filepath.Join(opt, "node-fixture", "bin", "npm")
	if err := os.Remove(npmLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../lib/other.txt", npmLink); err != nil {
		t.Fatal(err)
	}
	changed, err := f.review("node")
	if err != nil || changed.Action != actionBlocked || changed.Reason != reasonChanged {
		t.Fatalf("review retargeted link: %+v %v", changed, err)
	}
}

func TestUnsafeTreeSymlinksAreRefused(t *testing.T) {
	cases := []struct {
		name    string
		entries []struct {
			name string
			body []byte
			mode int64
			link string
		}
	}{
		{"absolute link", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin/npm", link: "/etc/passwd"},
		}},
		{"escaping relative link", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin/npm", link: "../../../outside"},
		}},
		{"broken link", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin/npm", link: "../lib/missing.js"},
		}},
		{"link cycle", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin/a", link: "b"},
			{name: "node-fixture/bin/b", link: "a"},
		}},
		{"directory ancestor cycle", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/bin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/sub/up", link: ".."},
		}},
		{"executable is a symlink", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/lib/real-node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin/node", link: "../lib/real-node"},
		}},
		{"executable ancestor is a symlink", []struct {
			name string
			body []byte
			mode int64
			link string
		}{
			{name: "node-fixture/", mode: 0o755},
			{name: "node-fixture/realbin/node", body: fixtureBinary, mode: 0o755},
			{name: "node-fixture/bin", link: "realbin"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			archive := tarGz(t, tc.entries)
			f.installManifest("node", "0.0.1-fixture", fixtureTarget{
				layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
				url: "https://fixture.invalid/node.tar.gz", download: archive,
				expandedMax: 1 << 20, entriesMax: 16,
			})
			plan, err := f.review("node")
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.apply("node", plan.ReviewSHA256)
			if err != nil || got.Action != actionBlocked || got.Reason != reasonUnavailable {
				t.Fatalf("expected blocked unavailable: plan=%+v err=%v", got, err)
			}
			if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt", "node")); !os.IsNotExist(err) {
				t.Fatalf("unsafe symlink tree committed: %v", err)
			}
			if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "bin", "node")); !os.IsNotExist(err) {
				t.Fatalf("unsafe symlink tree launcher committed: %v", err)
			}
		})
	}
}

func TestRemoveTreeNeverFollowsDataLinks(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(f.home, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(outside, "marker.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(f.home, "tree")
	if err := os.MkdirAll(filepath.Join(tree, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "sub", "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tree, "data-link")); err != nil {
		t.Fatal(err)
	}
	if err := removeTreeNoFollow(tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tree); !os.IsNotExist(err) {
		t.Fatalf("tree not removed: %v", err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "keep" {
		t.Fatalf("data link target was followed or changed: %q %v", got, err)
	}
}

func TestWithPathsFailurePreservesToolIdentity(t *testing.T) {
	f := newFixture(t)
	archive := treeArchive(t, fixtureBinary)
	f.installManifest("node", "0.0.1-fixture", fixtureTarget{
		layout: "dir", archive: "tar.gz", binPath: "node-fixture/bin/node",
		url: "https://fixture.invalid/node.tar.gz", download: archive,
		expandedMax: 1 << 20, entriesMax: 16,
		runtimeEnv: map[string]string{"bad-name": "x"},
	})
	plan, err := f.review("node")
	if err != nil || plan.Action != actionBlocked || plan.Reason != reasonUnsupported {
		t.Fatalf("review withPaths failure: %+v %v", plan, err)
	}
	if plan.Name != "node" || plan.Version != "0.0.1-fixture" || len(plan.SHA256) != 64 {
		t.Fatalf("tool identity was erased on withPaths failure: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli")); !os.IsNotExist(err) {
		t.Fatalf("review withPaths failure wrote to home: %v", err)
	}
	got, err := f.apply("node", plan.ReviewSHA256)
	if err != nil || got.Action != actionBlocked || got.Reason != reasonUnsupported {
		t.Fatalf("apply withPaths failure: %+v %v", got, err)
	}
	if got.Name != "node" || got.Version != "0.0.1-fixture" || len(got.SHA256) != 64 {
		t.Fatalf("apply erased tool identity on withPaths failure: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "opt")); !os.IsNotExist(err) {
		t.Fatalf("withPaths failure installed target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".vrooli", "bin")); !os.IsNotExist(err) {
		t.Fatalf("withPaths failure installed launcher: %v", err)
	}
}

var _ fs.FS = fstest.MapFS{}
