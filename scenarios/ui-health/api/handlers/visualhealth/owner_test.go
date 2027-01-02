package visualhealth

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
)

func TestOwnerComparison(t *testing.T) {
	for _, key := range []string{"GRID_SIZE", "PIXEL_DELTA", "CHANGED_TOLERANCE"} {
		t.Setenv("UI_HEALTH_VISUAL_"+key, "")
	}
	namespace := "ui-compare-" + rand.Text()
	listener, err := localhttp.Listen(namespace)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	public := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	server := &http.Server{Handler: WithOwnerComparison(public)}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		server.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	client := func(transport http.RoundTripper) rpc.VisualHealthServiceClient {
		c := &http.Client{Transport: transport, Timeout: 5 * time.Second}
		t.Cleanup(c.CloseIdleConnections)
		return rpc.NewVisualHealthServiceClient(c, localhttp.BaseURL)
	}
	owner := client(localhttp.NewTransport(namespace, false))
	browser := client(localhttp.NewScenarioBrowserTransport(namespace))
	img := image.NewGray(image.Rect(0, 0, 32, 32))
	encode := func(jpg bool) []byte {
		var buf bytes.Buffer
		var err error
		if jpg {
			err = jpeg.Encode(&buf, img, nil)
		} else {
			err = png.Encode(&buf, img)
		}
		if err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	pair := func(current []byte) *connect.Request[pb.CompareArtifactsRequest] {
		artifact := func(data []byte) *pb.CompareArtifact {
			return &pb.CompareArtifact{Page: "preview", ScreenshotPng: data}
		}
		return connect.NewRequest(&pb.CompareArtifactsRequest{Base: []*pb.CompareArtifact{artifact(encode(false))}, Current: []*pb.CompareArtifact{artifact(current)}})
	}
	req := pair(encode(true))
	check := func(want string, fraction float64) {
		res, err := owner.CompareArtifacts(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		d := res.Msg.Deltas
		if len(d) != 1 || d[0].Page != "preview" || d[0].Status != want || d[0].ChangedFraction != fraction {
			t.Fatalf("comparison: %v", d)
		}
	}
	check("identical", 0)
	img.Pix[0] = 255
	req.Msg.Current[0].ScreenshotPng = encode(false)
	check("identical", 0) // One cell is below the default one-percent tolerance.
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	req.Msg.Current[0].ScreenshotPng = encode(true)
	check("changed", 1)
	if _, err := browser.CompareArtifacts(t.Context(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("personal role: %v", err)
	}
	if _, err := owner.ListRules(t.Context(), connect.NewRequest(&pb.ListRulesRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("unrelated private procedure: %v", err)
	}
	img = image.NewGray(image.Rect(0, 0, 31, 32))
	req.Msg.Current[0].ScreenshotPng = encode(false)
	if _, err := owner.CompareArtifacts(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("different dimensions: %v", err)
	}
	req.Msg.Base = append(req.Msg.Base, req.Msg.Base[0])
	if _, err := owner.CompareArtifacts(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("multiple baselines: %v", err)
	}
	forged := httptest.NewRequest(http.MethodPost, rpc.VisualHealthServiceCompareArtifactsProcedure, nil)
	forged.Header.Set("X-Vrooli-Local-HTTP-Role", "owner")
	w := httptest.NewRecorder()
	WithOwnerComparison(public).ServeHTTP(w, forged)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("public route bypassed: %d", w.Code)
	}
}
