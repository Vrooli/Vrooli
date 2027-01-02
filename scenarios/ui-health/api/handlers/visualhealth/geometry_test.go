package visualhealth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
	domain "ui-health/internal/visualhealth"
)

func TestGeometryScopeRoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(rpc.NewVisualHealthServiceHandler(NewConnectHandler(domain.DefaultAnalyzer())))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := rpc.NewVisualHealthServiceClient(server.Client(), server.URL)
	req := &pb.AnalyzeArtifactsRequest{GeometryOnly: true, Steps: []*pb.VisualStepArtifact{{
		StepId: "reader", ScreenshotPng: []byte("invalid"),
		LayoutJson: `{"viewport":{"width":1200,"height":820},"elements":[
   {"surfaceRoot":true,"width":1200,"height":820},
   {"tag":"iframe","width":752,"height":150,"inspectorFrameHeight":679}
  ]}`,
	}}}
	resp, err := client.AnalyzeArtifacts(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Msg.GeometryOnly || len(resp.Msg.Findings) != 1 || resp.Msg.Findings[0].Code != "visual_inspector_frame_underfill" || resp.Msg.Findings[0].StepId != "reader" {
		t.Fatalf("unexpected geometry response %v", resp.Msg)
	}
}
