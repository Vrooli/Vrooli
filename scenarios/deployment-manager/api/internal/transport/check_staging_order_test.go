package transport

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

func TestTypedCheckStagingOrderUsesOnlySavedOperation(t *testing.T) {
	h := &Handler{authorize: func(context.Context) error { return nil }}
	var path string
	h.WithCheckStagingOrderHandler(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.RequestURI()
		_, _ = w.Write([]byte(`{"operation_id":"op","release_id":"rel","profile_id":"web-console/staging","status":"ambiguous","active_stage":"reservation-confirmed","cloud_compute_manager_instance_id":"cm-1"}`))
	})
	s := releasesService{h}
	if _, err := s.CheckStagingOrder(t.Context(), connect.NewRequest(&releasesv1.CheckStagingOrderRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument || path != "" {
		t.Fatal("missing operation ID accepted")
	}
	resp, err := s.CheckStagingOrder(t.Context(), connect.NewRequest(&releasesv1.CheckStagingOrderRequest{OperationId: "op"}))
	if err != nil {
		t.Fatal(err)
	}
	if path != "POST /api/v1/release-operations/op/check-staging-order" || resp.Msg.Operation.GetActiveStage() != "reservation-confirmed" || resp.Msg.Operation.GetCloudComputeManagerInstanceId() != "cm-1" {
		t.Fatalf("path=%s result=%v", path, resp.Msg)
	}
}
