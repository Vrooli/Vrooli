package releaseinstall

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

type fixtureRelease struct {
	dir            string
	server         *httptest.Server
	targetOS       string
	targetArch     string
	asset          string
	sidecarAsset   string
	binaryPath     string
	sidecarPath    string
	manifestPath   string
	signaturePath  string
	publicKeyPath  string
	privateKey     *rsa.PrivateKey
	sourceDigest   string
	vaultAsset     string
	sourceRootName string
}

func newFixtureRelease(t *testing.T) *fixtureRelease {
	t.Helper()
	return newFixtureReleaseForTarget(t, runtime.GOOS, runtime.GOARCH)
}

func newFixtureReleaseForTarget(t *testing.T, targetOS, targetArch string) *fixtureRelease {
	t.Helper()
	dir := t.TempDir()
	extension := ""
	if targetOS == "windows" {
		extension = ".exe"
	}
	f := &fixtureRelease{
		dir:          dir,
		targetOS:     targetOS,
		targetArch:   targetArch,
		asset:        fmt.Sprintf("vrooli_%s_%s%s", targetOS, targetArch, extension),
		sidecarAsset: fmt.Sprintf("vrooli_%s_%s%s.fp", targetOS, targetArch, extension),
		vaultAsset:   fmt.Sprintf("vault_%s_%s%s", targetOS, targetArch, extension),
	}
	f.binaryPath = filepath.Join(dir, f.asset)
	f.sidecarPath = filepath.Join(dir, f.sidecarAsset)
	f.manifestPath = filepath.Join(dir, ManifestAsset)
	f.signaturePath = filepath.Join(dir, SignatureAsset)
	f.publicKeyPath = filepath.Join(dir, PublicKeyAsset)

	writeFixtureFile(t, f.binaryPath, []byte("#!/bin/sh\n"+
		"if [ \"$1\" = setup ]; then\n"+
		"  if [ -n \"$VROOLI_SETUP_RECORD\" ]; then\n"+
		"    printf 'argv=%s\\n' \"$*\" > \"$VROOLI_SETUP_RECORD\"\n"+
		"    printf 'source=%s\\n' \"$VROOLI_SOURCE_ROOT\" >> \"$VROOLI_SETUP_RECORD\"\n"+
		"    printf 'pwd=%s\\n' \"$PWD\" >> \"$VROOLI_SETUP_RECORD\"\n"+
		"  fi\n"+
		"  exit \"${VROOLI_SETUP_EXIT:-0}\"\n"+
		"fi\n"+
		"printf 'vrooli fixture\\n'\n"), 0o755)
	writeFixtureFile(t, f.sidecarPath, []byte("release-fingerprint\n"), 0o644)

	for _, spec := range []struct {
		asset string
		dest  string
	}{
		{fmt.Sprintf("vrooli-bridge-cli_%s_%s%s", targetOS, targetArch, extension), "bridge-cli"},
		{fmt.Sprintf("vrooli-bridge-agent_%s_%s%s", targetOS, targetArch, extension), "bridge-agent"},
	} {
		writeFixtureFile(t, filepath.Join(dir, spec.asset), []byte("#!/bin/sh\necho "+spec.dest+"\n"), 0o755)
		writeFixtureFile(t, filepath.Join(dir, spec.asset+".fp"), []byte("release-fingerprint\n"), 0o644)
	}
	target := publicbundle.Target{OS: targetOS, Arch: targetArch}
	writeFixtureFile(t, filepath.Join(dir, publicbundle.WatchdogAssetName(target)), []byte("#!/bin/sh\necho watchdog\n"), 0o755)
	writeFixtureFile(t, filepath.Join(dir, publicbundle.AutohealLoopAssetName(target)), []byte("#!/bin/sh\necho autoheal-loop\n"), 0o755)
	writeFixtureFile(t, filepath.Join(dir, publicbundle.AutohealLoopManifestAssetName(target)), []byte(`{"version":1}`+"\n"), 0o644)
	writeFixtureFile(t, filepath.Join(dir, f.vaultAsset), []byte("vault server fixture\n"), 0o644)
	writeFixtureFile(t, filepath.Join(dir, ResourceIndexAsset), []byte(fmt.Sprintf("vault\t1.17.6\t%s\t%s\t%s\n", targetOS, targetArch, f.vaultAsset)), 0o644)

	sourceArchive := filepath.Join(dir, SourceAsset)
	writeSourceArchive(t, sourceArchive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644},
		{name: "Vrooli/source-marker", body: "source revision one\n", mode: 0o644},
	})
	sourceDigest, err := fileSHA256(sourceArchive)
	if err != nil {
		t.Fatal(err)
	}
	f.sourceDigest = sourceDigest
	f.sourceRootName = "Vrooli"

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.privateKey = privateKey
	der, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, f.publicKeyPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0o644)

	f.writeManifestAndSignature(t, privateKey)
	f.server = httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixtureRelease) options(home string) Options {
	return Options{
		ReleaseBaseURL: f.server.URL,
		ManifestPath:   f.manifestPath,
		SignaturePath:  f.signaturePath,
		PublicKeyPath:  f.publicKeyPath,
		BinaryPath:     f.binaryPath,
		SidecarPath:    f.sidecarPath,
		InstallDir:     filepath.Join(home, "bin"),
		Home:           home,
		InstallSource:  true,
		Stdout:         io.Discard,
		Stderr:         io.Discard,
	}
}

