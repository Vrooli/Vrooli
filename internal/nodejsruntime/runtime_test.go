package nodejsruntime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/tools"
)

func TestRuntimeCatalogPinsDefaultAndAlternateAcrossSupportedTargets(t *testing.T) {
	platforms := []struct{ os, arch string }{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
		{"windows", "arm64"},
	}
	toolData, err := tools.Manifests.ReadFile("node/tool.json")
	if err != nil {
		t.Fatal(err)
	}
	var defaultManifest toolManifest
	if err := json.Unmarshal(toolData, &defaultManifest); err != nil {
		t.Fatal(err)
	}
	catalogData, err := tools.Manifests.ReadFile("node/versions.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog versionCatalog
	if err := json.Unmarshal(catalogData, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Versions) == 0 {
		t.Fatal("Node version catalog has no scenario-selectable releases")
	}
	validate := func(version string, acquisition binaryfetch.Acquisition) {
		if err := acquisition.Validate(); err != nil {
			t.Fatalf("Node %s acquisition: %v", version, err)
		}
		for _, platform := range platforms {
			target, err := acquisition.Resolve(binaryfetch.Facts{"os": platform.os, "arch": platform.arch})
			if err != nil || len(target.SHA256) != 64 || target.Layout != "dir" || target.BinPath == "" {
				t.Errorf("Node %s target %s/%s = %#v, want checksum-pinned archive", version, platform.os, platform.arch, target)
			}
		}
	}
	if defaultManifest.Acquisition == nil {
		t.Fatal("default Node manifest has no acquisition")
	}
	if defaultCatalog, ok := catalog.Versions[defaultManifest.Version]; !ok {
		t.Fatalf("host default Node %s must remain in the scenario version catalog", defaultManifest.Version)
	} else if !reflect.DeepEqual(*defaultManifest.Acquisition, defaultCatalog) {
		t.Fatalf("default Node %s acquisition differs from the selectable catalog entry", defaultManifest.Version)
	}
	validate(defaultManifest.Version, *defaultManifest.Acquisition)
	for version, acquisition := range catalog.Versions {
		if !exactVersion.MatchString(version) {
			t.Errorf("catalog version %q is not exact x.y.z", version)
		}
		validate(version, acquisition)
	}
}

func TestRuntimeManagerRejectsUncataloguedVersionBeforeAcquiring(t *testing.T) {
	manager := RuntimeManager{
		Home: t.TempDir(), OS: "linux", Arch: "amd64",
		FetchDir: func(context.Context, binaryfetch.Target, string, binaryfetch.ProgressFunc) (string, error) {
			t.Fatal("uncatalogued Node version must not be downloaded")
			return "", nil
		},
	}
	if _, err := manager.Ensure(context.Background(), "23.0.0"); err == nil {
		t.Fatal("Ensure accepted an uncatalogued Node release")
	}
}

func TestRuntimeManagerSharesInstalledVersionCacheAcrossCallers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executable uses a POSIX shebang")
	}
	home := t.TempDir()
	fetches := 0
	records := 0
	manager := RuntimeManager{
		Home: home, OS: "linux", Arch: "amd64",
		AcquireLock: func(context.Context, string) (func(), error) { return func() {}, nil },
		RecordArtifacts: func(_ string, entries ...cliinstall.InstallEntry) error {
			records += len(entries)
			return nil
		},
		FetchDir: func(_ context.Context, spec binaryfetch.Target, dest string, _ binaryfetch.ProgressFunc) (string, error) {
			fetches++
			entry := filepath.Join(dest, filepath.FromSlash(spec.BinPath))
			if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(entry, []byte("#!/bin/sh\nprintf 'v22.23.5\\n'\n"), 0o755); err != nil {
				return "", err
			}
			return entry, nil
		},
	}
	first, err := manager.Ensure(context.Background(), "22.23.5")
	if err != nil {
		t.Fatalf("Ensure first caller: %v", err)
	}
	second, err := manager.Ensure(context.Background(), "22.23.5")
	if err != nil {
		t.Fatalf("Ensure second caller: %v", err)
	}
	if first != second {
		t.Fatalf("runtime dirs differ: %q vs %q", first, second)
	}
	if fetches != 1 {
		t.Fatalf("fetch count = %d, want one shared install", fetches)
	}
	if records != 1 {
		t.Fatalf("recorded artifact count = %d, want one tracked runtime install", records)
	}
}

