package releaseinstall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestDiscoverReleaseTypedOutcomesThroughWrapping(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	webRequest := func() ReleaseDiscoveryRequest {
		return ReleaseDiscoveryRequest{
			Source: ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/releases/latest/download"},
			Target: target, Profile: "development",
		}
	}
	fetchStatus := func(code int) runtimeFetchFunc {
		return func(context.Context, string, string, int64) error {
			return &HTTPStatusError{URL: "https://fixture.invalid/releases/latest/download/SHA256SUMS", StatusCode: code}
		}
	}
	fixtures := map[string]func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc){
		"not published 404": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			return webRequest(), anchor, fetchStatus(http.StatusNotFound)
		},
		"not published 410": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			return webRequest(), anchor, fetchStatus(http.StatusGone)
		},
		"later asset 404 is incomplete": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			active := discoveryFetch(f.dir, &[]string{}, nil, nil)
			calls := 0
			return webRequest(), anchor, func(ctx context.Context, address, path string, limit int64) error {
				calls++
				if calls == 2 {
					return &HTTPStatusError{URL: address, StatusCode: http.StatusNotFound}
				}
				return active(ctx, address, path, limit)
			}
		},
		"unreachable transport": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			return webRequest(), anchor, func(context.Context, string, string, int64) error {
				return &DownloadError{URL: "https://fixture.invalid/SHA256SUMS", Err: errors.New("dial tcp: connection refused")}
			}
		},
		"unreachable server status": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			return webRequest(), anchor, fetchStatus(http.StatusServiceUnavailable)
		},
		"malformed metadata": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f := newFixtureReleaseForTarget(t, "windows", "amd64")
			f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40)})
			writeFixtureFile(t, filepath.Join(f.dir, InfoAsset), []byte("{not json"), 0o644)
			f.writeManifestAndSignature(t, f.privateKey)
			anchor, err := os.ReadFile(f.publicKeyPath)
			if err != nil {
				t.Fatal(err)
			}
			return ReleaseDiscoveryRequest{
				Source: ReleaseDiscoverySource{ID: "media", Files: f.dir}, Target: target, Profile: "development",
			}, anchor, nil
		},
		"incomplete release": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f := newFixtureReleaseForTarget(t, "windows", "amd64")
			anchor, err := os.ReadFile(f.publicKeyPath)
			if err != nil {
				t.Fatal(err)
			}
			return ReleaseDiscoveryRequest{
				Source: ReleaseDiscoverySource{ID: "media", Files: f.dir}, Target: target, Profile: "development",
			}, anchor, nil
		},
		"unsupported target": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			req := webRequest()
			req.Target = publicbundle.Target{OS: "plan9", Arch: "amd64"}
			return req, anchor, fetchStatus(http.StatusNotFound)
		},
		"no stable release": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f := newFixtureReleaseForTarget(t, "windows", "amd64")
			f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3-rc.1", Revision: strings.Repeat("b", 40)})
			anchor, err := os.ReadFile(f.publicKeyPath)
			if err != nil {
				t.Fatal(err)
			}
			return ReleaseDiscoveryRequest{
				Source: ReleaseDiscoverySource{ID: "media", Files: f.dir}, Target: target, Profile: "development",
			}, anchor, nil
		},
		"stale pin": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			return ReleaseDiscoveryRequest{
				Source: ReleaseDiscoverySource{ID: "media", Files: f.dir}, Target: target, Profile: "development", Version: "v1.2.4",
			}, anchor, nil
		},
		"authority unavailable": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, _ := discoveryFullFixture(t)
			_ = f
			return webRequest(), []byte(" \n"), nil
		},
		"invalid source": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			req := webRequest()
			req.Source.Files = f.dir
			return req, anchor, nil
		},
		"floating input": func(t *testing.T) (ReleaseDiscoveryRequest, []byte, runtimeFetchFunc) {
			f, anchor := discoveryFullFixture(t)
			_ = f
			req := webRequest()
			req.Version = "latest"
			return req, anchor, nil
		},
	}
	for name, make := range fixtures {
		t.Run(name, func(t *testing.T) {
			req, anchor, fetch := make(t)
			_, err := discoverRelease(ctx, req, anchor, fetch)
			if err == nil {
				t.Fatal("expected typed refusal")
			}
			var want error
			switch name {
			case "not published 404", "not published 410":
				want = ErrReleaseNotPublished
			case "later asset 404 is incomplete":
				want = ErrReleaseIncomplete
			case "unreachable transport", "unreachable server status":
				want = ErrReleaseUnreachable
			case "malformed metadata":
				want = ErrReleaseMalformed
			case "incomplete release":
				want = ErrReleaseIncomplete
			case "unsupported target":
				want = ErrReleaseUnsupported
			case "no stable release":
				want = ErrReleaseNoStable
			case "stale pin":
				want = ErrReleaseStale
			case "authority unavailable":
				want = ErrReleaseAuthorityUnavailable
			case "invalid source":
				want = ErrReleaseSourceInvalid
			case "floating input":
				want = ErrReleaseInvalidInput
			}
			if !errors.Is(err, want) {
				t.Fatalf("error = %v, want errors.Is %v", err, want)
			}
			if want == ErrReleaseNotPublished || want == ErrReleaseIncomplete {
				if errors.Is(err, ErrReleaseUnreachable) {
					t.Fatalf("absence was misclassified as unreachable: %v", err)
				}
			}
			if name == "not published 404" {
				var status *HTTPStatusError
				if !errors.As(err, &status) || status.StatusCode != http.StatusNotFound {
					t.Fatalf("diagnostic HTTP status lost: %v", err)
				}
				if !strings.Contains(err.Error(), "HTTP 404") || !strings.Contains(err.Error(), "SHA256SUMS") {
					t.Fatalf("diagnostic context lost: %v", err)
				}
				if errors.Is(err, context.Canceled) {
					t.Fatalf("404 mistaken for cancellation: %v", err)
				}
			}
		})
	}
}

