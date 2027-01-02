package releaseinstall

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func discoveryFullFixture(t *testing.T) (*fixtureRelease, []byte) {
	t.Helper()
	f := newFixtureReleaseForTarget(t, "windows", "amd64")
	f.addReleaseInfo(t, ReleaseInfo{
		Version: "v1.2.3", Revision: strings.Repeat("b", 40),
		Targets: []string{"windows/amd64"},
	})
	anchor, err := os.ReadFile(f.publicKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	return f, anchor
}

func discoveryFetch(dir string, fetched, addresses, dirs *[]string) runtimeFetchFunc {
	return func(ctx context.Context, address, path string, limit int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if limit <= 0 {
			return errors.New("unbounded metadata fetch")
		}
		asset := filepath.Base(address)
		raw, err := os.ReadFile(filepath.Join(dir, asset))
		if err != nil {
			return err
		}
		*fetched = append(*fetched, asset)
		if addresses != nil {
			*addresses = append(*addresses, address)
		}
		if dirs != nil {
			*dirs = append(*dirs, filepath.Dir(path))
		}
		return os.WriteFile(path, raw, 0o600)
	}
}

func TestDiscoverReleaseResolvesExactIdentityFromLocalAndWebMetadataOnly(t *testing.T) {
	ctx := t.Context()

	f, anchor := discoveryFullFixture(t)
	before, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	result, err := discoverRelease(ctx, ReleaseDiscoveryRequest{
		Source:  ReleaseDiscoverySource{ID: "media", Files: f.dir},
		Target:  publicbundle.Target{OS: "windows", Arch: "amd64"},
		Profile: "development",
	}, anchor, nil)
	if err != nil {
		t.Fatalf("local discovery: %v", err)
	}
	after, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("local discovery changed release files: %d -> %d", len(before), len(after))
	}
	manifestRaw, err := os.ReadFile(f.manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if result.SchemaVersion != ReleaseDiscoverySchemaVersion || result.SourceID != "media" ||
		result.Version != "v1.2.3" || result.Revision != strings.Repeat("b", 40) ||
		result.Channel != ChannelRelease || result.SourceDigest != f.sourceDigest ||
		result.Publisher != publisherFingerprint(anchor) || result.ManifestSHA256 != hashBytes(manifestRaw) ||
		result.Profile != "development" || result.Target != (publicbundle.Target{OS: "windows", Arch: "amd64"}) ||
		!slices.Equal(result.Targets, []string{"windows/amd64"}) {
		t.Fatalf("local result = %+v", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "https://") || strings.Contains(string(encoded), "latest") || strings.Contains(string(encoded), f.dir) {
		t.Fatalf("discovery result carried a locator: %s", encoded)
	}

	fetched, addresses, dirs := []string{}, []string{}, []string{}
	web, err := discoverRelease(ctx, ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/Vrooli/Vrooli/releases/latest/download"},
		Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "development",
	}, anchor, discoveryFetch(f.dir, &fetched, &addresses, &dirs))
	if err != nil {
		t.Fatalf("web discovery: %v", err)
	}
	wantFetched := []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset}
	if !slices.Equal(fetched, wantFetched) {
		t.Fatalf("web fetched = %v, want metadata only %v", fetched, wantFetched)
	}
	if len(addresses) != len(wantFetched) || !strings.HasPrefix(addresses[0], "https://fixture.invalid/Vrooli/Vrooli/releases/latest/download/") {
		t.Fatalf("web addresses = %v", addresses)
	}
	if web.Version != result.Version || web.ManifestSHA256 != result.ManifestSHA256 || web.Publisher != result.Publisher {
		t.Fatalf("web result = %+v; local = %+v", web, result)
	}
	if _, err := os.Lstat(dirs[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("discovery temporary files remain: %v", err)
	}

	runtime := newRuntimeFixture(t)
	runtime.optionsFor(t, t.TempDir(), "v1.2.3")
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	runtimeFetched, runtimeDirs := []string{}, []string{}
	minimal, err := discoverRelease(ctx, ReleaseDiscoveryRequest{
		Source:  ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/releases/latest/download"},
		Target:  target,
		Profile: "minimal",
	}, runtime.anchor, discoveryFetch(runtime.dir, &runtimeFetched, nil, &runtimeDirs))
	if err != nil {
		t.Fatalf("minimal discovery: %v", err)
	}
	wantRuntime := append(append([]string(nil), wantFetched...), publicbundle.RuntimeAssetName(target))
	if !slices.Equal(runtimeFetched, wantRuntime) {
		t.Fatalf("minimal fetched = %v, want %v", runtimeFetched, wantRuntime)
	}
	if minimal.Profile != "minimal" || minimal.Version != "v1.2.3" || minimal.Revision != strings.Repeat("a", 40) ||
		minimal.SourceDigest != runtime.sourceDigest || minimal.SchemaVersion != ReleaseDiscoverySchemaVersion {
		t.Fatalf("minimal result = %+v", minimal)
	}
	if _, err := os.Lstat(runtimeDirs[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("minimal discovery temporary files remain: %v", err)
	}

	pinned, err := discoverRelease(ctx, ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "media", Files: f.dir},
		Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "production", Version: "v1.2.3",
	}, anchor, nil)
	if err != nil || pinned.Profile != "production" || pinned.Version != "v1.2.3" {
		t.Fatalf("pinned discovery = %+v, %v", pinned, err)
	}
}