func (f *fixtureRelease) addReleaseInfo(t *testing.T, info ReleaseInfo) {
	t.Helper()
	if info.SchemaVersion == 0 {
		info.SchemaVersion = 1
	}
	if len(info.Targets) == 0 {
		info.Targets = []string{f.targetOS + "/" + f.targetArch}
	}
	if info.SourceSHA256 == "" {
		info.SourceSHA256 = f.sourceDigest
	}
	if info.Channel == "" {
		info.Channel = ChannelRelease
	}
	if info.Version == "" {
		info.Version = "v1.2.3"
	}
	if info.Revision == "" {
		info.Revision = strings.Repeat("a", 40)
	}
	encoded, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, InfoAsset), append(encoded, '\n'), 0o644)
	f.writeManifestAndSignature(t, f.privateKey)
}

func (f *fixtureRelease) writeManifestAndSignature(t *testing.T, privateKey *rsa.PrivateKey) {
	t.Helper()
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == ManifestAsset || entry.Name() == SignatureAsset {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	var manifest strings.Builder
	for _, name := range names {
		digest, digestErr := fileSHA256(filepath.Join(f.dir, name))
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		fmt.Fprintf(&manifest, "%s  %s\n", digest, name)
	}
	manifestBytes := []byte(manifest.String())
	writeFixtureFile(t, f.manifestPath, manifestBytes, 0o644)
	digest := sha256.Sum256(manifestBytes)
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, f.signaturePath, []byte(base64.StdEncoding.EncodeToString(signature)), 0o644)
}

func assertInstalledRecordContains(t *testing.T, home string, paths ...string) {
	t.Helper()
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatalf("LoadInstallRecord: %v", err)
	}
	found := make(map[string]bool, len(record.Entries))
	for _, entry := range record.Entries {
		found[filepath.Clean(entry.Path)] = true
	}
	for _, path := range paths {
		if !found[filepath.Clean(path)] {
			t.Fatalf("install record missing %s:\n%+v", path, record.Entries)
		}
	}
}

