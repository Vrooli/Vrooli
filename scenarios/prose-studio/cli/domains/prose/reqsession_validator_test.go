package prose

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
)

type reqsessionValidateClient struct {
	connectv1.ProseStudioServiceClient
	gotRoot string
}

func (c *reqsessionValidateClient) ValidateDeclarations(_ context.Context, req *connect.Request[v1.ValidateDeclarationsRequest]) (*connect.Response[v1.ValidateDeclarationsResponse], error) {
	c.gotRoot = req.Msg.GetRoot()
	return connect.NewResponse(&v1.ValidateDeclarationsResponse{Declarations: []*v1.Declaration{{
		Key: "consumer-a/style", Status: "unregistered", Error: "declaration file no longer exists",
	}}}), nil
}

func TestValidateDeclarationsCLIVerb(t *testing.T) {
	t.Run("exposes declaration validation as a governed CLI verb without the test harness [REQ:PS-P0-027]", func(t *testing.T) {
		client := &reqsessionValidateClient{}
		h := &handlers{client: client}
		ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "request-json"}}},
			Flags:  map[string]string{"request-json": `{"root":"/synthetic/consumer-root"}`},
		})
		response, err := h.validateCall(ctx)
		require.NoError(t, err)
		require.Equal(t, "/synthetic/consumer-root", client.gotRoot)
		require.Len(t, response.GetDeclarations(), 1)
		require.Equal(t, "consumer-a/style", response.GetDeclarations()[0].GetKey())

		manifestRaw, err := os.ReadFile(filepath.Join("..", "..", "..", "cli", "manifest.json"))
		require.NoError(t, err)
		var manifest struct {
			Groups []struct {
				Name     string `json:"name"`
				Commands []struct {
					Name    string `json:"name"`
					Binding struct {
						Kind   string `json:"kind"`
						Method string `json:"method"`
					} `json:"binding"`
					Governance struct {
						Effect      string   `json:"effect"`
						RunEligible bool     `json:"run_eligible"`
						Permissions []string `json:"permissions"`
					} `json:"governance"`
					Architecture struct {
						Primitive string `json:"primitive"`
					} `json:"architecture"`
				} `json:"commands"`
			} `json:"groups"`
		}
		require.NoError(t, json.Unmarshal(manifestRaw, &manifest))
		found := false
		for _, group := range manifest.Groups {
			if group.Name != "prose" {
				continue
			}
			for _, command := range group.Commands {
				if command.Name != "declarations-validate" {
					continue
				}
				found = true
				require.Equal(t, "connect-rpc", command.Binding.Kind)
				require.Equal(t, "ValidateDeclarations", command.Binding.Method)
				require.Equal(t, "read", command.Governance.Effect)
				require.True(t, command.Governance.RunEligible)
				require.NotEmpty(t, command.Governance.Permissions)
				require.Equal(t, "proto_list", command.Architecture.Primitive)
			}
		}
		require.True(t, found, "declarations-validate must remain a declared CLI verb")
	})
}
