package brands

import (
	"context"
	"io"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	brandsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
	brandsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands/brands_v1connect"
)

type recordingClient struct {
	brandsconnect.BrandsServiceClient
	request *brandsv1.CreateBrandRequest
}

func (c *recordingClient) CreateBrand(_ context.Context, req *connect.Request[brandsv1.CreateBrandRequest]) (*connect.Response[brandsv1.CreateBrandResponse], error) {
	c.request = req.Msg
	return connect.NewResponse(&brandsv1.CreateBrandResponse{Brand: &brandsv1.Brand{Id: "example"}}), nil
}

func TestCreateSendsVoiceAndTypography(t *testing.T) {
	core := &cliapp.ScenarioApp{}
	group, err := Register(core, readBrandsManifest(t))
	require.NoError(t, err)
	for _, cmd := range group.Subcommands {
		if cmd.Name != "create" {
			continue
		}
		ctx, err := cliapptest.NewTestRunContextFromArgs(cmd.Args, []string{"--name", "Example", "--voice-style", "Plain", "--voice-keywords", "Sea, Sky", "--heading-font", "Inter"}, core, io.Discard, io.Discard)
		require.NoError(t, err)
		client := &recordingClient{}
		h := &handlers{client: client}
		require.NoError(t, h.create(ctx))
		require.Equal(t, "Plain", client.request.GetVoice().GetStyle())
		require.Equal(t, []string{"Sea", "Sky"}, client.request.GetVoice().GetKeywords())
		require.Equal(t, "Inter", client.request.GetTypography().GetHeadingFont())
		return
	}
	t.Fatal("brands create is absent")
}