// nodeAt puts a program where a release of Node belongs, that says its version.
func nodeAt(t *testing.T, home, version string) string {
	t.Helper()
	pinnedVersion, err := PinnedVersion()
	if err != nil {
		t.Fatal(err)
	}
	root, target, err := RuntimeManager{Home: home}.place(pinnedVersion)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(target.BinPath, pinnedVersion, version)))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho v"+version+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(path)
}

func withoutInternet(home string) RuntimeManager {
	return RuntimeManager{
		Home:        home,
		AcquireLock: func(context.Context, string) (func(), error) { return func() {}, nil },
		FetchDir: func(context.Context, binaryfetch.Target, string, binaryfetch.ProgressFunc) (string, error) {
			return "", errors.New("no such host")
		},
	}
}

// An update of Vrooli may pin a newer Node while the computer is offline.
func TestWithoutTheInternetTheNodeFromBeforeServes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executable uses a POSIX shebang")
	}
	pinnedVersion, err := PinnedVersion()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	manager := withoutInternet(home)
	if dir, err := manager.EnsurePinned(t.Context()); err == nil || !strings.Contains(err.Error(), "no such host") {
		t.Fatalf("without any Node: %q, %v", dir, err)
	}
	earlier := nodeAt(t, home, "20.1.0")
	if dir, err := manager.EnsurePinned(t.Context()); err != nil || dir != earlier {
		t.Fatalf("the one from before does not serve: %q, %v", dir, err)
	}
	if manager.Has(t.Context(), pinnedVersion) {
		t.Fatal("an earlier Node counts as the pinned one, so nobody would hear that one is fetched")
	}
	if _, err := manager.Ensure(t.Context(), pinnedVersion); err == nil {
		t.Fatal("an app that names its version got another one")
	}
	now := nodeAt(t, home, pinnedVersion)
	if dir, err := manager.EnsurePinned(t.Context()); err != nil || dir != now || !manager.Has(t.Context(), pinnedVersion) {
		t.Fatalf("the pinned one is there and not used: %q, %v", dir, err)
	}
}

func TestAnotherHomeCanBorrowNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executable uses a POSIX shebang")
	}
	pinnedVersion, err := PinnedVersion()
	if err != nil {
		t.Fatal(err)
	}
	own, empty := t.TempDir(), t.TempDir()
	nodeAt(t, own, pinnedVersion)
	if _, err := withoutInternet(own).Lend(t.Context(), pinnedVersion, empty); err != nil {
		t.Fatal(err)
	}
	if !withoutInternet(empty).Has(t.Context(), pinnedVersion) {
		t.Fatal("the empty home has no Node")
	}
	if err := os.RemoveAll(empty); err != nil {
		t.Fatal(err)
	}
	if !withoutInternet(own).Has(t.Context(), pinnedVersion) {
		t.Fatal("clearing the empty home took the Node of its lender")
	}
}