func TestInstallVerifiesBundleAndRunsSetupFromSource(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "install-bin")
	recordPath := filepath.Join(t.TempDir(), "setup.record")
	t.Setenv("VROOLI_SETUP_RECORD", recordPath)
	var stdout, stderr bytes.Buffer
	opts := fixture.options(home)
	opts.InstallDir, opts.RunSetup, opts.Profile = installDir, true, "minimal"
	opts.Stdout, opts.Stderr, opts.Stdin = &stdout, &stderr, strings.NewReader("")
	result, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatalf("Install: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	installedBinary := filepath.Join(installDir, "vrooli"+extension)
	if result.BinaryPath != installedBinary {
		t.Fatalf("result binary = %q, want %q", result.BinaryPath, installedBinary)
	}
	if info, err := os.Stat(installedBinary); err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		t.Fatalf("installed CLI = %+v, %v", info, err)
	}
	if sidecar, err := os.ReadFile(installedBinary + ".fp"); err != nil || string(sidecar) != "release-fingerprint\n" {
		t.Fatalf("installed sidecar = %q, %v", sidecar, err)
	}
	for _, name := range []string{"vrooli-bridge" + extension, "vrooli-bridge-agent" + extension} {
		if _, err := os.Stat(filepath.Join(installDir, name)); err != nil {
			t.Fatalf("node bundle %s not installed: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(installDir, name+".fp")); err != nil {
			t.Fatalf("node bundle sidecar %s not installed: %v", name, err)
		}
	}
	supportWatchdog := filepath.Join(installDir, "vrooli-watchdog"+extension)
	supportLoop := filepath.Join(installDir, "vrooli-autoheal-loop"+extension)
	supportLoopManifest := supportLoop + ".freshness.json"
	for _, path := range []string{supportWatchdog, supportLoop, supportLoopManifest} {
		if info, err := os.Stat(path); err != nil || info.IsDir() || info.Size() == 0 {
			t.Fatalf("node support artifact %s not installed: %v", path, err)
		}
	}
	expectedSource := repocontract.SourceRootInCache(home, fixture.sourceDigest)
	if result.SourceRoot != expectedSource {
		t.Fatalf("source root = %q, want %q", result.SourceRoot, expectedSource)
	}
	if marker, err := os.ReadFile(filepath.Join(expectedSource, "source-marker")); err != nil || string(marker) != "source revision one\n" {
		t.Fatalf("source marker = %q, %v", marker, err)
	}
	pointer, err := os.ReadFile(repocontract.SourceRootPointerPath(home))
	if err != nil || strings.TrimSpace(string(pointer)) != expectedSource {
		t.Fatalf("source-root pointer = %q, %v", pointer, err)
	}
	artifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.17.6", fixture.vaultAsset)
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("minimal release installed managed-service resource artifact: %v", err)
	}
	record, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatalf("setup record: %v", err)
	}
	for _, want := range []string{
		"argv=setup --profile minimal",
		"source=" + expectedSource,
		"pwd=" + expectedSource,
	} {
		if !strings.Contains(string(record), want) {
			t.Fatalf("setup record missing %q:\n%s", want, record)
		}
	}
	nodeBundleCLI := filepath.Join(installDir, "vrooli-bridge"+extension)
	nodeBundleAgent := filepath.Join(installDir, "vrooli-bridge-agent"+extension)
	assertInstalledRecordContains(t, home,
		installedBinary,
		installedBinary+".fp",
		nodeBundleCLI,
		nodeBundleCLI+".fp",
		nodeBundleAgent,
		nodeBundleAgent+".fp",
		supportWatchdog,
		supportLoop,
		supportLoopManifest,
		repocontract.SourceCacheDir(home, fixture.sourceDigest),
		repocontract.SourceRootPointerPath(home),
	)
	for _, want := range []string{
		"Installed authenticated Vrooli CLI to " + installedBinary,
		"Installed authenticated Vrooli source to " + expectedSource,
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestInstallMinimalProfileSkipsManagedServiceArtifacts(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*Options)
	}{
		{name: "minimal profile", set: func(opts *Options) { opts.Profile = "minimal" }},
		{name: "explicit no-resources", set: func(opts *Options) { opts.NoResources = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFixtureRelease(t)
			home := t.TempDir()
			installDir := filepath.Join(home, "bin")
			var downloads []string
			opts := fixture.options(home)
			opts.InstallDir = installDir
			tc.set(&opts)
			opts.Download = func(assetURL, destination string) error {
				downloads = append(downloads, assetURL)
				return defaultDownload(assetURL, destination)
			}
			if _, err := Install(context.Background(), opts); err != nil {
				t.Fatalf("Install: %v", err)
			}
			for _, assetURL := range downloads {
				if strings.HasSuffix(assetURL, "/"+ResourceIndexAsset) || strings.HasSuffix(assetURL, "/"+fixture.vaultAsset) {
					t.Fatalf("lightweight install downloaded managed-service artifact %s", assetURL)
				}
			}
			artifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.17.6", fixture.vaultAsset)
			if _, err := os.Stat(artifact); !os.IsNotExist(err) {
				t.Fatalf("lightweight install staged managed-service artifact: %v", err)
			}
			extension := ""
			if runtime.GOOS == "windows" {
				extension = ".exe"
			}
			for _, name := range []string{"vrooli" + extension, "vrooli-bridge" + extension, "vrooli-bridge-agent" + extension} {
				if _, err := os.Stat(filepath.Join(installDir, name)); err != nil {
					t.Fatalf("lightweight install missing %s: %v", name, err)
				}
			}
		})
	}
}

