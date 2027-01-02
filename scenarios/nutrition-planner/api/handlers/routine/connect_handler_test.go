package routine_test

import (
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/routine"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/routine/routine_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/handlers/routine"
	"nutrition-planner/internal/workspace"
)

func TestRoutineTemplateChangesThroughMountedConnect(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "routines.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), routine.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	demo, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Demo", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	legacy, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Legacy", OwnerSubject: "previous-owner"})
	require.NoError(t, err)

	router := mux.NewRouter()
	routine.Module(database.NewFromPrimary(db), clock, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := routine_v1connect.NewRoutineServiceClient(server.Client(), server.URL)

	create := &v1.CreateTemplateRequest{
		WorkspaceId: home.ID, SlotName: "breakfast", Quantity: "1.25", Weekdays: []int32{1, 3, 5},
		StartDate: "2026-11-30", EndDate: "2026-12-02", Mode: "flexible", Active: true,
	}
	badQuantity := proto.CloneOf(create)
	badQuantity.Quantity = "one"
	_, err = client.CreateTemplate(ctx, connect.NewRequest(badQuantity))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	created, err := client.CreateTemplate(ctx, connect.NewRequest(create))
	require.NoError(t, err)
	template := created.Msg.Template
	require.NotEmpty(t, template.Id)
	require.EqualValues(t, 1, template.Revision)
	require.Equal(t, create.Weekdays, template.Weekdays)
	require.Equal(t, create.Quantity, template.Quantity)

	for _, scope := range []struct {
		workspaceID string
		code        connect.Code
	}{
		{"", connect.CodeInvalidArgument},
		{"missing-workspace", connect.CodeNotFound},
		{legacy.ID, connect.CodePermissionDenied},
	} {
		_, err := client.ListTemplates(ctx, connect.NewRequest(&v1.ListTemplatesRequest{WorkspaceId: scope.workspaceID}))
		require.Equal(t, scope.code, connect.CodeOf(err))
	}
	listed, err := client.ListTemplates(ctx, connect.NewRequest(&v1.ListTemplatesRequest{WorkspaceId: home.ID}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.Templates, 1)
	require.True(t, proto.Equal(template, listed.Msg.Templates[0]))
	demoList, err := client.ListTemplates(ctx, connect.NewRequest(&v1.ListTemplatesRequest{WorkspaceId: demo.ID}))
	require.NoError(t, err)
	require.Empty(t, demoList.Msg.Templates)

	window := &v1.GenerateOccurrencesRequest{WorkspaceId: home.ID, FromDate: "2026-11-30", ToDate: "2026-12-06"}
	generated, err := client.GenerateOccurrences(ctx, connect.NewRequest(window))
	require.NoError(t, err)
	require.Len(t, generated.Msg.Occurrences, 2)
	for index, date := range []string{"2026-11-30", "2026-12-02"} {
		occurrence := generated.Msg.Occurrences[index]
		require.Equal(t, date, occurrence.Date)
		require.Equal(t, template.Id, occurrence.TemplateId)
		require.Equal(t, template.Revision, occurrence.TemplateRevision)
		require.Equal(t, template.SlotName, occurrence.SlotName)
		require.Equal(t, template.Quantity, occurrence.Quantity)
		require.Equal(t, template.Mode, occurrence.Mode)
	}
	oversized := proto.CloneOf(window)
	oversized.ToDate = "2026-12-07"
	_, err = client.GenerateOccurrences(ctx, connect.NewRequest(oversized))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	stop := &v1.UpdateTemplateRequest{
		WorkspaceId: home.ID, Id: template.Id, ExpectedRevision: template.Revision,
		SlotName: template.SlotName, Quantity: template.Quantity, Weekdays: template.Weekdays,
		StartDate: template.StartDate, EndDate: template.EndDate, Mode: template.Mode, Active: false,
	}
	updated, err := client.UpdateTemplate(ctx, connect.NewRequest(stop))
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Msg.Template.Revision)
	require.False(t, updated.Msg.Template.Active)

	stale := proto.CloneOf(stop)
	stale.Active = true
	_, err = client.UpdateTemplate(ctx, connect.NewRequest(stale))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	generated, err = client.GenerateOccurrences(ctx, connect.NewRequest(window))
	require.NoError(t, err)
	require.Empty(t, generated.Msg.Occurrences)
}
