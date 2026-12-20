package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browsercapture"
	uxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/uxcapture"
	visualv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	visualconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
)

func TestCaptureUXBundleRequestsAndVerifiesStrictTokenArtifact(t *testing.T) {
	const id = "81dbd4b4-53ba-4e54-98a4-f98790da56da"
	diagnostic := []byte(`{"schema":"bas-strict-token-diagnostic/v1","token_count":9,"sentinel_element_count":4,"non_sentinel_color_count":2}`)
	sum := sha256.Sum256(diagnostic)
	manifest := map[string]any{
		"schema_version": "ux-capture.v1", "id": id,
		"viewport": map[string]int{"width": 1280, "height": 800}, "theme": "light",
		"source": map[string]string{"kind": "scenario", "scenario": "git-control-tower", "route": "/"},
		"lenses": map[string]any{
			"L0": map[string]string{"status": "absent", "reason": "fixture"}, "L1": map[string]string{"status": "absent", "reason": "fixture"},
			"L2": map[string]string{"status": "absent", "reason": "fixture"}, "L3": map[string]string{"status": "absent", "reason": "fixture"},
			"L4": map[string]string{"status": "absent", "reason": "fixture"}, "L5": map[string]string{"status": "absent", "reason": "fixture"}, "L6": map[string]string{"status": "absent", "reason": "fixture"},
		}, "privacy": map[string]string{"redaction_status": "complete"},
		"artifacts": []any{map[string]any{"kind": "strict-token-diagnostic", "path": "diagnostics/strict-tokens.json", "size_bytes": len(diagnostic), "sha256": hex.EncodeToString(sum[:])}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.URL.Path != "/api/v1/browser/ux-capture/bundles/"+id+"/artifacts/diagnostics/strict-tokens.json" {
				t.Errorf("artifact path = %q", r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(diagnostic)
			return
		}
		if r.URL.Path != "/api/v1/browser/ux-capture/scenario" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request["strict_tokens"] != true {
			t.Errorf("strict_tokens request = %v", request["strict_tokens"])
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"manifest": manifest})
	}))
	defer server.Close()
	reader := &handlers{browser: browsercapture.Client{HTTP: server.Client(), BaseURL: server.URL}}
	bundle, files, err := reader.captureUXBundle(context.Background(), "git-control-tower", "/", "light", "desktop", true)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Id != id || string(files["strict-token-diagnostic"]) != string(diagnostic) {
		t.Fatalf("bundle = %#v, artifact=%s", bundle, files["strict-token-diagnostic"])
	}
}

func TestEX9LayoutPreservesOutlineActionsStyleAndViewport(t *testing.T) {
	manifest := &uxv1.Bundle{Viewport: &uxv1.Viewport{Width: 1280, Height: 720}}
	outline := []byte(`{"nodes":[{"kind":"action","tag":"button","role":"button","name":"Save","text":"Save","selector":"#save","rect":{"x":5,"y":7,"width":80,"height":30},"disabled":true,"actionType":"click"}]}`)
	style := []byte(`{"clusters":[{"category":"color","property":"foreground","value":"rgb(1, 2, 3)"}]}`)
	layout := ex9Layout(manifest, outline, style)
	for _, expected := range []string{`"width":1280`, `"height":720`, `"selector":"#save"`, `"text":"Save"`, `"interactive":true`, `foreground:rgb(1, 2, 3)`} {
		if !strings.Contains(layout, expected) {
			t.Fatalf("layout missing %s: %s", expected, layout)
		}
	}
}

type captureAnalysis struct {
	visualconnect.VisualHealthServiceClient
	request *visualv1.AnalyzeArtifactsRequest
}

func (a *captureAnalysis) AnalyzeArtifacts(_ context.Context, req *connect.Request[visualv1.AnalyzeArtifactsRequest]) (*connect.Response[visualv1.AnalyzeArtifactsResponse], error) {
	a.request = req.Msg
	return connect.NewResponse(&visualv1.AnalyzeArtifactsResponse{}), nil
}

func TestAnalysisUsesCapturedViewportAndScenario(t *testing.T) {
	client := new(captureAnalysis)
	manifest := &uxv1.Bundle{Id: "capture", Viewport: &uxv1.Viewport{Width: 820, Height: 1180}}
	_, err := analyzeUXBundle(t.Context(), client, "notes", "/", "tablet", "dark", manifest, map[string][]byte{"pixels": []byte("viewport"), "full-page-pixels": []byte("other")})
	if err != nil {
		t.Fatal(err)
	}
	if client.request.GetScenario() != "notes" || client.request.GetRunId() != "capture" || len(client.request.GetSteps()) != 1 {
		t.Fatalf("analysis identity = %+v", client.request)
	}
	step := client.request.GetSteps()[0]
	if step.GetViewport().GetWidth() != 820 || step.GetViewport().GetHeight() != 1180 || string(step.GetScreenshotPng()) != "viewport" {
		t.Fatalf("mismatched viewport evidence %+v", step)
	}
}
