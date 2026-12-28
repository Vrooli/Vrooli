package deployments

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	ops "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations/operationsv1connect"
)

type operationReadOwner struct {
	operationsv1connect.UnimplementedOperationsServiceHandler
	standing *ops.OperationStanding
}

func (o operationReadOwner) GetOperation(_ context.Context, req *connect.Request[ops.GetOperationRequest]) (*connect.Response[ops.OperationStanding], error) {
	if req.Msg.GetOperationId() != o.standing.OperationId {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(o.standing), nil
}

func (o operationReadOwner) ListDeploymentOperations(_ context.Context, req *connect.Request[ops.ListDeploymentOperationsRequest]) (*connect.Response[ops.ListDeploymentOperationsResponse], error) {
	if req.Msg.GetDeploymentId() != "dep" {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(&ops.ListDeploymentOperationsResponse{DeploymentId: "dep", Operations: []*ops.OperationStanding{o.standing}}), nil
}

// Exercise the actual Connect serializer. Protobuf JSON encodes uint64 as
// decimal strings, even for the first worker to commit a step.
func TestReadCommittedOperationThroughOwnerContract(t *testing.T) {
	s := &ops.OperationStanding{OperationId: "op", DeploymentId: "dep", RequestKey: "key", State: "running", ActiveStep: "release.activate", Fence: math.MaxUint64,
		StepReceipts:   []*ops.StepReceipt{{Step: "release.stage", Outcome: "succeeded", Fence: 1}, {Step: managedDNSStep, Outcome: "succeeded", Source: "worker", Fence: math.MaxUint64}},
		UnknownEffects: []*ops.UnknownEffect{{Step: "release.activate", Fence: math.MaxUint64, Reason: "no reply"}}}
	_, handler := operationsv1connect.NewOperationsServiceHandler(operationReadOwner{standing: s})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := NewHTTPCloudHealthClientAt(srv.URL, nil)
	id, err := client.findCloudOperation(t.Context(), "dep", "key")
	if err != nil || id != "op" {
		t.Fatalf("owner lookup: id=%q err=%v", id, err)
	}
	got, err := client.cloudOperationStanding(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.OperationID != "op" || got.DeploymentID != "dep" || got.RequestKey != "key" || got.ActiveStep != "release.activate" || len(got.StepReceipts) != 2 || got.StepReceipts[0].Fence != 1 || got.StepReceipts[1].Fence != math.MaxUint64 || len(got.UnknownEffects) != 1 || got.UnknownEffects[0].Reason != "no reply" {
		t.Fatalf("lost standing fields: %+v", got)
	}
	dns := projectManagedDNSStanding(got)
	if dns.State != "succeeded" || dns.EvidenceSHA256 == "" {
		t.Fatalf("managed DNS: %+v", dns)
	}
}

func TestCloudOperationRejectsForeignOrMalformedRead(t *testing.T) {
	for _, body := range []string{
		`{"deploymentId":"foreign","operations":[]}`,
		`{"operations":[{"operationId":"op","requestKey":"key","deploymentId":"foreign"}]}`,
		`{"operations":[{"operationId":"a","requestKey":"key"},{"operationId":"b","requestKey":"key"}]}`,
		`{"operations":[{"operationId":"op","requestKey":"key","stepReceipts":[{"fence":"18446744073709551616"}]}]}`,
		`{"operations":[{"operationId":"op","requestKey":"key","request_key":"other"}]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		client := NewHTTPCloudHealthClientAt(server.URL, nil)
		id, err := client.findCloudOperation(t.Context(), "dep", "key")
		server.Close()
		if err == nil || id != "" {
			t.Errorf("trusted conflicting list %s id=%q err=%v", body, id, err)
		}
	}
}