func TestDiscoverReleaseRefusesUntrustedOrUnavailableMetadata(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	source := func(f *fixtureRelease) ReleaseDiscoverySource {
		return ReleaseDiscoverySource{ID: "media", Files: f.dir}
	}
	request := func(f *fixtureRelease, profile string) ReleaseDiscoveryRequest {
		return ReleaseDiscoveryRequest{Source: source(f), Target: target, Profile: profile}
	}
	tests := []struct {
		name    string
		make    func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest)
		message string
	}{
		{
			name: "changed info",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				raw, err := os.ReadFile(filepath.Join(f.dir, InfoAsset))
				if err != nil {
					t.Fatal(err)
				}
				writeFixtureFile(t, filepath.Join(f.dir, InfoAsset), append(raw, ' '), 0o644)
				return f, anchor, request(f, "development")
			},
			message: "does not match its signed digest",
		},
		{
			name: "changed manifest",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				raw, err := os.ReadFile(f.manifestPath)
				if err != nil {
					t.Fatal(err)
				}
				writeFixtureFile(t, f.manifestPath, append(raw, '\n'), 0o644)
				return f, anchor, request(f, "development")
			},
			message: "signature verification failed",
		},
		{
			name: "substituted public key",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				writeFixtureFile(t, f.publicKeyPath, []byte("not the compiled key\n"), 0o644)
				return f, anchor, request(f, "development")
			},
			message: "unexpected release public key",
		},
		{
			name: "prerelease",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f := newFixtureReleaseForTarget(t, "windows", "amd64")
				f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3-rc.1", Revision: strings.Repeat("b", 40)})
				anchor, _ := os.ReadFile(f.publicKeyPath)
				return f, anchor, request(f, "development")
			},
			message: "exact clean fixed stable release",
		},
		{
			name: "dirty and edge",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f := newFixtureReleaseForTarget(t, "windows", "amd64")
				f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Dirty: true})
				anchor, _ := os.ReadFile(f.publicKeyPath)
				return f, anchor, request(f, "development")
			},
			message: "exact clean fixed stable release",
		},
		{
			name: "unsupported target",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Target = publicbundle.Target{OS: "plan9", Arch: "amd64"}
				return f, anchor, req
			},
			message: "unsupported release target",
		},
		{
			name: "target missing from provenance",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Target = publicbundle.Target{OS: "linux", Arch: "amd64"}
				return f, anchor, req
			},
			message: "does not include target linux/amd64",
		},
		{
			name: "minimal on non-Windows target",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f := newFixtureReleaseForTarget(t, "linux", "amd64")
				f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40)})
				anchor, _ := os.ReadFile(f.publicKeyPath)
				req := request(f, "minimal")
				req.Target = publicbundle.Target{OS: "linux", Arch: "amd64"}
				return f, anchor, req
			},
			message: "requires the Windows x64 managed target",
		},
		{
			name: "absent provenance",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f := newFixtureReleaseForTarget(t, "windows", "amd64")
				anchor, _ := os.ReadFile(f.publicKeyPath)
				return f, anchor, request(f, "development")
			},
			message: "required release provenance",
		},
		{
			name: "absent runtime metadata",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				return f, anchor, request(f, "minimal")
			},
			message: "does not include the required vrooli-runtime-windows-amd64-v1.json",
		},
		{
			name: "absent source archive",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				if err := os.Remove(filepath.Join(f.dir, SourceAsset)); err != nil {
					t.Fatal(err)
				}
				f.writeManifestAndSignature(t, f.privateKey)
				return f, anchor, request(f, "development")
			},
			message: "source",
		},
		{
			name: "absent node bundle asset",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				if err := os.Remove(filepath.Join(f.dir, publicbundle.CLIAssetName(target))); err != nil {
					t.Fatal(err)
				}
				f.writeManifestAndSignature(t, f.privateKey)
				return f, anchor, request(f, "development")
			},
			message: "missing required node bundle asset",
		},
		{
			name: "profile unavailable for target inventory",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f := newRuntimeFixture(t)
				f.optionsFor(t, t.TempDir(), "v1.2.3")
				raw, err := os.ReadFile(filepath.Join(f.dir, publicbundle.RuntimeAssetName(target)))
				if err != nil {
					t.Fatal(err)
				}
				writeFixtureFile(t, filepath.Join(f.dir, publicbundle.RuntimeAssetName(target)), append(raw, ' '), 0o600)
				return f.fixtureRelease, f.anchor, request(f.fixtureRelease, "minimal")
			},
			message: "does not match its signed digest",
		},
		{
			name: "unknown profile",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				return f, anchor, request(f, "tester")
			},
			message: "--profile",
		},
		{
			name: "both sources",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Source.ReleaseURL = "https://fixture.invalid/releases/latest/download"
				return f, anchor, req
			},
			message: "choose either",
		},
		{
			name: "neither source",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Source.Files = ""
				return f, anchor, req
			},
			message: "choose either",
		},
		{
			name: "missing source id",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Source.ID = ""
				return f, anchor, req
			},
			message: "source id is required",
		},
		{
			name: "plaintext address",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Source = ReleaseDiscoverySource{ID: "signed", ReleaseURL: "http://fixture.invalid/releases/latest/download"}
				return f, anchor, req
			},
			message: "credential-free HTTPS",
		},
		{
			name: "address with credentials",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Source = ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://user@fixture.invalid/releases/latest/download"}
				return f, anchor, req
			},
			message: "credential-free HTTPS",
		},
		{
			name: "mismatched version pin",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Version = "v1.2.4"
				return f, anchor, req
			},
			message: "does not match the requested fixed release",
		},
		{
			name: "floating version pin",
			make: func(t *testing.T) (*fixtureRelease, []byte, ReleaseDiscoveryRequest) {
				f, anchor := discoveryFullFixture(t)
				req := request(f, "development")
				req.Version = "latest"
				return f, anchor, req
			},
			message: "exact fixed stable release tag",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, anchor, req := tc.make(t)
			got, err := discoverRelease(ctx, req, anchor, func(context.Context, string, string, int64) error {
				t.Fatal("unexpected release fetch")
				return nil
			})
			if f == nil || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("result = %+v, err = %v, want %q", got, err, tc.message)
			}
		})
	}
}