func TestInstallRejectsUnknownProfileBeforeMutation(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	opts := fixture.options(home)
	opts.InstallDir, opts.Profile = installDir, "staging"
	if _, err := Install(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "unknown setup profile") {
		t.Fatalf("Install error = %v, want unknown profile", err)
	}
	if _, err := os.Stat(installDir); !os.IsNotExist(err) {
		t.Fatalf("unknown profile created install dir: %v", err)
	}
}

func TestInstallPreservesSetupExitCode(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	t.Setenv("VROOLI_SETUP_RECORD", filepath.Join(t.TempDir(), "setup.record"))
	t.Setenv("VROOLI_SETUP_EXIT", "7")
	opts := fixture.options(home)
	opts.RunSetup, opts.Profile = true, "minimal"
	_, err := Install(context.Background(), opts)
	var setupExit *SetupExitError
	if !errors.As(err, &setupExit) || setupExit.Code != 7 {
		t.Fatalf("Install error = %v, want SetupExitError code 7", err)
	}
}

func TestInstallRejectsTamperedAssetBeforeWritingFiles(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	withTamper, err := os.OpenFile(fixture.binaryPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = withTamper.WriteString("tampered\n")
	withTamper.Close()
	opts := fixture.options(home)
	opts.InstallDir = installDir
	_, err = Install(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("Install error = %v, want checksum mismatch", err)
	}
	if _, statErr := os.Stat(installDir); !os.IsNotExist(statErr) {
		t.Fatalf("install dir was created after rejected asset: %v", statErr)
	}
}

func TestInstallRejectsBadSignature(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	writeFixtureFile(t, fixture.signaturePath, []byte(base64.StdEncoding.EncodeToString([]byte("not-a-signature"))), 0o644)
	_, err := Install(context.Background(), fixture.options(home))
	if err == nil || !strings.Contains(err.Error(), "signature verification failed") {
		t.Fatalf("Install error = %v, want signature failure", err)
	}
}

func TestInstallSkipsSourceDownloadWhenDigestCacheIsValid(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	cachedRoot := repocontract.SourceRootInCache(home, fixture.sourceDigest)
	writeFixtureFile(t, filepath.Join(cachedRoot, "go.mod"), []byte("module github.com/vrooli/vrooli\n"), 0o644)
	var downloads []string
	opts := fixture.options(home)
	opts.Download = func(assetURL, destination string) error {
		downloads = append(downloads, assetURL)
		if strings.HasSuffix(assetURL, "/"+SourceAsset) {
			t.Fatalf("source archive was downloaded despite a valid digest cache: %s", assetURL)
		}
		return defaultDownload(assetURL, destination)
	}
	result, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if result.SourceRoot != cachedRoot {
		t.Fatalf("source root = %q, want %q", result.SourceRoot, cachedRoot)
	}
	pointer, err := os.ReadFile(repocontract.SourceRootPointerPath(home))
	if err != nil || strings.TrimSpace(string(pointer)) != cachedRoot {
		t.Fatalf("pointer = %q, %v", pointer, err)
	}
	if len(downloads) == 0 {
		t.Fatal("expected artifact downloads")
	}
}

func TestInstallCLIOnlySkipsEverythingExceptCLI(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	opts := fixture.options(home)
	opts.InstallDir, opts.CLIOnly = installDir, true
	result, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatalf("Install CLIOnly: %v", err)
	}
	if result.SourceRoot != "" {
		t.Fatalf("CLIOnly source root = %q", result.SourceRoot)
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	want := []string{"vrooli" + extension, "vrooli" + extension + ".fp"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("CLIOnly installed %v, want %v", names, want)
	}
	if _, err := os.Stat(repocontract.SourceCacheRoot(home)); !os.IsNotExist(err) {
		t.Fatalf("CLIOnly installed source: %v", err)
	}
	cliBinary := filepath.Join(installDir, "vrooli"+extension)
	assertInstalledRecordContains(t, home, cliBinary, cliBinary+".fp")
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range record.Entries {
		if entry.Scope != cliinstall.ScopeRuntime || (entry.Path != cliBinary && entry.Path != cliBinary+".fp") {
			t.Fatalf("CLIOnly recorded unexpected artifact %+v", entry)
		}
	}
}

func TestInstallRejectsRunSetupWithoutSource(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	opts := fixture.options(home)
	opts.InstallDir, opts.InstallSource, opts.RunSetup = installDir, false, true
	_, err := Install(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "requires source installation") {
		t.Fatalf("Install error = %v", err)
	}
	if _, statErr := os.Stat(installDir); !os.IsNotExist(statErr) {
		t.Fatalf("install dir was created before early validation failed: %v", statErr)
	}
}

func TestExtractSourceArchiveRejectsTraversalAndEscapingSymlink(t *testing.T) {
	cases := []struct {
		name    string
		entries []tarFixtureEntry
		wantErr string
	}{
		{
			name: "parent traversal",
			entries: []tarFixtureEntry{
				{name: "Vrooli/../../escape", body: "bad", mode: 0o644},
			},
			wantErr: "escapes the extraction root",
		},
		{
			name: "escaping symlink",
			entries: []tarFixtureEntry{
				{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644},
				{name: "Vrooli/link", linkname: "../../outside", typeflag: tar.TypeSymlink},
			},
			wantErr: "escapes the extraction root",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "source.tar.gz")
			writeSourceArchive(t, archive, tc.entries)
			stage := t.TempDir()
			if _, err := extractSourceArchive(archive, stage); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("extractSourceArchive error = %v, want %q", err, tc.wantErr)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(stage), "escape")); err == nil {
				t.Fatal("archive wrote outside extraction stage")
			}
		})
	}
}

