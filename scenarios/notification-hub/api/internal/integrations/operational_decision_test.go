package integrations

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"

	"notification-hub/internal/hub"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"
)

func TestOperationalDecisionDryRunAndRevisionBindTheEvidence(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	service.SetAttachmentStore(hub.StaticBlobStore(blobstore.NewFilesystemBlobStore(t.TempDir())))
	raw, err := os.ReadFile("../../../skills/notification-hub/kit/samples/operational-decision.json")
	require.NoError(t, err)
	var data map[string]any
	require.NoError(t, json.Unmarshal(raw, &data))
	delete(data, "sampleNotice")
	rows := data["options"].([]any)
	options := []hub.AskOption{}
	for _, entry := range rows {
		row := entry.(map[string]any)
		options = append(options, hub.AskOption{Key: row["key"].(string), Label: row["label"].(string)})
	}
	makeSpec := func(eventID string) hub.AskSpec {
		body, err := json.Marshal(map[string]any{
			"question": data["question"], "recommended": data["recommended"], "recommendation_reason": data["recommendationReason"],
			"packet": "/research/work/OFFLINE-ARCHIVE/BRIEF.md", "subject_key": "research:offline-archive",
			"options": options, "template_name": "operational-decision", "template_data": data,
		})
		require.NoError(t, err)
		spec, err := DecisionAskSpec("owner", "research-desk", "research_desk.needs_you.decision_requested.v1", eventID, body, time.Now())
		require.NoError(t, err)
		return spec
	}
	spec := makeSpec("event-1")
	check, err := service.CheckAsk(ctx, spec, hub.CheckInput{})
	require.NoError(t, err)
	for _, warning := range check.Warnings {
		require.NotContains(t, []string{hub.WarnPageUnreadable, hub.WarnExplainerRestates, "explainer_missing"}, warning.Code)
	}
	var repeated map[string]any
	require.NoError(t, json.Unmarshal(raw, &repeated))
	repeated["evidence"] = map[string]any{
		"situation": repeated["question"],
		"facts":     []any{map[string]any{"label": "Option", "value": options[0].Label}},
	}
	repeated["ifNoAnswer"] = repeated["question"]
	for _, entry := range repeated["options"].([]any) {
		row := entry.(map[string]any)
		row["effect"] = row["label"]
	}
	restated := spec
	restated.TemplateData = repeated
	restated.ExplainerHTML, err = hub.RenderKitTemplate("operational-decision", repeated)
	require.NoError(t, err)
	check, err = service.CheckAsk(ctx, restated, hub.CheckInput{})
	require.NoError(t, err)
	require.Condition(t, func() bool {
		for _, warning := range check.Warnings {
			if warning.Code == hub.WarnExplainerRestates {
				return true
			}
		}
		return false
	}, "the dry run checks the delivered template's content instead of skipping the inline page")
	var asks int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.Zero(t, asks, "checking an inline template never creates an ask")
	mismatched := spec
	mismatched.Options = append([]hub.AskOption(nil), spec.Options...)
	mismatched.Options[0].Label = "Use an unverified copy"
	_, err = service.CheckAsk(ctx, mismatched, hub.CheckInput{})
	require.ErrorIs(t, err, hub.ErrInvalidArgument)
	_, _, err = service.AskWithSpec(ctx, mismatched)
	require.ErrorIs(t, err, hub.ErrInvalidArgument)

	first, _, err := service.AskWithSpec(ctx, spec)
	require.NoError(t, err)
	firstStored, err := service.GetAsk(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, data, firstStored.TemplateData)
	require.Equal(t, "use-snapshot", firstStored.Recommended)
	data["packetSha256"] = strings.Repeat("c", 64)
	data["evidence"].(map[string]any)["limit"] = "Live verification must be complete before publication."
	updated, _, err := service.AskWithSpec(ctx, makeSpec("event-2"))
	require.NoError(t, err)
	require.Equal(t, first.ID, updated.ID)
	readback, err := service.GetAsk(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, firstStored.RevisionCount+1, readback.RevisionCount)
	require.Equal(t, "event-2", readback.RequesterRef)
	require.Equal(t, data, readback.TemplateData)
	attachments, err := service.AskAttachments(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, attachments, 1)
	page, err := service.ReadAttachmentBlob(ctx, attachments[0].SHA256, 2<<20)
	require.NoError(t, err)
	require.Contains(t, string(page), strings.Repeat("c", 64))
	_, err = service.AnswerAsk(ctx, hub.AnswerInput{AskID: first.ID, Actor: "owner", Answer: "wait", ExpectedRevision: &firstStored.RevisionCount})
	require.ErrorIs(t, err, hub.ErrAskChanged)
	_, err = service.AnswerAsk(ctx, hub.AnswerInput{AskID: first.ID, Actor: "owner", Answer: "wait", ExpectedRevision: &readback.RevisionCount})
	require.NoError(t, err)
}
