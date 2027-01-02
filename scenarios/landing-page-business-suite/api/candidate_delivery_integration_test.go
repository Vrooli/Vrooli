//go:build integration

package main

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	updatehttp "landing-page-business-suite-api/handlers/delivery"
	"landing-page-business-suite-api/internal/delivery"
)

type candidateDelivery struct {
	appKey, version, name, digest string
	size                          int64
}

// The single candidate runner has no installed base version. Use the same
// public feed as the desktop client and independently verify its receipt.
func (want candidateDelivery) verify(ctx context.Context, origin, storage string, minio *http.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	client := *minio
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(address string, status int) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, errors.New("invalid fixture URL")
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("fixture request failed")
		}
		if resp.StatusCode != status {
			resp.Body.Close()
			return nil, fmt.Errorf("expected HTTP %d, received %d", status, resp.StatusCode)
		}
		return resp, nil
	}
	base := origin + "/api/v1/updates/" + url.PathEscape(want.appKey) + "/stable/"
	manifest, err := get(base+"latest-linux.yml", http.StatusOK)
	if err != nil {
		return fmt.Errorf("check for update: %w", err)
	}
	defer manifest.Body.Close()
	var feed struct {
		Version, Path, SHA512 string
		Files                 []struct {
			URL, SHA512 string
			Size        int64
		}
		Vrooli map[string]string
	}
	if err := yaml.NewDecoder(io.LimitReader(manifest.Body, 64<<10)).Decode(&feed); err != nil {
		return fmt.Errorf("decode Linux update feed: %w", err)
	}
	if !strings.Contains(manifest.Header.Get("Cache-Control"), "no-store") || feed.Version != want.version || feed.Path != want.name || feed.SHA512 != want.digest ||
		feed.Vrooli["applicationKey"] != want.appKey || feed.Vrooli["channel"] != "stable" || feed.Vrooli["artifactRef"] != "sha512:"+want.digest ||
		len(feed.Files) != 1 || feed.Files[0].URL != want.name || feed.Files[0].SHA512 != want.digest || feed.Files[0].Size != want.size {
		return errors.New("Linux update feed does not describe the admitted candidate")
	}
	redirect, err := get(base+url.PathEscape(feed.Path), http.StatusFound)
	if err != nil {
		return fmt.Errorf("request installer: %w", err)
	}
	defer redirect.Body.Close()
	location, err := redirect.Location()
	if err != nil || location.User != nil || location.Scheme != "https" || location.Scheme+"://"+location.Host != storage || redirect.Header.Get("Cache-Control") != "no-store" {
		return errors.New("installer must redirect privately to isolated storage")
	}
	download, err := get(location.String(), http.StatusOK)
	if err != nil {
		return fmt.Errorf("read installer: %w", err)
	}
	defer download.Body.Close()
	h := sha512.New()
	n, err := io.Copy(h, io.LimitReader(download.Body, want.size+1))
	if err != nil || n != want.size || base64.StdEncoding.EncodeToString(h.Sum(nil)) != want.digest {
		return errors.New("downloaded installer differs from the admitted candidate")
	}
	events, err := get(origin+"/__journey/evidence", http.StatusOK)
	if err != nil {
		return fmt.Errorf("check update events: %w", err)
	}
	defer events.Body.Close()
	var counts map[string]int
	if json.NewDecoder(io.LimitReader(events.Body, 1<<14)).Decode(&counts) != nil || counts["update_check"] != 1 || counts["update_download"] != 1 {
		return errors.New("expected one update check and one download event")
	}
	return nil
}

func TestCandidateDeliveryClient(t *testing.T) {
	const body = "fixture bytes"
	digest := sha512.Sum512([]byte(body))
	want := candidateDelivery{"app", "1.0.0", "next.AppImage", base64.StdEncoding.EncodeToString(digest[:]), int64(len(body))}
	for _, fault := range []string{"success", "feed", "redirect", "bytes", "events"} {
		t.Run(fault, func(t *testing.T) {
			storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fault == "bytes" {
					io.WriteString(w, "wrong content")
					return
				}
				io.WriteString(w, body)
			}))
			defer storage.Close()
			router := http.NewServeMux()
			const route = "/api/v1/updates/app/stable/"
			router.HandleFunc(route+"latest-linux.yml", func(w http.ResponseWriter, _ *http.Request) {
				version := want.version
				if fault == "feed" {
					version = "0.0.1"
				}
				payload, err := updatehttp.BuildElectronManifest(&delivery.Artifact{AppKey: want.appKey, ReleaseVersion: version, OriginalFilename: want.name, Platform: "linux", SHA512: want.digest, SizeBytes: want.size}, "")
				if err != nil {
					t.Error(err)
				}
				w.Header().Set("Cache-Control", "private, no-store")
				w.Write(payload)
			})
			router.HandleFunc(route+want.name, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				address := storage.URL
				if fault == "redirect" {
					address = "https://wrong.invalid"
				}
				http.Redirect(w, r, address, http.StatusFound)
			})
			router.HandleFunc("/__journey/evidence", func(w http.ResponseWriter, _ *http.Request) {
				if fault == "events" {
					io.WriteString(w, "{}")
					return
				}
				json.NewEncoder(w).Encode(map[string]int{"update_check": 1, "update_download": 1})
			})
			server := httptest.NewServer(router)
			defer server.Close()
			err := want.verify(t.Context(), server.URL, storage.URL, storage.Client())
			if (err == nil) != (fault == "success") {
				t.Fatalf("result for %s: %v", fault, err)
			}
		})
	}
}