func TestSafeAssetNameAndManifestValidation(t *testing.T) {
	for _, safe := range []string{"vrooli_linux_amd64", "SHA256SUMS", "vault_linux_amd64", "vrooli-bridge-agent_windows_arm64.exe"} {
		if !SafeAssetName(safe) {
			t.Errorf("SafeAssetName(%q) = false", safe)
		}
	}
	for _, unsafe := range []string{"", ".", "..", "../evil", "a/b", `a\b`, "a..b", "name with space"} {
		if SafeAssetName(unsafe) {
			t.Errorf("SafeAssetName(%q) = true", unsafe)
		}
	}
	manifestPath := filepath.Join(t.TempDir(), "SHA256SUMS")
	digest := strings.Repeat("a", 64)
	writeFixtureFile(t, manifestPath, []byte(digest+"  valid_asset\n"+digest+"  ../evil\n"), 0o644)
	if _, err := LoadManifest(manifestPath); err == nil || !strings.Contains(err.Error(), "unsafe asset name") {
		t.Fatalf("LoadManifest error = %v", err)
	}
	writeFixtureFile(t, manifestPath, []byte("not-a-digest valid\n"), 0o644)
	if _, err := LoadManifest(manifestPath); err == nil || !strings.Contains(err.Error(), "invalid SHA-256") {
		t.Fatalf("LoadManifest malformed error = %v", err)
	}
}

func TestPathContainsDir(t *testing.T) {
	dir := filepath.Join("home", "u", ".vrooli", "bin")
	pathValue := strings.Join([]string{"/usr/bin", dir + string(filepath.Separator)}, string(filepath.ListSeparator))
	if !pathContainsDir(pathValue, dir) {
		t.Fatal("pathContainsDir missed normalized entry")
	}
	if pathContainsDir("/usr/bin:/bin", dir) {
		t.Fatal("pathContainsDir matched unrelated path")
	}
}

type tarFixtureEntry struct {
	name     string
	body     string
	linkname string
	mode     int64
	typeflag byte
}

func writeSourceArchive(t *testing.T, destination string, entries []tarFixtureEntry) {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     entry.mode,
			Size:     int64(len(entry.body)),
			Typeflag: typeflag,
			Linkname: entry.linkname,
		}
		if typeflag == tar.TypeSymlink {
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if typeflag == tar.TypeReg && entry.body != "" {
			if _, err := tw.Write([]byte(entry.body)); err != nil {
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
	writeFixtureFile(t, destination, buffer.Bytes(), 0o644)
}

func writeFixtureFile(t *testing.T, path string, contents []byte, mode os.FileMode) {
	t.Helper()
	// Temporary fixtures are explicitly owner-private so operator umask
	// values such as 0002 or 0022 cannot make state directories public.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, mode); err != nil {
		t.Fatal(err)
	}
}

func TestExtractSourceArchiveSanitizesAbsoluteSymlinks(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "source.tar.gz")
	writeSourceArchive(t, archive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644},
		{name: "Vrooli/AGENTS.md", body: "shared instructions\n", mode: 0o644},
		{name: "Vrooli/CLAUDE.md", linkname: "/home/someone/Vrooli/AGENTS.md", typeflag: tar.TypeSymlink},
		{name: "Vrooli/external", linkname: "/home/someone/.vrooli/research", typeflag: tar.TypeSymlink},
	})
	stage := t.TempDir()
	root, err := extractSourceArchive(archive, stage)
	if err != nil {
		t.Fatalf("extractSourceArchive: %v", err)
	}
	linkPath := filepath.Join(root, "CLAUDE.md")
	linkTarget, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("readlink internal remap: %v", err)
	}
	if filepath.IsAbs(linkTarget) {
		t.Fatalf("internal remap remained absolute: %s", linkTarget)
	}
	content, err := os.ReadFile(linkPath)
	if err != nil || string(content) != "shared instructions\n" {
		t.Fatalf("remapped symlink content = %q, %v", content, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "external")); !os.IsNotExist(err) {
		t.Fatalf("external absolute symlink was created: %v", err)
	}
}

