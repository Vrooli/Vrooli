package channelmanager

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func publishingAccount(t *testing.T) *Service {
	t.Helper()
	s := fixture(t)
	require.NoError(t, s.CreateIdentity(Identity{ID: "brand", PlatformID: "x", Purpose: "brand", EnvironmentRef: "station", CredentialRef: "authority://brand", LaneGrants: []string{"launch"}, Status: "active", Attestations: map[string]bool{"region": true}}))
	return s
}

// [REQ:CHANMGR-P0-021] Match a provider receipt to the original report before
// promoting its source. An unrelated or contradictory result leaves no audit fact.
func TestProviderReconciliationRequiresMatchingPublication(t *testing.T) {
	s := publishingAccount(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r, err := s.ReleaseWithOptions("brand", "launch", "draft", "key", ReleaseOptions{DraftRevisionID: "v2"}, at)
	require.NoError(t, err)
	const link = "https://example.org/p/23"
	_, err = s.CompleteRelease(r.ActionID, "23", link, "failed", "comment declined", at)
	require.NoError(t, err)
	for _, mismatch := range []struct{ post, url, status, evidence string }{
		{"24", link, "failed", "comment declined"},
		{"23", "https://example.org/p/24", "failed", "comment declined"},
		{"23", link, "succeeded", ""},
		{"23", link, "failed", "other evidence"},
	} {
		_, err = s.RecordVerifiedReleaseOutcome(r.ActionID, mismatch.post, mismatch.url, mismatch.status, mismatch.evidence, at.Add(time.Minute))
		require.Error(t, err)
		require.Equal(t, "manual_owner_report", r.OutcomeSource)
		require.Empty(t, s.Timeline("brand", "", "release.provider_receipt_reconciled"))
	}
	for _, delay := range []time.Duration{time.Minute, 2 * time.Minute} {
		_, err = s.RecordVerifiedReleaseOutcome(r.ActionID, "23", link, "failed", "comment declined", at.Add(delay))
		require.NoError(t, err)
	}
	require.Equal(t, "verified_provider_receipt", r.OutcomeSource)
	require.Equal(t, "partial", r.Status)
	require.Len(t, s.Timeline("brand", "", "release.provider_receipt_reconciled"), 1)
	require.Len(t, s.Timeline("brand", "", "release.completed"), 1)
	_, err = s.RecordProviderReleaseState(r.ID, "provider_held", "ref", time.Time{}, at.Add(time.Hour))
	require.Error(t, err)
	require.Empty(t, r.ProviderStateHistory)
}

func TestDeliveryAcknowledgementSurvivesLateFailure(t *testing.T) {
	s := publishingAccount(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r, err := s.Release("brand", "launch", "draft", "key", at)
	require.NoError(t, err)
	require.Error(t, s.MarkReleaseDelivery(r.ID, true, ""))
	_, err = s.CompleteRelease(r.ActionID, "23", "https://example.org/p/23", "not_requested", "", at)
	require.NoError(t, err)
	require.NoError(t, s.MarkReleaseDelivery(r.ID, false, "timeout"))
	require.Equal(t, "pending", r.DeliveryStatus)
	require.Equal(t, "timeout", r.DeliveryError)
	require.NoError(t, s.MarkReleaseDelivery(r.ID, true, ""))
	require.NoError(t, s.MarkReleaseDelivery(r.ID, false, "late timeout"))
	require.NoError(t, s.MarkReleaseDelivery(r.ID, true, ""))
	require.Equal(t, "delivered", r.DeliveryStatus)
	require.Empty(t, r.DeliveryError)
	require.Len(t, s.Timeline("brand", "", "release.delivery_acknowledged"), 1)
	require.Len(t, s.Timeline("brand", "", "release.delivery_pending"), 1)
	require.Equal(t, "published", r.Status)
	require.Len(t, s.Actions, 1)
}

// [REQ:CHANMGR-P0-001] [REQ:CHANMGR-P0-013] Metadata edits cannot replace
// an identity, grant a different lane or restart work on a retired account.
func TestManagedAccountEditsPreservePolicyAndRetirement(t *testing.T) {
	s := publishingAccount(t)
	require.Error(t, s.UpdateIdentity("missing", Identity{}))
	require.Error(t, s.RetireIdentity("missing"))
	require.Equal(t, "unknown", s.Eligibility("missing", "launch"))
	before := *s.Identities["brand"]
	edit := Identity{ID: "other", PlatformID: "other", Handle: "@new", LaneGrants: []string{"admin"}, Status: "active", CredentialRef: "authority://other", Attestations: map[string]bool{"region": false}}
	require.NoError(t, s.UpdateIdentity("brand", edit))
	before.Handle = "@new"
	require.Equal(t, before, *s.Identities["brand"])
	require.Equal(t, "not_eligible", s.Eligibility("brand", "admin"))
	require.NoError(t, s.RetireIdentity("brand"))
	require.NoError(t, s.UpdateIdentity("brand", edit))
	require.Equal(t, "not_eligible", s.Eligibility("brand", "launch"))
	_, err := s.Enqueue("brand", "publish", time.Now(), 0, "")
	require.ErrorIs(t, err, ErrRetired)
	require.ErrorIs(t, s.StartProgram("brand", "x-warm"), ErrRetired)
	require.Empty(t, s.Due("brand"))
	require.Len(t, s.Timeline("brand", "", "identity.retired"), 1)
}

// [REQ:CHANMGR-P0-011] A late transient failure must never revive a
// quarantined account or its cancelled work.
func TestQuarantineStopsProgramAndQueuedRetries(t *testing.T) {
	s := publishingAccount(t)
	platform := s.Platforms["x"]
	platform.Retry = RetryPolicy{MaxAttempts: 2, BackoffMinutes: 5, RetryableCodes: []string{"busy"}}
	s.Platforms["x"] = platform
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r, err := s.Release("brand", "launch", "draft", "key", at)
	require.NoError(t, err)
	require.NoError(t, s.Quarantine("brand"))
	require.Error(t, s.RecordExecutionFailure(r.ActionID, "busy", at.Add(time.Minute)))
	require.Equal(t, Cancelled, s.Actions[r.ActionID].Status)
	require.ErrorIs(t, s.StartProgram("brand", "x-warm"), ErrPaused)
	require.Equal(t, "quarantined", s.Identities["brand"].Status)
	_, err = s.CompleteRelease(r.ActionID, "23", "https://example.org/p/23", "not_requested", "", at)
	require.Error(t, err)
	require.False(t, r.Complete())
	require.Empty(t, s.Due("brand"))
}

// [REQ:CHANMGR-P0-020] Reject missing inputs or exhausted capacity without
// consuming the release key or manufacturing provider work.
func TestRefusedAdmissionLeavesNoReceiptOrExtraAction(t *testing.T) {
	s := publishingAccount(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, bad := range []struct {
		lane, draft, key string
		assets           []string
	}{
		{"launch", "draft", "", nil}, {"launch", "", "key", nil}, {"other", "draft", "key", nil}, {"launch", "draft", "key", []string{""}},
	} {
		_, err := s.ReleaseWithOptions("brand", bad.lane, bad.draft, bad.key, ReleaseOptions{AssetIDs: bad.assets}, at)
		require.Error(t, err)
	}
	require.Empty(t, s.Actions)
	require.Empty(t, s.Releases)
	for n := range 2 {
		_, err := s.Enqueue("brand", "engage", at, uint64(n), "")
		require.NoError(t, err)
	}
	_, err := s.Release("brand", "launch", "draft", "key", at)
	require.ErrorIs(t, err, ErrCadence)
	require.Empty(t, s.Releases)
	require.Len(t, s.Actions, 2)
	_, err = s.Release("brand", "launch", "draft", "key", at.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Len(t, s.Releases, 1)
}

func TestReceiptNeedsExactActionAndProviderScheduleBinding(t *testing.T) {
	s := publishingAccount(t)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	bare, err := s.Enqueue("brand", "publish", at, 1, "")
	require.NoError(t, err)
	r, err := s.Release("brand", "launch", "draft", "legacy", at)
	require.NoError(t, err)
	for _, id := range []string{bare.ID, "missing"} {
		_, err = s.RecordVerifiedReleaseOutcome(id, "23", "https://example.org/p/23", "not_requested", "", at)
		require.Error(t, err)
	}
	_, err = s.CompleteRelease(r.ActionID, "23", "", "not_requested", "", at)
	require.Error(t, err)
	for _, bad := range []struct {
		id, state, ref string
		scheduled      time.Time
	}{
		{r.ID, "published", "ref", time.Time{}},
		{r.ID, "provider_held", "", time.Time{}},
		{r.ID, "provider_scheduled", "ref", time.Time{}},
		{"missing", "provider_held", "ref", time.Time{}},
		{r.ID, "provider_scheduled", "ref", at.Add(time.Hour)}, // legacy has no revision
	} {
		_, err = s.RecordProviderReleaseState(bad.id, bad.state, bad.ref, bad.scheduled, at)
		require.Error(t, err)
	}
	require.Empty(t, r.ProviderStateHistory)
	require.Empty(t, r.OutcomeSource)
	require.Equal(t, Scheduled, s.Actions[r.ActionID].Status)
}
