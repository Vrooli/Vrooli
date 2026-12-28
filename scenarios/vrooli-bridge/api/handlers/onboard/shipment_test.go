package onboard_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"

	onboardhandler "vrooli-bridge/handlers/onboard"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/onboard"
)

func TestGetOnboardingReturnsStoredShipment(t *testing.T) {
	ctx := auth.WithIdentity(t.Context(), auth.Identity{OwnerID: "owner-1"})
	db := newOnboardSchemaDB(t)
	repo := onboard.NewSQLiteRepository(db, schedule.System())
	base, digest := strings.Repeat("cd", 20), strings.Repeat("01", 32)
	op, err := repo.Create(ctx, onboard.Op{Host: "build", SourceMode: onboard.SourceModeWorkingTree, TargetRevision: base + "+dirty", BaseRevision: base})
	require.NoError(t, err)
	op.WorkingTreeDigest = digest
	_, err = repo.Update(ctx, op)
	require.NoError(t, err)

	svc := onboard.NewService(repo, nil, nil, nil, schedule.System())
	handler := onboardhandler.NewConnectHandler(onboardhandler.Deps{Service: svc})
	response, err := handler.GetOnboarding(ctx, connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: op.ID}))
	require.NoError(t, err)
	got := response.Msg.GetOp()
	require.Equal(t, onboardv1.SourceMode_SOURCE_MODE_WORKING_TREE, got.GetSourceMode())
	require.Equal(t, base+"+dirty", got.GetTargetRevision())
	require.Equal(t, base, got.GetBaseRevision())
	require.Equal(t, digest, got.GetWorkingTreeDigest())
}
