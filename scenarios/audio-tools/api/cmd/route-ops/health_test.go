package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"audio-tools/internal/catalog"
	"audio-tools/internal/controlplane"
	"audio-tools/internal/routes"
)

func TestCatalogUsesLiveResourceHealthOncePerEvaluation(t *testing.T) {
	model, ok := catalog.DefaultModels().ByID("kokoro-82m-v1.0")
	if !ok {
		t.Fatal("missing fixture")
	}
	const healthy = `{"success":true,"name":"kokoro","installed":true,"running":true,"healthy":true,"status":"healthy"}`
	for _, tc := range []struct {
		name, reply string
		want        bool
	}{
		{"healthy", healthy, true},
		{"stopped", `{"success":true,"name":"kokoro","installed":true,"running":false,"healthy":true,"status":"healthy"}`, false},
		{"wrong resource", `{"success":true,"name":"other","installed":true,"running":true,"healthy":true,"status":"healthy"}`, false},
		{"unsupported", `{"success":true,"name":"kokoro","installed":true,"running":true,"healthy":true,"status":"healthy","resource":{"status_code":"unsupported_platform"}}`, false},
		{"failed", `{"success":false,"name":"kokoro","installed":true,"running":true,"healthy":true,"status":"healthy"}`, false},
		{"malformed", "{", false},
		{"unavailable", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHostProbe("", "")
			calls := 0
			p.plane = controlplane.NewForTest("vrooli", func(ctx context.Context, _ string, args ...string) ([]byte, error) {
				calls++
				if _, ok := ctx.Deadline(); !ok || !slices.Equal(args, []string{"resource", "status", "kokoro", "--health-only", "--json"}) {
					t.Fatalf("unexpected probe %v", args)
				}
				if tc.reply == "" {
					return nil, errors.New("offline")
				}
				return []byte(tc.reply), nil
			})
			for range 2 {
				got, detail := p.Serviceable(routes.New(model))
				if got != tc.want || (detail == "") != got {
					t.Fatalf("got %v %q", got, detail)
				}
			}
			if calls != 1 {
				t.Fatalf("health calls %d", calls)
			}
		})
	}
}

func TestWhisperCatalogBindsLiveSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	models := filepath.Join(home, ".local/share/vrooli/resources/whisper/models")
	if err := os.MkdirAll(models, 0700); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"small", "medium"} {
		if err := os.WriteFile(filepath.Join(models, "ggml-"+size+".bin"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, size, mode, condition, url string
		valid                            bool
	}{
		{"only small", "small", "vulkan", "gpu", defaultWhisperURL, true},
		{"only medium", "medium", "cpu", "cpu", defaultWhisperURL, true},
		{"bad digest", "small", "cpu", "cpu", defaultWhisperURL, false},
		{"wrong endpoint", "medium", "cpu", "cpu", "http://localhost:9999", false},
		{"wrong backend", "medium", "cpu", "gpu", defaultWhisperURL, false},
		{"no placement", "small", "", "cpu", defaultWhisperURL, false},
		{"missing selection", "small", "cpu", "cpu", defaultWhisperURL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newHostProbe(tc.url, "")
			p.condition = tc.condition
			model, _ := catalog.DefaultModels().ByID("whisper-" + tc.size)
			w, err := p.stagedArtifact(model.Artifact, "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "bad digest" {
				w.digest = strings.Repeat("0", 64)
			}
			selected := tc.size + "-model"
			if tc.name == "missing selection" {
				selected = ""
			}
			calls := 0
			p.plane = controlplane.NewForTest("vrooli", func(ctx context.Context, _ string, args ...string) ([]byte, error) {
				calls++
				if !slices.Equal(args, []string{"resource", "status", "whisper", "--json"}) {
					t.Fatalf("unexpected status %v", args)
				}
				return []byte(fmt.Sprintf(`{"success":true,"installed":true,"name":"whisper","healthy":true,"running":true,"status":"healthy","resource":{"serving":true,"observed_mode":%q,"raw":{"companions":[{"name":"activity-edge","port":8090,"alive":true}],"selected_data":{"name":%q,"sha256":%q}}}}`, tc.mode, selected, w.digest)), nil
			})
			for _, size := range []string{"small", "medium"} {
				m, _ := catalog.DefaultModels().ByID("whisper-" + size)
				r := routes.New(m)
				ok, detail := p.Serviceable(r)
				if ok {
					ok, detail = p.ArtifactPresent(r)
				}
				if ok != (tc.valid && size == tc.size) {
					t.Fatalf("%s got %t %s", size, ok, detail)
				}
			}
			if calls != 1 {
				t.Fatalf("%d status calls", calls)
			}
		})
	}
}