func TestDiscoverReleaseCancellationStaysContextCause(t *testing.T) {
	f, anchor := discoveryFullFixture(t)
	_ = f
	req := ReleaseDiscoveryRequest{
		Source: ReleaseDiscoverySource{ID: "signed", ReleaseURL: "https://fixture.invalid/releases/latest/download"},
		Target: publicbundle.Target{OS: "windows", Arch: "amd64"}, Profile: "development",
	}
	_, err := discoverRelease(t.Context(), req, anchor, func(context.Context, string, string, int64) error {
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrReleaseUnreachable) {
		t.Fatalf("canceled discovery error = %v", err)
	}
}

func TestDownloadPreservesTypedHTTPStatusAndLimit(t *testing.T) {
	status := http.StatusNotFound
	body := "missing"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	cases := []int{http.StatusNotFound, http.StatusGone}
	for _, code := range cases {
		t.Run(http.StatusText(code), func(t *testing.T) {
			status = code
			destination := filepath.Join(t.TempDir(), "asset")
			err := download(t.Context(), server.URL+"/SHA256SUMS", destination, 1024)
			var statusErr *HTTPStatusError
			if !errors.As(err, &statusErr) || statusErr.StatusCode != code || statusErr.URL != server.URL+"/SHA256SUMS" {
				t.Fatalf("download error = %v", err)
			}
			if strings.Contains(err.Error(), "HTTP 404") != (code == http.StatusNotFound) {
				t.Fatalf("status text = %v", err)
			}
		})
	}
	status = http.StatusOK
	body = strings.Repeat("x", 2048)
	err := download(t.Context(), server.URL+"/SHA256SUMS", filepath.Join(t.TempDir(), "asset"), 1024)
	if !errors.Is(err, ErrDownloadTooLarge) {
		t.Fatalf("oversize download = %v, want ErrDownloadTooLarge", err)
	}
	body = "sha256  asset\n"
	destination := filepath.Join(t.TempDir(), "asset")
	if err := download(t.Context(), server.URL+"/SHA256SUMS", destination, 1024); err != nil {
		t.Fatalf("valid download: %v", err)
	}
	raw, err := os.ReadFile(destination)
	if err != nil || string(raw) != body {
		t.Fatalf("downloaded = %q, %v", raw, err)
	}
}
