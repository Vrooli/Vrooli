package hub_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"notification-hub/internal/hub"
)

type consentReader struct {
	mu       sync.Mutex
	statuses map[string]hub.NativeConsentStatus
	calls    []string
	fail     bool
}

func (r *consentReader) ReadConsent(_ context.Context, id string) (hub.NativeConsentStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, id)
	if r.fail {
		return hub.NativeConsentStatus{}, errors.New("offline")
	}
	return r.statuses[id], nil
}

func TestNativeConsent_GivenRecipientEvidence_WhenSourceIsRead_ThenOnlyCurrentPendingOrUnknownRemain(t *testing.T) {
	ctx := context.Background()
	s, db := testService(t)
	reader := &consentReader{statuses: map[string]hub.NativeConsentStatus{}}
	s.SetNativeConsentReader(reader)
	ids := map[string]string{}
	for _, state := range []string{"pending", "approved", "revoked", "superseded", "expired", "approving", "future-state"} {
		id := uuid.NewString()
		ids[state] = id
		_, err := s.Send(ctx, hub.SendInput{RequestedBy: "alice", Title: state, Body: "Permission scope", SensitivityLabel: "private", IdempotencyKey: id, DedupeKey: id, SourceScenario: "agent-manager", Category: "authorization-requested", ContextURL: "https://agent-manager.example.test/api/v1/authorizations/" + id + "/approve"})
		require.NoError(t, err)
		reader.statuses[id] = hub.NativeConsentStatus{AuthorizationID: id, State: state, ReviewExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}
	}
	for _, owner := range []string{"bob", ""} {
		page, err := s.ListNativeConsents(ctx, owner, "", "", 25)
		if owner == "" {
			require.ErrorIs(t, err, hub.ErrNotFound)
		} else {
			require.NoError(t, err)
			require.Empty(t, page.Consents)
		}
	}
	require.Empty(t, reader.calls)
	page, err := s.ListNativeConsents(ctx, "alice", "", "", 25)
	require.NoError(t, err)
	require.Len(t, page.Consents, 3)
	for _, c := range page.Consents {
		if c.AuthorizationID == ids["pending"] {
			require.Equal(t, "pending", c.State)
			require.NotEmpty(t, c.ObservedAt)
		} else {
			require.Equal(t, "unavailable", c.State)
			require.Empty(t, c.ObservedAt)
		}
	}
	var asks, answers int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM asks").Scan(&asks))
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM answers").Scan(&answers))
	require.Zero(t, asks)
	require.Zero(t, answers)
	reader.fail = true
	page, err = s.ListNativeConsents(ctx, "alice", "pending", "", 25)
	require.NoError(t, err)
	require.Len(t, page.Consents, 1)
	require.Equal(t, "unavailable", page.Consents[0].State)
}

func TestNativeConsent_GivenOlderOrMalformedEvidence_WhenPaging_ThenNoHiddenCapOrUnsafeFetch(t *testing.T) {
	ctx := context.Background()
	s, _ := testService(t)
	reader := &consentReader{statuses: map[string]hub.NativeConsentStatus{}}
	s.SetNativeConsentReader(reader)
	for i := 0; i < 4; i++ {
		id := uuid.NewString()
		source, url := "agent-manager", "https://agent-manager.example.test/api/v1/authorizations/"+id+"/approve"
		if i == 1 {
			source = "other"
		}
		if i == 2 {
			url = "javascript:alert(1)"
		}
		_, err := s.Send(ctx, hub.SendInput{RequestedBy: "alice", Title: fmt.Sprint(i), Body: "native", SensitivityLabel: "private", IdempotencyKey: id, DedupeKey: id, SourceScenario: source, Category: "authorization-requested", ContextURL: url})
		require.NoError(t, err)
		reader.statuses[id] = hub.NativeConsentStatus{AuthorizationID: id, State: "pending", ReviewExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}
	}
	cursor := ""
	count := 0
	for {
		page, err := s.ListNativeConsents(ctx, "alice", "", cursor, 1)
		require.NoError(t, err)
		for _, c := range page.Consents {
			count++
			if c.State == "unavailable" {
				require.Empty(t, c.ReviewURL)
			}
		}
		if page.NextCursor == "" {
			break
		}
		_, err = s.ListNativeConsents(ctx, "bob", "", page.NextCursor, 1)
		require.ErrorIs(t, err, hub.ErrInvalidArgument)
		cursor = page.NextCursor
	}
	require.Equal(t, 3, count)
	require.Len(t, reader.calls, 2)
}

