package profile

import (
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile/profile_v1connect"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/workspace"
)

func TestTemporaryPrioritiesMountedProfileRoundTrip(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), profile.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	router := mux.NewRouter()
	ModuleWithServices(profile.NewService(profile.NewSQLiteRepository(db, clock)), workspaces, nil, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := profile_v1connect.NewProfileServiceClient(server.Client(), server.URL)

	_, err = client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{WorkspaceId: home.ID}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	priorities := &v1.TemporaryPriorities{FromDate: "2026-11-30", SlotName: "dinner", CostWeight: .55, EffortWeight: .7, VarietyWeight: .35, TimeZone: "America/Los_Angeles"}
	created, err := client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(0), TemporaryPriorities: priorities,
	}))
	require.NoError(t, err)
	require.EqualValues(t, 1, created.Msg.Profile.Revision)
	require.Equal(t, .34, created.Msg.Profile.CostWeight)
	require.True(t, proto.Equal(priorities, created.Msg.Profile.TemporaryPriorities))

	baseline, err := client.ApplyProfile(ctx, connect.NewRequest(&v1.ApplyProfileRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(1), Preset: "vegan", Allergies: []string{"peanut"},
		Cookware: []string{"pan"}, CostWeight: .2, EffortWeight: .6, VarietyWeight: .9,
	}))
	require.NoError(t, err)
	require.True(t, proto.Equal(priorities, baseline.Msg.Profile.TemporaryPriorities))
	_, err = client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(1),
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	_, err = client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(2), TemporaryPriorities: &v1.TemporaryPriorities{
			FromDate: "2026-11-30", TimeZone: "Local", CostWeight: 1,
		},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	rangePriorities := &v1.TemporaryPriorities{FromDate: "2026-11-30", ThroughDate: "2026-12-05", EffortWeight: 1}
	replaced, err := client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(2), TemporaryPriorities: rangePriorities,
	}))
	require.NoError(t, err)
	want := proto.CloneOf(baseline.Msg.Profile)
	want.Revision = 3
	want.TemporaryPriorities = rangePriorities
	require.True(t, proto.Equal(want, replaced.Msg.Profile))
	loaded, err := client.GetProfile(ctx, connect.NewRequest(&v1.GetProfileRequest{WorkspaceId: home.ID}))
	require.NoError(t, err)
	require.True(t, proto.Equal(want, loaded.Msg.Profile))

	cleared, err := client.SetTemporaryPriorities(ctx, connect.NewRequest(&v1.SetTemporaryPrioritiesRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(3),
	}))
	require.NoError(t, err)
	want.Revision = 4
	want.TemporaryPriorities = nil
	require.True(t, proto.Equal(want, cleared.Msg.Profile))
	loaded, err = client.GetProfile(ctx, connect.NewRequest(&v1.GetProfileRequest{WorkspaceId: home.ID}))
	require.NoError(t, err)
	require.True(t, proto.Equal(want, loaded.Msg.Profile))
}