func TestDiscoverReleaseDoesNotFallBackToEnvironmentOrAcceptFloatingInput(t *testing.T) {
	f, anchor := discoveryFullFixture(t)
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Other/Repo")
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", f.dir)
	t.Setenv("VROOLI_VERSION", "v9.9.9")
	fetches := 0
	fetch := func(context.Context, string, string, int64) error {
		fetches++
		return errors.New("unexpected fetch")
	}
	if _, err := discoverRelease(t.Context(), ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "signed"}, Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "development",
	}, anchor, fetch); err == nil {
		t.Fatal("empty source used hidden environment fallback")
	}
	if _, err := discoverRelease(t.Context(), ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/releases/latest/download"},
		Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "development", Version: "latest",
	}, anchor, fetch); err == nil {
		t.Fatal("floating version accepted")
	}
	if fetches != 0 {
		t.Fatalf("fetch called %d times for refused requests", fetches)
	}
	pinned, err := discoverRelease(t.Context(), ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "media", Files: f.dir}, Target: publicbundle.Target{OS: "windows", Arch: "amd64"},
		Profile: "development", Version: "v1.2.3",
	}, anchor, fetch)
	if err != nil || pinned.Version != "v1.2.3" || fetches != 0 {
		t.Fatalf("explicit fixed discovery = %+v, err = %v, fetches = %d", pinned, err, fetches)
	}
}

func TestDiscoverReleaseCanceledRequestLeavesNoPartialMetadata(t *testing.T) {
	ctx := t.Context()
	f, anchor := discoveryFullFixture(t)
	req := ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/releases/latest/download"},
		Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "development",
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	calls := 0
	if _, err := discoverRelease(canceled, req, anchor, func(context.Context, string, string, int64) error {
		calls++
		return nil
	}); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("pre-canceled discovery err = %v, calls = %d", err, calls)
	}

	var dir, partial string
	seen := 0
	active := discoveryFetch(f.dir, &[]string{}, nil, nil)
	canceled, cancel = context.WithCancel(ctx)
	err := func() error {
		_, err := discoverRelease(canceled, req, anchor, func(ctx context.Context, address, path string, limit int64) error {
			seen++
			if seen == 2 {
				dir, partial = filepath.Dir(path), path
				if err := os.WriteFile(path, []byte("partial release metadata"), 0o600); err != nil {
					return err
				}
				cancel()
				return context.Canceled
			}
			return active(ctx, address, path, limit)
		})
		return err
	}()
	if !errors.Is(err, context.Canceled) || dir == "" {
		t.Fatalf("canceled discovery err = %v, partial dir = %q", err, dir)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary discovery directory remains: %v", err)
	}
	if _, err := os.Lstat(partial); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial metadata remains: %v", err)
	}
}
