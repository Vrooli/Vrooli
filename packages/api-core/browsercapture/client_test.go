package browsercapture

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/uxcapture"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const testID = "11f8de80-acf2-4bc9-b31a-3919a262e868"

var testImage = []byte("\x89PNG\r\n\x1a\nfixture")

func testManifest() *pb.Bundle {
	return &pb.Bundle{Id: testID, SchemaVersion: "ux-capture.v1", Privacy: &pb.Privacy{RedactionStatus: "complete"}, Source: &pb.Source{Kind: "scenario", Scenario: "notes", Route: "/doc?name=%5BREDACTED%5D"}, Lenses: map[string]*pb.Lens{"L0": {Status: "present"}}, Artifacts: []*pb.Artifact{{Path: "pixels/desktop.png", Kind: "pixels", SizeBytes: int64(len(testImage)), Sha256: fmt.Sprintf("%x", sha256.Sum256(testImage))}}}
}
func TestOwnerCapturesWithPrivateVariant(t *testing.T) {
	t.Setenv(cliutil.EnvShadowScenarios, "")
	t.Setenv(cliutil.EnvInstanceVariant, fmt.Sprintf("test-%d", os.Getpid()))
	t.Setenv(cliutil.EnvVariantDependencies, "device-control")
	target := cliutil.ResolveShadowTarget("device-control")
	if target == "device-control" {
		t.Fatal("test requires an isolated target")
	}
	listener, err := localhttp.Listen(target)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) {
			t.Error("owner authority required")
			http.Error(w, "", 403)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST " + Path + "scenario":
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]any{"manifest": testManifest()})
		case "GET " + Path + "bundles/" + testID + "/artifacts/pixels/desktop.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(testImage)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})}
	go localhttp.Serve(server, listener)
	defer server.Close()
	c := Owner(2 * time.Second)
	request := ScenarioRequest{Scenario: "notes", Route: "/doc?name=private"}
	data, err := c.ScenarioPixels(t.Context(), request)
	if err != nil || string(data) != string(testImage) {
		t.Fatalf("private capture failed: %v", err)
	}
	request.Scenario = "different"
	if _, err := c.ScenarioPixels(t.Context(), request); err == nil {
		t.Fatal("accepted wrong source")
	}
}
func TestUntrustedManifest(t *testing.T) {
	for name, mutate := range map[string]func(*pb.Bundle){
		"empty":           func(m *pb.Bundle) { m.Artifacts = nil },
		"wrong schema":    func(m *pb.Bundle) { m.SchemaVersion = "other" },
		"duplicate":       func(m *pb.Bundle) { m.Artifacts = append(m.Artifacts, m.Artifacts[0]) },
		"bad id":          func(m *pb.Bundle) { m.Id = "../" + m.Id },
		"incomplete":      func(m *pb.Bundle) { m.Privacy.RedactionStatus = "partial" },
		"unknown privacy": func(m *pb.Bundle) { m.Privacy = nil },
		"bad digest":      func(m *pb.Bundle) { m.Artifacts[0].Sha256 = strings.Repeat("z", 64) },
		"large":           func(m *pb.Bundle) { m.Artifacts[0].SizeBytes = 1 << 24 },
		"path":            func(m *pb.Bundle) { m.Artifacts[0].Path = "../pixels/a.png" },
		"windows":         func(m *pb.Bundle) { m.Artifacts[0].Path = "pixels\\evil" },
	} {
		t.Run(name, func(t *testing.T) {
			m := testManifest()
			mutate(m)
			if _, _, err := ArtifactPath(m, "pixels", 1<<20); err == nil {
				t.Fatal("untrusted artifact accepted")
			}
		})
	}
}
func TestArtifactChecksContent(t *testing.T) {
	for name, typ := range map[string]string{"wrong type": "text/html", "wrong digest": "image/png", "bad size": "image/png"} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", typ)
				w.Write(testImage)
			}))
			defer s.Close()
			m := testManifest()
			if name == "wrong digest" {
				m.Artifacts[0].Sha256 = strings.Repeat("3", 64)
			}
			if name == "bad size" {
				m.Artifacts[0].SizeBytes--
			}
			c := Client{BaseURL: s.URL, HTTP: s.Client()}
			if _, err := c.Artifact(context.Background(), m, "pixels", 1<<20); err == nil {
				t.Fatal("unverified content")
			}
		})
	}
}
