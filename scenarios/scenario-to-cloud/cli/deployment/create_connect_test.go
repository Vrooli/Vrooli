package deployment

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"
	identityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/identity"
	"google.golang.org/protobuf/proto"

	"scenario-to-cloud/cli/internal/transport"
)

func TestCreateFromJSONUsesTypedOwnerConnectService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != deploymentsv1connect.DeploymentsServiceCreateDeploymentProcedure || r.Method != http.MethodPost {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		requestRaw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var request deploymentsv1.CreateDeploymentRequest
		if err := proto.Unmarshal(requestRaw, &request); err != nil {
			t.Fatal(err)
		}
		if request.GetName() != "QEMU qualification" || request.GetManifestJson() != `{"scenario":{"id":"lpbs"}}` {
			t.Fatalf("typed create request = %+v", &request)
		}
		encoded, err := proto.Marshal(&deploymentsv1.CreateDeploymentResponse{SchemaVersion: "1", Ref: &identityv1.DeploymentRef{Id: "dep-1"}, Created: true})
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(encoded)
	}))
	defer server.Close()

	client := NewClient(transport.ForBaseURL(server.URL))
	response, err := client.CreateFromJSON(context.Background(), &deploymentsv1.CreateDeploymentRequest{
		Name: "QEMU qualification", ManifestJson: `{"scenario":{"id":"lpbs"}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.GetCreated() || response.GetRef().GetId() != "dep-1" {
		t.Fatalf("typed create response = %+v", response)
	}
}
