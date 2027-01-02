package settings

import (
	"testing"

	m "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestDefaults(t *testing.T) {
	clitest.RPC(t, Register, "list", api.ModelsServiceListDefaultsProcedure, &m.ListDefaultsRequest{}, &m.ListDefaultsResponse{Defaults: []*m.OpDefault{{Operation: "caption", Source: "seed"}, {Operation: "crop", ModelId: "core"}}}, "caption", "(none)", "crop", "core")
	clitest.RPC(t, Register, "set-default caption sky", api.ModelsServiceSetDefaultModelProcedure, &m.SetDefaultModelRequest{Operation: "caption", ModelId: "sky"}, &m.SetDefaultModelResponse{Operation: "caption", ModelId: "sky"}, "Pinned sky")
	clitest.RPC(t, Register, "clear-default caption", api.ModelsServiceSetDefaultModelProcedure, &m.SetDefaultModelRequest{Operation: "caption"}, &m.SetDefaultModelResponse{Operation: "caption"}, "Cleared", "caption")
}
