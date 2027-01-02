package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog/catalog_v1connect"
	"google.golang.org/protobuf/types/known/structpb"

	"image-tools/handlers/catalog"
	"image-tools/internal/capability"
)

// The RPC uses the same managed files, guard, job recording and pixel code as
// a multipart command. The assertion reads the result bytes back from storage.
func TestAgentRunsPixelTool(t *testing.T) {
	routes, store, rec := newTestServer(t)
	catalog.Module(store, nil).Mount(routes)
	ctx := context.Background()
	key := "input/swatch.png"
	if err := store.Put(ctx, key, bytes.NewReader(pngBytes(t, 90, 60)), "image/png"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(routes)
	defer server.Close()
	client := catalogconnect.NewToolServiceClient(server.Client(), server.URL)
	settings, _ := structpb.NewStruct(map[string]any{"width": 30, "height": 20, "fit": "stretch"})
	in := &catalogv1.RunToolRequest{Operation: "resize", Inputs: map[string]string{"image": key}, Settings: settings}
	result, err := client.RunTool(ctx, connect.NewRequest(in))
	if err != nil {
		t.Fatal(err)
	}
	out := result.Msg.GetResult().GetResult()
	if out.GetWidth() != 30 || out.GetHeight() != 20 || out.GetRef() == "" || len(rec.jobs) != 1 || rec.jobs[0].Operation != "resize" {
		t.Fatalf("result %v, jobs %v", out, rec.jobs)
	}
	f, _, err := store.Get(ctx, out.Ref)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, _, err := image.Decode(f)
	if err != nil || im.Bounds().Size() != image.Pt(30, 20) {
		t.Fatalf("wrong result bytes for %v: %v", out, err)
	}
	for _, tc := range []struct {
		op, port, key string
		code          connect.Code
	}{
		{"age_estimate", "image", key, connect.CodeNotFound},
		{"unknown", "image", key, connect.CodeNotFound},
		{"resize", "extra", key, connect.CodeInvalidArgument},
		{"resize", "image", "../escape", connect.CodeInvalidArgument},
		{"resize", "image", "input/video-abcd", connect.CodeInvalidArgument},
		{"resize", "image", "quarantine/result.png", connect.CodeInvalidArgument},
		{"resize", "image", "missing.png", connect.CodeInvalidArgument},
	} {
		bad := &catalogv1.RunToolRequest{Operation: tc.op, Inputs: map[string]string{tc.port: tc.key}, Settings: settings}
		if _, err := client.RunTool(ctx, connect.NewRequest(bad)); connect.CodeOf(err) != tc.code {
			t.Errorf("%+v returned %v", tc, err)
		}
	}
	for _, values := range []map[string]any{{"brightness": 42}, {"width": "bad"}, {"height": -2}} {
		in.Settings, _ = structpb.NewStruct(values)
		if _, err := client.RunTool(ctx, connect.NewRequest(in)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("invalid %v returned %v", values, err)
		}
	}
	if len(rec.jobs) != 1 {
		t.Fatal("rejected tool executed")
	}
	get, err := server.Client().Get(server.URL + "/api/v1/tools")
	if err != nil {
		t.Fatal(err)
	}
	defer get.Body.Close()
	var cards capability.Catalog
	if err := json.NewDecoder(get.Body).Decode(&cards); err != nil || get.StatusCode != http.StatusOK || len(cards.Tools) != len(capability.All()) {
		t.Fatalf("discovery: %v, %d cards", err, len(cards.Tools))
	}
}
