package review

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"

	"personal-planner/internal/review"
)

func TestReminderSettingsShowSenderStateOnlyToTheLinkedOwner(t *testing.T) {
	ctx := t.Context()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, database.SchemaProviderFunc(review.Schema)))
	db := database.NewFromPrimary(primary)
	setup := review.DeliverySetupRequired
	checks := 0
	sources := review.Sources{
		Setup: func() review.DeliverySetup { checks++; return setup },
		Apps:  func() []review.App { return []review.App{{ID: "nutrition-planner", Name: "Nutrition Planner"}} },
	}
	handler := &connectHandler{deps: Deps{Reminders: NewReminders(db, schedule.NewFake(time.Now()), sources)}}
	owner := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "fixture@invalid"}
	get := func(p identity.Principal) *reviewv1.ReminderSettingsView {
		t.Helper()
		got, err := handler.GetReminderSettings(identity.WithPrincipal(ctx, p), connect.NewRequest(&reviewv1.GetReminderSettingsRequest{}))
		require.NoError(t, err)
		return got.Msg.View
	}

	unlinked := get(owner)
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_NOT_LINKED, unlinked.Delivery.State)
	require.Zero(t, checks, "an unbound user may not probe sender setup")
	require.Len(t, unlinked.Categories, len(review.Categories))
	require.Equal(t, "calendar-events", unlinked.Categories[0].Key)
	require.Equal(t, reviewv1.ReminderTiming_REMINDER_TIMING_LEAD, unlinked.Categories[0].Timing)
	require.NotEmpty(t, unlinked.Categories[0].LeadChoices)
	require.Equal(t, []*reviewv1.ReminderApp{{AppId: "nutrition-planner", DisplayName: "Nutrition Planner", On: true}}, unlinked.Apps)

	phone := unlinked.Settings
	for _, choice := range phone.Choices {
		if choice.Category == review.CategoryCalendarEvents {
			choice.Phone = true
		}
	}
	_, err := handler.SetReminderSettings(identity.WithPrincipal(ctx, owner), connect.NewRequest(&reviewv1.SetReminderSettingsRequest{Settings: phone}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "phone delivery needs a linked owner")

	owner.CanonicalSubject = "fixture-linked-owner"
	phone.MutedAppIds = []string{"nutrition-planner"}
	require.EqualValues(t, 1, unlinked.Revision, "revisions start at 1")
	save := &reviewv1.SetReminderSettingsRequest{Settings: phone, ExpectedRevision: unlinked.Revision}
	saved, err := handler.SetReminderSettings(identity.WithPrincipal(ctx, owner), connect.NewRequest(save))
	require.NoError(t, err)
	view := saved.Msg.View
	require.EqualValues(t, 2, view.Revision)
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_SENDER_NOT_AUTHORIZED, view.Delivery.State, "no fake green while the grant is missing")
	require.True(t, view.Delivery.PhoneAllowed)
	require.False(t, view.Apps[0].On)
	var recipient string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT recipient FROM reminder_delivery_settings`).Scan(&recipient))
	require.Equal(t, "fixture-linked-owner", recipient)

	setup = review.DeliveryReady
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_READY, get(owner).Delivery.State)
	setup = review.DeliveryAuthorityUnavailable
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_AUTHORITY_UNAVAILABLE, get(owner).Delivery.State)

	_, err = handler.SetReminderSettings(identity.WithPrincipal(ctx, owner), connect.NewRequest(save))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "a stale revision is refused")

	offline := &connectHandler{deps: Deps{Reminders: NewReminders(db, schedule.NewFake(time.Now()), review.Sources{})}}
	got, err := offline.GetReminderSettings(identity.WithPrincipal(ctx, owner), connect.NewRequest(&reviewv1.GetReminderSettingsRequest{}))
	require.NoError(t, err)
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_NOT_CONFIGURED, got.Msg.View.Delivery.State, "no sender link, no delivery")
}
