package deployments

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/deployments/deploymentsv1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

type fakeDeploymentsClient struct {
	deployRequest *structpb.Value
}

func (f *fakeDeploymentsClient) DeployDesktop(_ context.Context, request *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	f.deployRequest = request.Msg
	return connect.NewResponse(mustDeploymentValue(map[string]interface{}{"status": "started"})), nil
}

func mustDeploymentValue(value map[string]interface{}) *structpb.Value {
	result, err := structpb.NewValue(value)
	if err != nil {
		panic(err)
	}
	return result
}

var _ deploymentsconnect.DeploymentsServiceClient = (*fakeDeploymentsClient)(nil)

func testAPIClient(base string) *cliutil.APIClient {
	return cliutil.NewAPIClient(
		cliutil.NewHTTPClient(cliutil.HTTPClientOptions{BaseOptions: cliutil.APIBaseOptions{DefaultBase: base}}),
		func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: base} },
		func() string { return "" },
	)
}

func TestDesktopStoreRequestThroughConnect(t *testing.T) {
	fake := &fakeDeploymentsClient{}
	cmd := NewWithConnectClient(nil, fake)
	if err := cmd.DeployDesktop([]string{"profile-1", "--commit", "abc123", "--platforms", "win", "--distribution", "microsoft-store", "--dry-run", "--format", "json"}); err != nil {
		t.Fatal(err)
	}
	got := fake.deployRequest.GetStructValue().GetFields()
	if got["git_commit_hash"].GetStringValue() != "abc123" || got["distribution"].GetStringValue() != "microsoft-store" || got["platforms"].GetListValue().GetValues()[0].GetStringValue() != "win" {
		t.Fatalf("unexpected store request %v", got)
	}
}
