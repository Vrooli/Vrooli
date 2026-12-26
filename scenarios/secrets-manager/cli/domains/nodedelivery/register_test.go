package nodedelivery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	grantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
)

func TestNodeDeliveryCommandContract(t *testing.T) {
	group := Register(nil)
	if group.Name != "node-delivery" || len(group.Subcommands) != 4 {
		t.Fatalf("command group %+v", group)
	}
	for i, name := range []string{"create", "list", "revoke", "rotate"} {
		cmd := group.Subcommands[i]
		if cmd.Name != name {
			t.Fatalf("operation %d = %s", i, cmd.Name)
		}
		if name == "list" {
			continue
		}
		var args []string
		if name == "revoke" {
			args = []string{"--id", "synthetic"}
		}
		if err := cmd.Run(args); err == nil || !strings.Contains(err.Error(), "node-delivery "+name) {
			t.Errorf("%s validation = %v", name, err)
		}
	}
}

type deliveryService struct {
	grantconnect.UnimplementedCredentialGrantServiceHandler
	t *testing.T
}

func (d deliveryService) ListGrants(_ context.Context, req *connect.Request[grantv1.ListGrantsRequest]) (*connect.Response[grantv1.ListGrantsResponse], error) {
	if req.Header().Get("Authorization") != "Bearer synthetic-session" || req.Msg.GetNodeId() != "node-a" {
		d.t.Error("missing owner authorization or node filter")
	}
	return connect.NewResponse(&grantv1.ListGrantsResponse{Grants: []*grantv1.CredentialGrant{{Id: "delivery", NodeId: "node-a", LogicalId: "vrooli/example", Field: "api-key", Generation: 2, AckedGeneration: 1}}}), nil
}

func TestNodeDeliveryUsesBridgeOwnerProtocol(t *testing.T) {
	path, handler := grantconnect.NewCredentialGrantServiceHandler(deliveryService{t: t})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	httpClient := server.Client()
	httpClient.Transport = authorizationTransport{base: httpClient.Transport, scheme: "Bearer", token: "synthetic-session"}
	c := bridgeClient{client: grantconnect.NewCredentialGrantServiceClient(httpClient, server.URL)}
	rows, err := c.List(context.Background(), "node-a")
	if err != nil || len(rows) != 1 || rows[0].GetLogicalId() != "vrooli/example" || rows[0].GetField() != "api-key" || rows[0].GetAckedGeneration() != 1 {
		t.Fatalf("delivery metadata %v, %v", rows, err)
	}
}
