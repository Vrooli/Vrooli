package studio

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	capture "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
)

type fixturePeer struct{ calls []*capture.CaptureRequest }

func (f *fixturePeer) Capture(ctx context.Context, req *connect.Request[capture.CaptureRequest]) (*connect.Response[capture.CaptureResponse], error) {
	f.calls = append(f.calls, req.Msg)
	if len(f.calls) == 1 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("private detail"))
	}
	return connect.NewResponse(&capture.CaptureResponse{ExecutionId: req.Msg.Label, Artifacts: []*capture.CaptureArtifact{{Type: capture.CaptureType_CAPTURE_TYPE_SCREENSHOT, Reference: "screenshot:1", Path: "/private/location"}}}), nil
}

func TestPreviewEvidenceRecoversAndUsesThisProcess(t *testing.T) {
	t.Log("[REQ:WS-P0-004] [REQ:WS-P2-002]")
	t.Setenv("API_PORT", "18010")
	preview, err := previewURL("version-1", "a b.html")
	if err != nil || preview != "http://127.0.0.1:18010/preview/version-1/a%20b.html" {
		t.Fatal(preview, err)
	}
	f := new(fixturePeer)
	c := &CaptureService{evidence: f}
	for _, want := range []bool{false, true} {
		results := map[string]any{"adapters": map[string]any{"existing": true}}
		c.enrichEvidence(context.Background(), "version-1", preview, results)
		data, err := json.Marshal(results)
		if err != nil || strings.Contains(string(data), "private") || !strings.Contains(string(data), "existing") || c.evidenceStatus()["available"] != want {
			t.Fatalf("unexpected report: %s %v", data, err)
		}
		if want && !strings.Contains(string(data), "screenshot:1") {
			t.Fatal("missing owner reference")
		}
	}
	if len(f.calls) != 3 || f.calls[1].GetDimensions().GetWidth() != 1440 || f.calls[2].GetDimensions().GetWidth() != 390 {
		t.Fatal("expected retry and both viewports")
	}
	for _, call := range f.calls {
		if call.Url != preview || call.GetOutDir() != "" || len(call.Captures) != 5 {
			t.Fatal("evidence was not scoped to exact preview")
		}
	}
	t.Setenv("API_PORT", "0/other")
	if _, err := previewURL("v", "index.html"); err == nil {
		t.Fatal("accepted invalid port")
	}
}
