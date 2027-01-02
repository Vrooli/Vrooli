package deployments

import (
	"errors"
	"fmt"

	"deployment-manager/cli/cmdutil"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/deployments/deploymentsv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

type Commands struct {
	api           *cliutil.APIClient
	connectClient deploymentsconnect.DeploymentsServiceClient
}

func New(api *cliutil.APIClient) *Commands {
	return &Commands{api: api}
}

// NewWithConnectClient binds deployment operations to the generated service.
// New remains available for focused compatibility fixtures and commands that
// do not yet have a typed contract.
func NewWithConnectClient(api *cliutil.APIClient, client deploymentsconnect.DeploymentsServiceClient) *Commands {
	return &Commands{api: api, connectClient: client}
}

func printConnectValue(format string, response *connect.Response[structpb.Value]) error {
	if response == nil || response.Msg == nil {
		return errors.New("typed deployment response was empty")
	}
	body, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(response.Msg)
	if err != nil {
		return fmt.Errorf("encode deployment response: %w", err)
	}
	cmdutil.PrintByFormat(format, body)
	return nil
}

type BuildResult struct {
	Platform   string `json:"platform"`
	OutputPath string `json:"output_path"`
	Success    bool   `json:"success"`
	Error      string `json:"error,omitempty"`
}

// BuildAllResult mirrors the API response for all platforms.
type BuildAllResult struct {
	ServiceID    string        `json:"service_id"`
	Results      []BuildResult `json:"results"`
	AllSucceeded bool          `json:"all_succeeded"`
}