// madeUpNode is an archive with a program in the place of the pinned Node, and a
// home that fetches it, with the real download, from a server of this test.
func madeUpNode(t *testing.T, version string) []byte {
	t.Helper()
	_, target, err := RuntimeManager{Home: t.TempDir()}.place(version)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	files := tar.NewWriter(zipped)
	filler := make([]byte, 4<<20)
	_, _ = rand.Read(filler)
	for name, content := range map[string][]byte{target.BinPath: []byte("#!/bin/sh\necho v" + version + "\n" + strings.Repeat("# as long as a program\n", 100)), path.Join(path.Dir(target.BinPath), "more"): filler} {
		if err := errors.Join(files.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))})); err != nil {
			t.Fatal(err)
		}
		if _, err := files.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func fetchingFrom(home, url, sum string, size int64) RuntimeManager {
	return RuntimeManager{Home: home, FetchDir: func(ctx context.Context, spec binaryfetch.Target, dir string, report binaryfetch.ProgressFunc) (string, error) {
		if spec.DownloadBytes <= 0 || spec.MaxExpandedBytes <= 0 || spec.MaxEntries <= 0 {
			return "", errors.New("Node download lost its archive limits")
		}
		spec.DownloadBytes = size
		spec.URL, spec.SHA256, spec.Archive = url, sum, "tar.gz"
		return binaryfetch.FetchDir(ctx, spec, dir, report)
	}}
}

const childEnv = "NODEJSRUNTIME_TEST_CHILD"

func TestFetchingChild(t *testing.T) {
	order := strings.Split(os.Getenv(childEnv), "|")
	if len(order) != 4 {
		t.Skip("only runs as the child of the next test")
	}
	size, err := strconv.ParseInt(order[3], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fetchingFrom(order[0], order[1], order[2], size).EnsurePinned(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// Apps that are added at the same time are programs of their own, and any of
// them can be stopped while it fetches.
func TestNodeIsFetchedOnceAndNeverHalf(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executable uses a POSIX shebang")
	}
	version, err := PinnedVersion()
	if err != nil {
		t.Fatal(err)
	}
	archive, home := madeUpNode(t, version), t.TempDir()
	var asked atomic.Int64
	var stops atomic.Bool
	half := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Length", strconv.Itoa(len(archive)))
		if stops.Load() {
			_, _ = w.Write(archive[:len(archive)/2])
			w.(http.Flusher).Flush()
			close(half)
			<-r.Context().Done()
			return
		}
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write(archive)
	}))
	t.Cleanup(server.Close)
	child := func() *exec.Cmd {
		command := exec.Command(os.Args[0], "-test.run=^TestFetchingChild$")
		command.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "VROOLI_HOME="+filepath.Join(home, ".vrooli"),
			childEnv+"="+strings.Join([]string{home, server.URL, fmt.Sprintf("%x", sha256.Sum256(archive)), strconv.Itoa(len(archive))}, "|"))
		return command
	}
	opt := filepath.Join(home, ".vrooli", "opt")

	stops.Store(true)
	stopped := child()
	if err := stopped.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-half:
	case <-time.After(20 * time.Second):
		_ = stopped.Process.Kill()
		_ = stopped.Wait()
		t.Fatal("the download never reached its halfway point")
	}
	// Wait for the bytes, irrespective of the staging name. An exact-size
	// download receives its final name only after verification.
	halfOnDisk := false
	for deadline := time.Now().Add(20 * time.Second); !halfOnDisk && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		_ = filepath.WalkDir(opt, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				if info, err := entry.Info(); err == nil && info.Size() == int64(len(archive)/2) {
					halfOnDisk = true
					return filepath.SkipAll
				}
			}
			return nil
		})
	}
	_ = stopped.Process.Kill()
	_ = stopped.Wait()
	if !halfOnDisk {
		t.Fatal("the first half of the archive did not reach disk")
	}
	if (RuntimeManager{Home: home}).Has(t.Context(), version) {
		t.Fatal("half a Node counts as one")
	}

	stops.Store(false)
	asked.Store(0)
	var both sync.WaitGroup
	for range 4 {
		both.Go(func() {
			if output, err := child().CombinedOutput(); err != nil {
				t.Errorf("%v: %s", err, output)
			}
		})
	}
	both.Wait()
	if asked.Load() != 1 || !(RuntimeManager{Home: home}).Has(t.Context(), version) {
		t.Fatalf("fetched %d times", asked.Load())
	}
	if left, err := os.ReadDir(opt); err != nil || len(left) != 1 {
		t.Fatalf("left beside it: %v, %v", left, err)
	}
}
