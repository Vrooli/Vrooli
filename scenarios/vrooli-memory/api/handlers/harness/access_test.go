package harness

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	harnessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/harness"
)

func TestHarnessAccessDefaultsOpenAndTeamModeRequiresOwner(t *testing.T) {
	handler := ownerOnly(func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
		return connect.NewResponse(&harnessv1.GetImportStatusResponse{}), nil
	})
	t.Setenv("VROOLI_MEMORY_TEAM_ACCESS", "")
	_, err := handler(context.Background(), connect.NewRequest(&harnessv1.GetImportStatusRequest{}))
	require.NoError(t, err)
	t.Setenv("VROOLI_MEMORY_TEAM_ACCESS", "true")
	_, err = handler(context.Background(), connect.NewRequest(&harnessv1.GetImportStatusRequest{}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
