package supplement

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"
)

type intakeWorkspaceService struct{ err error }

func (s intakeWorkspaceService) Create(context.Context, workspace.CreateInput) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (s intakeWorkspaceService) List(context.Context, string) ([]workspace.Workspace, error) {
	return nil, nil
}
func (s intakeWorkspaceService) Get(_ context.Context, id, owner string) (workspace.Workspace, error) {
	if s.err != nil {
		return workspace.Workspace{}, s.err
	}
	return workspace.Workspace{ID: id, OwnerSubject: owner}, nil
}

func openIntakeHandlerDB(t *testing.T, schema bool) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "intake.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	if schema {
		_, err = db.Exec(internal.Schema())
		require.NoError(t, err)
	}
	return db
}

func TestListIntakesScopesAndMapsStoredHistoryToProto(t *testing.T) {
	ctx := t.Context()
	db := openIntakeHandlerDB(t, true)
	homeRecorded := time.Date(2026, 11, 30, 12, 13, 14, 123456789, time.FixedZone("west", -5*60*60))
	_, err := db.ExecContext(ctx, `INSERT INTO supplement_intakes VALUES
		(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?), (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"home", "b12", "2026-11-30", "catalog:b12:2", "0.500", "tablet", "schedule", 3, "08:30", "", homeRecorded.Format(time.RFC3339Nano),
		"other", "iron", "2026-11-30", "catalog:iron:1", "1", "capsule", "", 0, "", "", homeRecorded.Format(time.RFC3339Nano))
	require.NoError(t, err)
	h := &connectHandler{ws: intakeWorkspaceService{}, intakes: intakeRepositoryPointer(db)}

	got, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "home"}))
	require.NoError(t, err)
	require.Len(t, got.Msg.Intakes, 1)
	want := &v1.Intake{Id: "b12", Date: "2026-11-30", ProductRevisionId: "catalog:b12:2", Quantity: "0.5", Unit: "tablet",
		ScheduleId: "schedule", ScheduleRevision: 3, ScheduledLocalTime: "08:30", RecordedAt: homeRecorded.UTC().Format(time.RFC3339Nano)}
	require.True(t, proto.Equal(want, got.Msg.Intakes[0]))
	other, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "other"}))
	require.NoError(t, err)
	require.Len(t, other.Msg.Intakes, 1)
	require.Equal(t, "iron", other.Msg.Intakes[0].Id)
}

func intakeRepositoryPointer(db *sql.DB) *internal.IntakeRepository {
	repo := internal.NewIntakeRepository(db)
	return &repo
}

func TestListIntakesReportsScopeAndStorageFailures(t *testing.T) {
	ctx := t.Context()
	t.Run("required workspace", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, intakes: intakeRepositoryPointer(openIntakeHandlerDB(t, true))}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("missing workspace", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{err: workspace.ErrNotFound{ID: "missing"}}, intakes: intakeRepositoryPointer(openIntakeHandlerDB(t, true))}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "missing"}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})
	t.Run("forbidden workspace", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{err: workspace.ErrForbidden{ID: "private"}}, intakes: intakeRepositoryPointer(openIntakeHandlerDB(t, true))}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "private"}))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})
	t.Run("workspace lookup failure", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{err: errors.New("workspace backend down")}, intakes: intakeRepositoryPointer(openIntakeHandlerDB(t, true))}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "home"}))
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})
	t.Run("storage unavailable", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "home"}))
		require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	})
	t.Run("query failure", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, intakes: intakeRepositoryPointer(openIntakeHandlerDB(t, false))}
		_, err := h.ListIntakes(ctx, connect.NewRequest(&v1.ListIntakesRequest{WorkspaceId: "home"}))
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})
}

func TestRecordIntakeMapsRequestAndClassifiesOutcomes(t *testing.T) {
	ctx := t.Context()
	base := &v1.RecordIntakeRequest{WorkspaceId: "home", Id: "entry", Date: "2026-11-30", ProductRevisionId: "catalog:b12:2",
		Quantity: "1.250", Unit: "tablet", ScheduleId: "schedule", ScheduleRevision: 4, ScheduledLocalTime: "08:30", CorrectionOf: "prior"}
	t.Run("success returns saved proto", func(t *testing.T) {
		at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.FixedZone("east", 2*60*60))
		var received internal.Intake
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(_ context.Context, item internal.Intake) (internal.Intake, error) {
			received = item
			item.RecordedAt = at
			return item, nil
		}}
		got, err := h.RecordIntake(ctx, connect.NewRequest(proto.CloneOf(base)))
		require.NoError(t, err)
		require.Equal(t, "home", received.WorkspaceID)
		require.Equal(t, "1.25", received.Quantity.String())
		require.Equal(t, base.Id, received.ID)
		require.Equal(t, base.Date, received.Date)
		require.Equal(t, base.ProductRevisionId, received.ProductRevisionID)
		require.Equal(t, base.Unit, received.Unit)
		require.Equal(t, base.ScheduleId, received.ScheduleID)
		require.Equal(t, base.ScheduleRevision, received.ScheduleRevision)
		require.Equal(t, base.ScheduledLocalTime, received.ScheduledLocalTime)
		require.Equal(t, base.CorrectionOf, received.CorrectionOf)
		want := &v1.Intake{Id: base.Id, Date: base.Date, ProductRevisionId: base.ProductRevisionId, Quantity: "1.25", Unit: base.Unit,
			ScheduleId: base.ScheduleId, ScheduleRevision: base.ScheduleRevision, ScheduledLocalTime: base.ScheduledLocalTime,
			CorrectionOf: base.CorrectionOf, RecordedAt: at.UTC().Format(time.RFC3339Nano)}
		require.True(t, proto.Equal(want, got.Msg.Intake))
	})
	t.Run("workspace validation precedes storage", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
			t.Fatal("storage called for missing workspace")
			return internal.Intake{}, nil
		}}
		_, err := h.RecordIntake(ctx, connect.NewRequest(&v1.RecordIntakeRequest{}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("storage unavailable", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}}
		_, err := h.RecordIntake(ctx, connect.NewRequest(proto.CloneOf(base)))
		require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	})
	t.Run("invalid quantity", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
			t.Fatal("storage called for invalid decimal")
			return internal.Intake{}, nil
		}}
		bad := proto.CloneOf(base)
		bad.Quantity = "many"
		_, err := h.RecordIntake(ctx, connect.NewRequest(bad))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("domain validation", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
			return internal.Intake{}, internal.ErrInvalid{Field: "date", Reason: "invalid"}
		}}
		_, err := h.RecordIntake(ctx, connect.NewRequest(proto.CloneOf(base)))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("conflicting correction", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
			return internal.Intake{}, internal.ErrIntakeConflict
		}}
		_, err := h.RecordIntake(ctx, connect.NewRequest(proto.CloneOf(base)))
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	})
	t.Run("storage failure", func(t *testing.T) {
		h := &connectHandler{ws: intakeWorkspaceService{}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
			return internal.Intake{}, errors.New("disk unavailable")
		}}
		_, err := h.RecordIntake(ctx, connect.NewRequest(proto.CloneOf(base)))
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})
}

func TestRecordIntakeMapsWorkspaceFailures(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name  string
		cause error
		code  connect.Code
	}{
		{name: "missing", cause: workspace.ErrNotFound{ID: "missing"}, code: connect.CodeNotFound},
		{name: "forbidden", cause: workspace.ErrForbidden{ID: "private"}, code: connect.CodePermissionDenied},
		{name: "lookup failure", cause: errors.New("workspace backend down"), code: connect.CodeInternal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &connectHandler{ws: intakeWorkspaceService{err: tc.cause}, recordIntake: func(context.Context, internal.Intake) (internal.Intake, error) {
				t.Fatal("storage called after workspace lookup failure")
				return internal.Intake{}, nil
			}}
			_, err := h.RecordIntake(ctx, connect.NewRequest(&v1.RecordIntakeRequest{WorkspaceId: "home"}))
			require.Equal(t, tc.code, connect.CodeOf(err))
		})
	}
}

func TestIntakeProtoUsesUTCAndKeepsOptionalOccurrenceFields(t *testing.T) {
	item := internal.Intake{ID: "entry", Date: "2026-11-30", ProductRevisionID: "catalog:b12:1", Quantity: decimalx.KnownInt(2), Unit: "tablet",
		RecordedAt: time.Date(2026, 11, 30, 8, 0, 0, 0, time.FixedZone("west", -5*60*60))}
	want := &v1.Intake{Id: "entry", Date: "2026-11-30", ProductRevisionId: "catalog:b12:1", Quantity: "2", Unit: "tablet", RecordedAt: "2026-11-30T13:00:00Z"}
	require.True(t, proto.Equal(want, intakeToProto(item)))
}
