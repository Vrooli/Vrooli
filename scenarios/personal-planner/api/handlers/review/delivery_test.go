package review

import (
	"connectrpc.com/connect"
	"encoding/json"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"

	"personal-planner/internal/review"
)

func TestDeliveryPreferencesRequireVerifiedCanonicalOwner(t *testing.T) {
	ctx := t.Context()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, database.SchemaProviderFunc(review.Schema)))
	db := database.NewFromPrimary(primary)
	router := mux.NewRouter()
	setup := review.DeliverySetupRequired
	checks := 0
	mountDeliveryPreferences(router, NewDelivery(db, func() review.DeliverySetup {
		checks++
		return setup
	}))
	owner := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "fixture@invalid"}
	request := func(method, body string, principal identity.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, deliveryPreferencesPath, strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(ctx, principal))
		req.Header.Set("X-Vrooli-Identity-Subject", "untrusted-header@invalid")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	const optIn = `{"kinds":["fixed"],"review_minute":1080,"transition_minutes":15}`
	got := request(http.MethodPut, optIn, owner)
	require.Equal(t, http.StatusConflict, got.Code, got.Body.String())
	require.Zero(t, checks, "an unbound user may not probe sender setup")
	owner.CanonicalSubject = "fixture-linked-owner"
	got = request(http.MethodPut, optIn, owner)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	var status review.DeliveryStatus
	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &status))
	require.True(t, status.Available)
	require.Equal(t, "setup_required", status.Status)
	require.Equal(t, []string{"fixed"}, status.Kinds)
	var recipient string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT recipient FROM reminder_delivery_settings`).Scan(&recipient))
	require.Equal(t, "fixture-linked-owner", recipient)

	setup = review.DeliveryReady
	got = request(http.MethodGet, "", owner)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &status))
	require.Equal(t, "waiting", status.Status)

	setup = review.DeliveryAuthorityUnavailable
	got = request(http.MethodPut, `{"kinds":[],"review_minute":1080,"transition_minutes":15}`, owner)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &status))
	require.Equal(t, "authority_unavailable", status.Status)
	require.Empty(t, status.Kinds, "an owner can opt out while delivery is unavailable")
	require.Equal(t, 1, status.WeeklyReviewWeekday, "an older body keeps the stored weekly review time")
	require.Equal(t, 540, status.WeeklyReviewMinute)

	// The weekly review nudge time saves at its revision over Connect.
	ownerCtx := identity.WithPrincipal(ctx, owner)
	handler := &connectHandler{deps: Deps{Delivery: NewDelivery(db, func() review.DeliverySetup { return review.DeliveryReady })}}
	current, err := handler.GetReminderDelivery(ownerCtx, connect.NewRequest(&reviewv1.GetReminderDeliveryRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, 2, current.Msg.Delivery.Revision)
	settings := &reviewv1.ReminderDeliverySettings{Kinds: []string{"weekly_review"}, ReviewMinute: 1080, TransitionMinutes: 15, WeeklyReviewWeekday: 7, WeeklyReviewMinute: 1170}
	saved, err := handler.SetReminderDelivery(ownerCtx, connect.NewRequest(&reviewv1.SetReminderDeliveryRequest{Settings: settings, ExpectedRevision: 2}))
	require.NoError(t, err)
	require.EqualValues(t, 3, saved.Msg.Delivery.Revision)
	require.EqualValues(t, 7, saved.Msg.Delivery.Settings.WeeklyReviewWeekday)
	require.EqualValues(t, 1170, saved.Msg.Delivery.Settings.WeeklyReviewMinute)
	_, err = handler.SetReminderDelivery(ownerCtx, connect.NewRequest(&reviewv1.SetReminderDeliveryRequest{Settings: settings, ExpectedRevision: 2}))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	settings.WeeklyReviewWeekday = 0
	_, err = handler.SetReminderDelivery(ownerCtx, connect.NewRequest(&reviewv1.SetReminderDeliveryRequest{Settings: settings, ExpectedRevision: 3}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	got = request(http.MethodPut, `{"kinds":[],"expected_revision":1}`, owner)
	require.Equal(t, http.StatusConflict, got.Code, "a stale REST save is refused")
}
