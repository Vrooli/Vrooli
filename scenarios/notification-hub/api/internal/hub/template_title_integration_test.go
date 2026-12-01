package hub_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	hub "notification-hub/internal/hub"
	"notification-hub/internal/testutil/hubtest"
)

func TestTemplateTitlesPersistAndBackfillOpenGenericTitles(t *testing.T) {
	service, db := testService(t)
	ctx := context.Background()
	spec := hub.AskSpec{Recipient: "alice", Source: "alice", Kind: "status", Question: "Portfolio update", SensitivityLabel: "private", IdempotencyKey: "title-test", TemplateName: "daily-briefing", TemplateData: map[string]any{"meta": map[string]any{"title": "Portfolio status for 2026-11-16"}}}
	created, err := service.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	require.Equal(t, "Daily briefing · Mon 16 Nov", created.Ask.Title)
	_, err = db.ExecContext(ctx, `UPDATE notifications SET title='Status update' WHERE id=?`, created.Ask.NotificationID)
	require.NoError(t, err)
	// A new service performs the same backfill as startup on existing storage.
	restarted := hubtest.New(t, db, nil, nil)
	got, err := restarted.GetAsk(ctx, created.Ask.ID)
	require.NoError(t, err)
	require.Equal(t, "Daily briefing · Mon 16 Nov", got.Title)
	_, err = db.ExecContext(ctx, `UPDATE notifications SET title='Owner title' WHERE id=?`, created.Ask.NotificationID)
	require.NoError(t, err)
	restarted = hubtest.New(t, db, nil, nil)
	got, err = restarted.GetAsk(ctx, created.Ask.ID)
	require.NoError(t, err)
	require.Equal(t, "Owner title", got.Title)
}

func TestKeyedTemplateRevisionStoresNewDataAndRecordsHistory(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	spec := hub.AskSpec{
		Recipient: "alice", Source: "steward", Kind: "status", Question: "Portfolio update",
		SensitivityLabel: "private", IdempotencyKey: "first-template-update", SubjectKey: "portfolio-update",
		TemplateName: "daily-briefing", TemplateData: map[string]any{"summary": "Two queued tasks"},
	}
	created, err := service.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	spec.IdempotencyKey = "second-template-update"
	spec.TemplateData = map[string]any{"summary": "Three queued tasks"}
	updated, err := service.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	require.Equal(t, hub.AskUpdated, updated.Outcome)
	require.Equal(t, created.Ask.ID, updated.Ask.ID)
	require.Equal(t, "Three queued tasks", updated.Ask.TemplateData["summary"])
	revisions, err := service.ListAskRevisions(ctx, created.Ask.ID)
	require.NoError(t, err)
	require.Len(t, revisions, 1)
	require.Equal(t, []string{"explainer"}, revisions[0].PresentationChanges)
	spec.IdempotencyKey = "repeat-template-update"
	repeated, err := service.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	require.Equal(t, hub.AskReasserted, repeated.Outcome)

	partial := hub.AskSpec{
		Recipient: spec.Recipient, Source: spec.Source, Kind: spec.Kind, SubjectKey: spec.SubjectKey,
		SensitivityLabel: "private", IdempotencyKey: "cover-only-update",
		BigPicture: "The next review is tomorrow.", Keep: hub.AskKeep{Question: true, Options: true},
	}
	revised, err := service.AskDecision(ctx, partial, "")
	require.NoError(t, err)
	require.Equal(t, hub.AskUpdated, revised.Outcome)
	require.Equal(t, created.Ask.ID, revised.Ask.ID)
	require.Equal(t, spec.TemplateName, revised.Ask.TemplateName)
	require.Equal(t, spec.TemplateData, revised.Ask.TemplateData)
	revisions, err = service.ListAskRevisions(ctx, created.Ask.ID)
	require.NoError(t, err)
	require.Len(t, revisions, 2)
	require.Empty(t, revisions[0].PresentationChanges)
}
