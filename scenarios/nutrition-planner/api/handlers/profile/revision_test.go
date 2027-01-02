package profile

import (
	"database/sql"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/workspace"
)

func TestReviewedProfileSavesRejectAConcurrentSafetyEdit(t *testing.T) {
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
	h := NewConnectHandler(profile.NewService(profile.NewSQLiteRepository(db, clock)), workspaces, nil, nil)
	first, err := h.ApplyProfile(ctx, connect.NewRequest(&v1.ApplyProfileRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(0), Preset: "vegan", Allergies: []string{"peanut"},
	}))
	require.NoError(t, err)
	require.EqualValues(t, 1, first.Msg.Profile.Revision)

	start := make(chan struct{})
	outcomes := make(chan error, 2)
	for _, allergen := range []string{"soy", "sesame"} {
		go func() {
			<-start
			_, err := h.ApplyProfile(ctx, connect.NewRequest(&v1.ApplyProfileRequest{
				WorkspaceId: home.ID, ExpectedRevision: &first.Msg.Profile.Revision, Preset: "vegan", Allergies: []string{"peanut", allergen},
			}))
			outcomes <- err
		}()
	}
	close(start)
	firstErr, secondErr := <-outcomes, <-outcomes
	if firstErr != nil {
		firstErr, secondErr = secondErr, firstErr
	}
	require.NoError(t, firstErr)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(secondErr))

	saved, err := h.GetProfile(ctx, connect.NewRequest(&v1.GetProfileRequest{WorkspaceId: home.ID}))
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Msg.Profile.Revision)
	require.Len(t, saved.Msg.Profile.Allergies, 2)
	require.Contains(t, saved.Msg.Profile.Allergies, "peanut")
	require.Equal(t, first.Msg.Profile.ActiveRules, saved.Msg.Profile.ActiveRules)

	_, err = h.ApplyProfile(ctx, connect.NewRequest(&v1.ApplyProfileRequest{
		WorkspaceId: home.ID, ExpectedRevision: proto.Int64(0),
	}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
}