func TestSourceSymlinkFallbackCopiesFilesAndDirectories(t *testing.T) {
	original := createSymlink
	t.Cleanup(func() { createSymlink = original })
	createSymlink = func(string, string) error { return errors.New("symlink privilege unavailable") }

	root := t.TempDir()
	writeFixtureFile(t, filepath.Join(root, "real", "nested", "file.txt"), []byte("copied\n"), 0o644)
	fileLink := filepath.Join(root, "file-link")
	if err := createSourceSymlink(fileLink, filepath.Join("real", "nested", "file.txt")); err != nil {
		t.Fatalf("file fallback: %v", err)
	}
	if content, err := os.ReadFile(fileLink); err != nil || string(content) != "copied\n" {
		t.Fatalf("file fallback content = %q, %v", content, err)
	}
	dirLink := filepath.Join(root, "dir-link")
	if err := createSourceSymlink(dirLink, "real"); err != nil {
		t.Fatalf("directory fallback: %v", err)
	}
	if content, err := os.ReadFile(filepath.Join(dirLink, "nested", "file.txt")); err != nil || string(content) != "copied\n" {
		t.Fatalf("directory fallback content = %q, %v", content, err)
	}
}

func TestInstallRejectsUnsupportedTargetBeforeManifestRead(t *testing.T) {
	fixture := newFixtureRelease(t)
	opts := fixture.options(t.TempDir())
	opts.GOOS = "plan9"
	opts.GOARCH = "amd64"
	if _, err := Install(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "unsupported release target") {
		t.Fatalf("unsupported target error = %v", err)
	}
}

func TestInstallRejectsIncompleteNodeBundleBeforeMutation(t *testing.T) {
	fixture := newFixtureRelease(t)
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	target := publicbundle.Target{OS: fixture.targetOS, Arch: fixture.targetArch}
	manifestLoop := filepath.Join(fixture.dir, publicbundle.AutohealLoopManifestAssetName(target))
	if err := os.Remove(manifestLoop); err != nil {
		t.Fatal(err)
	}
	fixture.writeManifestAndSignature(t, fixture.privateKey)
	opts := fixture.options(home)
	opts.InstallDir = installDir
	_, err := Install(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "missing required node bundle asset") {
		t.Fatalf("Install error = %v, want incomplete-bundle error", err)
	}
	if _, statErr := os.Stat(installDir); !os.IsNotExist(statErr) {
		t.Fatalf("incomplete release mutated install dir: %v", statErr)
	}
}

