package visualhealth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth/visualhealth_v1connect"
	"ui-health/internal/evidence"
	domain "ui-health/internal/visualhealth"
)

// Allow two binary screenshots plus bounded identity and label metadata.
const comparisonBytes = 2*evidence.MaxScreenshotBytes + (64 << 10)

// WithOwnerComparison limits the private listener to one in-memory comparison.
// Keep observation storage, other endpoints and test routing off that listener.
func WithOwnerComparison(public http.Handler) http.Handler {
	h := NewConnectHandler(domain.DefaultAnalyzer())
	compare := connect.NewUnaryHandler(rpc.VisualHealthServiceCompareArtifactsProcedure, h.comparePair, connect.WithReadMaxBytes(comparisonBytes))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case localhttp.IsPersonalBrowser(r.Context()):
			w.WriteHeader(http.StatusForbidden)
		case !localhttp.IsOwner(r.Context()):
			public.ServeHTTP(w, r)
		case r.Method != http.MethodPost || r.URL.Path != rpc.VisualHealthServiceCompareArtifactsProcedure || r.URL.RawQuery != "":
			w.WriteHeader(http.StatusNotFound)
		default:
			compare.ServeHTTP(w, r)
		}
	})
}

func (h *connectHandler) comparePair(ctx context.Context, req *connect.Request[pb.CompareArtifactsRequest]) (*connect.Response[pb.CompareArtifactsResponse], error) {
	base, current := req.Msg.GetBase(), req.Msg.GetCurrent()
	if len(base) != 1 || len(current) != 1 || strings.TrimSpace(base[0].GetPage()) == "" || base[0].GetPage() != current[0].GetPage() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("one matching pair of named pages is required"))
	}
	var width, height int
	for _, item := range []*pb.CompareArtifact{base[0], current[0]} {
		cfg, format, err := evidence.InspectScreenshot(item.GetScreenshotPng())
		if item.GetScreenshotRef() != nil || err != nil || (format != "png" && format != "jpeg") {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("each screenshot must be an inline PNG or JPEG within the capture limits"))
		}
		if width != 0 && (cfg.Width != width || cfg.Height != height) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("screenshots must have matching dimensions"))
		}
		width, height = cfg.Width, cfg.Height
	}
	return h.CompareArtifacts(ctx, req)
}