// A request Agent Manager raised as its decision ask (including one raised
// again after an older notice) is answered there, so the notice is not listed
// as a second thing waiting.
func TestNativeConsent_GivenTheRequestHasItsDecisionAsk_ThenItsNoticeIsNotListed(t *testing.T) {
	ctx := context.Background()
	s, _ := testService(t)
	asked, notice := uuid.NewString(), uuid.NewString()
	for _, id := range []string{asked, notice} {
		_, err := s.Send(ctx, hub.SendInput{RequestedBy: "alice", Title: "Permission", Body: "Permission scope", SensitivityLabel: "private", IdempotencyKey: id, DedupeKey: id, SourceScenario: "agent-manager", Category: "authorization-requested", ContextURL: "https://agent-manager.example.test/api/v1/authorizations/" + id + "/approve"})
		require.NoError(t, err)
	}
	_, err := s.AskDecision(ctx, hub.AskSpec{
		Recipient: "alice", Source: "agent-manager", SourceEventType: "agent_manager.authorization_consent.decision_requested.v1",
		Question: "Allow it?", Options: []hub.AskOption{{Key: "approve", Label: "Allow"}, {Key: "decline", Label: "Don't"}},
		Deadline: time.Now().Add(time.Hour), DeadlineSpecified: true, SensitivityLabel: "private", IdempotencyKey: "consent-" + asked,
		SubjectKey: "consent:" + asked, Correlation: map[string]string{"authorization_id": asked},
	}, "")
	require.NoError(t, err)
	page, err := s.ListNativeConsents(ctx, "alice", "", "", 25)
	require.NoError(t, err)
	require.Len(t, page.Consents, 1)
	require.Equal(t, notice, page.Consents[0].AuthorizationID)
}

func TestNativeConsentPresentationRevisionKeepsOriginalRequest(t *testing.T) {
	ctx := context.Background()
	s, _ := testService(t)
	id := uuid.NewString()
	spec := hub.AskSpec{
		Recipient: "alice", Source: "agent-manager", SourceEventType: "agent_manager.authorization_consent.decision_requested.v1",
		SubjectKey: "consent:" + id, Correlation: map[string]string{"authorization_id": id},
		ContextURL: "https://agent-manager.example.test/api/v1/authorizations/" + id + "/approve",
		Body:       "One bounded permission request.", SensitivityLabel: "private",
		Question: "Allow it?", Options: []hub.AskOption{{Key: "approve", Label: "Allow"}, {Key: "decline", Label: "Don't"}},
		Deadline: time.Now().UTC().Truncate(time.Second).Add(time.Hour), DeadlineSpecified: true, IdempotencyKey: "original",
	}
	first, err := s.AskDecision(ctx, spec, "")
	require.NoError(t, err)

	changed := spec
	changed.IdempotencyKey = "changed-deadline"
	changed.Deadline = changed.Deadline.Add(time.Hour)
	_, err = s.AskDecision(ctx, changed, "")
	require.ErrorIs(t, err, hub.ErrAskIdentityConflict)

	spec.Question = "Review this request?"
	spec.IdempotencyKey = "revised"
	revised, err := s.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	require.Equal(t, hub.AskUpdated, revised.Outcome)
	require.Equal(t, first.Ask.ID, revised.Ask.ID)
	require.Equal(t, first.Ask.Deadline, revised.Ask.Deadline)

	_, err = s.DismissAsk(ctx, first.Ask.ID, "alice", "closed")
	require.NoError(t, err)
	spec.IdempotencyKey = "after-dismissal"
	spec.Question = "Review updated wording?"
	suppressed, err := s.AskDecision(ctx, spec, "")
	require.NoError(t, err)
	require.Equal(t, hub.AskSuppressed, suppressed.Outcome)
	require.Equal(t, first.Ask.ID, suppressed.Ask.ID)
	require.Equal(t, hub.AskDismissed, suppressed.Ask.State)
}

func TestNativeConsentReconciliationUsesVerifiedSourceState(t *testing.T) {
	ctx := context.Background()
	s, _ := testService(t)
	reader := &consentReader{statuses: map[string]hub.NativeConsentStatus{}}
	s.SetNativeConsentReader(reader)
	for _, tc := range []struct{ state, want string }{
		{"expired", hub.AskWithdrawn},
		{"session_ended", hub.AskWithdrawn},
		{"pending", hub.AskPending},
		{"unavailable", hub.AskPending},
	} {
		t.Run(tc.state, func(t *testing.T) {
			id := uuid.NewString()
			spec := hub.AskSpec{
				Recipient: "alice", Source: "agent-manager", SourceEventType: "agent_manager.authorization_consent.decision_requested.v1",
				SubjectKey: "consent:" + id, Correlation: map[string]string{"authorization_id": id},
				ContextURL: "https://agent-manager.example.test/api/v1/authorizations/" + id + "/approve",
				Body:       "One bounded permission request.", SensitivityLabel: "private",
				Question: "Allow it?", Options: []hub.AskOption{{Key: "approve", Label: "Allow"}, {Key: "decline", Label: "Dismiss"}},
				Deadline: time.Now().Add(time.Hour), DeadlineSpecified: true, IdempotencyKey: id,
			}
			raised, err := s.AskDecision(ctx, spec, "")
			require.NoError(t, err)
			reader.mu.Lock()
			if tc.state != "unavailable" {
				reader.statuses[id] = hub.NativeConsentStatus{AuthorizationID: id, State: tc.state}
			}
			reader.mu.Unlock()
			require.NoError(t, s.ReconcileNativeConsentAsks(ctx))
			current, err := s.GetAsk(ctx, raised.Ask.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, current.State)
			if tc.state == "expired" {
				require.Contains(t, current.Reason, "expired in Agent Manager")
				require.Empty(t, current.Answer)
			}
		})
	}
}