func TestInstallRecordsAuthenticatedReleaseReceipt(t *testing.T) {
	fixture := newFixtureRelease(t)
	revision := strings.Repeat("b", 40)
	fixture.addReleaseInfo(t, ReleaseInfo{
		Version:  "v0.0.0-edge.0123456789ab",
		Channel:  ChannelEdge,
		Revision: revision,
		BuiltAt:  "2026-12-17T00:00:00Z",
	})
	home := t.TempDir()
	var stdout bytes.Buffer
	opts := fixture.options(home)
	opts.Stdout = &stdout
	opts.Profile = "minimal"
	result, err := Install(context.Background(), opts)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if result.Release == nil || result.Release.Revision != revision || result.Release.Channel != ChannelEdge {
		t.Fatalf("result release = %+v", result.Release)
	}
	if result.ReceiptPath != ReceiptPath(home) {
		t.Fatalf("receipt path = %q, want %q", result.ReceiptPath, ReceiptPath(home))
	}
	receipt, ok, err := ReadReceipt(home)
	if err != nil || !ok {
		t.Fatalf("ReadReceipt = %+v ok=%v err=%v", receipt, ok, err)
	}
	if receipt.Version != "v0.0.0-edge.0123456789ab" || receipt.Channel != ChannelEdge || receipt.Revision != revision {
		t.Fatalf("receipt identity = %+v", receipt)
	}
	if receipt.SourceDigest != fixture.sourceDigest || receipt.SourceRoot != result.SourceRoot || receipt.SetupProfile != "minimal" {
		t.Fatalf("receipt install facts = %+v", receipt)
	}
	if receipt.BinaryPath != result.BinaryPath || receipt.InstallDir != opts.InstallDir || receipt.InstalledAt == "" {
		t.Fatalf("receipt paths/time = %+v", receipt)
	}
	assertInstalledRecordContains(t, home, ReceiptPath(home))
	for _, want := range []string{"Authenticated release v0.0.0-edge.0123456789ab (edge, revision bbbbbbbbbbbb)", "Installed authenticated Vrooli source"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("stdout missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestInstallRejectsMismatchedReleaseProvenanceBeforeMutation(t *testing.T) {
	fixture := newFixtureRelease(t)
	fixture.addReleaseInfo(t, ReleaseInfo{
		Version:      "v1.2.3",
		Channel:      ChannelRelease,
		Revision:     strings.Repeat("c", 40),
		SourceSHA256: strings.Repeat("0", 64),
	})
	home := t.TempDir()
	installDir := filepath.Join(home, "bin")
	opts := fixture.options(home)
	opts.InstallDir = installDir
	if _, err := Install(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "does not match authenticated source archive") {
		t.Fatalf("Install error = %v", err)
	}
	if _, err := os.Stat(installDir); !os.IsNotExist(err) {
		t.Fatalf("install dir created after provenance mismatch: %v", err)
	}
}

func TestInstallRejectsProvenanceMissingTarget(t *testing.T) {
	fixture := newFixtureRelease(t)
	fixture.addReleaseInfo(t, ReleaseInfo{
		Version:  "v1.2.3",
		Channel:  ChannelRelease,
		Revision: strings.Repeat("d", 40),
		Targets:  []string{"plan9/amd64"},
	})
	home := t.TempDir()
	opts := fixture.options(home)
	if _, err := Install(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "does not include target") {
		t.Fatalf("Install error = %v", err)
	}
}

func TestReadReceiptRejectsCorruptAndUnsupportedRecords(t *testing.T) {
	home := t.TempDir()
	if _, ok, err := ReadReceipt(home); err != nil || ok {
		t.Fatalf("missing receipt = ok=%v err=%v", ok, err)
	}
	path := ReceiptPath(home)
	writeFixtureFile(t, path, []byte("{not-json"), 0o644)
	if _, _, err := ReadReceipt(home); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt receipt error = %v", err)
	}
	writeFixtureFile(t, path, []byte(`{"schema_version":99,"version":"v1"}`+"\n"), 0o644)
	if _, _, err := ReadReceipt(home); err == nil || !strings.Contains(err.Error(), "unsupported receipt schema") {
		t.Fatalf("unsupported receipt error = %v", err)
	}
}

func TestReceiptRemembersWhereEarlierReleasesLeftData(t *testing.T) {
	home := t.TempDir()
	install := func(root string) Receipt {
		t.Helper()
		receipt := Receipt{Version: "1.0.0", SourceRoot: root}
		if err := receipt.follow(home); err != nil {
			t.Fatal(err)
		}
		if _, err := writeReceipt(home, receipt); err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	if _, err := writeReceipt(home, Receipt{Version: "0.9.0", SourceRoot: "/one"}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ root, runsFrom string }{{"/two", "/two"}, {"/three", "/three"}, {"", "/three"}, {"/four", "/four"}} {
		if got := install(step.root); got.DataLeftIn != "/one" || got.RunsFrom != step.runsFrom || !got.DataOutside {
			t.Errorf("after installing %q: %+v", step.root, got)
		}
	}
	home = t.TempDir()
	if first := install("/one"); first.DataLeftIn != "" {
		t.Errorf("first install: %+v", first)
	}
	if second := install("/two"); second.DataLeftIn != "" {
		t.Errorf("nothing was left in a release folder, but the receipt says %+v", second)
	}
}
