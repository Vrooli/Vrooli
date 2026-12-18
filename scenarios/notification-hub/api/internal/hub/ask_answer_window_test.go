package hub_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"notification-hub/internal/hub"
)

// expiringSpec is a decision with no default, so its deadline expires it.
func expiringSpec(now time.Time, key string) hub.AskSpec {
	spec := decisionSpec(now, key)
	spec.DefaultAnswer, spec.Reversible = "", false
	spec.Sender = "Research Desk"
	return spec
}

// expire raises spec and lets its deadline pass, so the sweep expires it.
func expire(t *testing.T, service *hub.Service, spec hub.AskSpec) hub.AskRecord {
	t.Helper()
	ctx := context.Background()
	ask, _, err := service.AskWithSpec(ctx, spec)
	require.NoError(t, err)
	at(service, spec.Deadline.Add(time.Minute))
	require.NoError(t, service.ProcessEscalations(ctx))
	expired, err := service.GetAsk(ctx, ask.ID)
	require.NoError(t, err)
	require.Equal(t, hub.AskExpired, expired.State)
	return expired
}

// The operator answers an expired decision from the phone: by default the answer
// still counts, is marked late, and reaches the requester after the expiry.
func TestAnswerAsk_ExpiredAskTakesOneLateAnswerByDefault(t *testing.T) {
	service, db := testService(t)
	publisher := &recordingPublisher{}
	service.SetResolutionPublisher(publisher)
	ctx := context.Background()
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	at(service, now)

	expired := expire(t, service, expiringSpec(now, "evt-expired-late"))
	require.Equal(t, hub.AnswerWindowUntilAnswered, expired.AnswerWindow)
	require.True(t, expired.Answerable(), "an expired ask with the default window is answerable")
	require.NoError(t, service.PublishPendingResolutions(ctx))
	require.Eventually(t, func() bool { return len(publisher.snapshot()) == 1 }, asyncWait, 10*time.Millisecond)

	answered, err := service.AnswerAsk(ctx, hub.AnswerInput{AskID: expired.ID, Answer: "close", Actor: "alice", Note: "still want this"})
	require.NoError(t, err)
	require.Equal(t, hub.AskAnswered, answered.State)
	require.True(t, answered.Late)
	require.Equal(t, "close", answered.Answer)
	require.Contains(t, answered.Reason, "after the ask expired")
	require.False(t, answered.Answerable(), "one late answer closes it")

	require.NoError(t, service.PublishPendingResolutions(ctx))
	require.Eventually(t, func() bool { return len(publisher.snapshot()) == 2 }, asyncWait, 10*time.Millisecond)
	events := publisher.snapshot()
	require.Equal(t, hub.AskExpired, events[0].Payload["state"])
	require.Equal(t, hub.AskAnswered, events[1].Payload["state"])
	require.Equal(t, true, events[1].Payload["late"])
	require.Equal(t, "close", events[1].Payload["answer"])
	require.Equal(t, false, events[1].Payload["by_default"])

	_, err = service.AnswerAsk(ctx, hub.AnswerInput{AskID: expired.ID, Answer: "re-aim", Actor: "alice"})
	require.ErrorIs(t, err, hub.ErrAskResolved, "only one late answer")
	require.Equal(t, 1, rowCount(t, db, `SELECT COUNT(*) FROM answers WHERE ask_id=?`, expired.ID))
}

// A requester whose authority ends at the deadline declares it; the Hub then
// refuses a late answer and says who closed it and what to do.
func TestAnswerAsk_DeclaredDeadlineWindowRefusesALateAnswer(t *testing.T) {
	service, db := testService(t)
	ctx := context.Background()
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	at(service, now)
	spec := expiringSpec(now, "evt-expired-closed")
	spec.AnswerWindow = " Deadline "

	expired := expire(t, service, spec)
	require.Equal(t, hub.AnswerWindowDeadline, expired.AnswerWindow)
	require.False(t, expired.Answerable())

	_, err := service.AnswerAsk(ctx, hub.AnswerInput{AskID: expired.ID, Answer: "close", Actor: "alice"})
	require.ErrorIs(t, err, hub.ErrAskResolved)
	require.Contains(t, err.Error(), "Research Desk closed this decision at its deadline")
	require.Contains(t, err.Error(), "ask Research Desk to send it again")
	current, err := service.GetAsk(ctx, expired.ID)
	require.NoError(t, err)
	require.Equal(t, hub.AskExpired, current.State)
	require.Zero(t, rowCount(t, db, `SELECT COUNT(*) FROM answers WHERE ask_id=?`, expired.ID))
}

// A root rebaseline decision is authority for one time-bounded transition: it
// closes at its deadline whatever it declared, including rows written before
// answer windows existed.
func TestAnswerAsk_ExpiredRootRebaselineDecisionStaysClosed(t *testing.T) {
	service, db := testService(t)
	ctx := context.Background()
	start := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	at(service, start)
	spec := subjectSpec(start, "root-expired")
	spec.Source = "root-rebaseline"
	spec.SourceEventType = "root.rebaseline.decision_requested.v1"
	spec.Deadline = start.Add(time.Minute)
	spec.DeadlineSpecified = true
	spec.AnswerWindow = hub.AnswerWindowUntilAnswered
	spec.ProviderDecisionContext = &hub.ProviderDecisionContext{SchemaVersion: 1, Scope: hub.ProviderDecisionScopeRootRebaseline, CanonicalTermsSHA256: strings.Repeat("a", 64)}
	ask, _, err := service.AskWithSpec(ctx, spec)
	require.NoError(t, err)
	require.Equal(t, hub.AnswerWindowDeadline, ask.AnswerWindow)

	// As a row stored before answer windows existed would read.
	_, err = db.ExecContext(ctx, `UPDATE asks SET state='expired', answer_window='', resolved_at=? WHERE id=?`, start.Add(2*time.Minute).Format(time.RFC3339Nano), ask.ID)
	require.NoError(t, err)
	at(service, start.Add(2*time.Minute))
	expired, err := service.GetAsk(ctx, ask.ID)
	require.NoError(t, err)
	require.Equal(t, hub.AnswerWindowDeadline, expired.AnswerWindow)
	require.False(t, expired.Answerable())
	_, err = service.AnswerAsk(ctx, hub.AnswerInput{AskID: ask.ID, Answer: "retry", Actor: "alice"})
	require.ErrorIs(t, err, hub.ErrAskResolved)
	require.Zero(t, countRows(t, db, `answers`))
}

// A defaulted ask keeps taking one late answer whatever its window says: a
// default exists only on a reversible decision.
func TestAnswerAsk_DefaultedAskTakesALateAnswerUnderEitherWindow(t *testing.T) {
	for _, window := range []string{"", hub.AnswerWindowUntilAnswered, hub.AnswerWindowDeadline} {
		t.Run("window="+window, func(t *testing.T) {
			service, db := testService(t)
			ctx := context.Background()
			now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
			at(service, now)
			spec := decisionSpec(now, "evt-defaulted-"+window)
			spec.AnswerWindow = window
			ask, _, err := service.AskWithSpec(ctx, spec)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, `UPDATE asks SET state='defaulted', default_applied_at=?, resolved_at=? WHERE id=?`, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), ask.ID)
			require.NoError(t, err)
			defaulted, err := service.GetAsk(ctx, ask.ID)
			require.NoError(t, err)
			require.True(t, defaulted.Answerable())

			late, err := service.AnswerAsk(ctx, hub.AnswerInput{AskID: ask.ID, Answer: "close", Actor: "alice"})
			require.NoError(t, err)
			require.Equal(t, hub.AskAnswered, late.State)
			require.True(t, late.Late)
			require.Equal(t, "operator answer after the default supersedes it", late.Reason)
		})
	}
}

// An open ask is answerable; withdrawn and dismissed ones are not, whatever
// their window.
func TestAskRecord_AnswerableFollowsStateAndWindow(t *testing.T) {
	cases := []struct {
		state, window string
		want          bool
	}{
		{hub.AskPending, hub.AnswerWindowDeadline, true},
		{hub.AskEscalated, hub.AnswerWindowDeadline, true},
		{hub.AskDefaulted, hub.AnswerWindowDeadline, true},
		{hub.AskExpired, hub.AnswerWindowUntilAnswered, true},
		{hub.AskExpired, hub.AnswerWindowDeadline, false},
		{hub.AskAnswered, hub.AnswerWindowUntilAnswered, false},
		{hub.AskWithdrawn, hub.AnswerWindowUntilAnswered, false},
		{hub.AskDismissed, hub.AnswerWindowUntilAnswered, false},
	}
	for _, c := range cases {
		record := hub.AskRecord{State: c.state, AnswerWindow: c.window}
		require.Equal(t, c.want, record.Answerable(), "%s/%s", c.state, c.window)
	}
}

func TestAskWithSpec_RefusesAnUnknownAnswerWindow(t *testing.T) {
	service, _ := testService(t)
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	spec := expiringSpec(now, "evt-bad-window")
	spec.AnswerWindow = "forever"
	_, _, err := service.AskWithSpec(context.Background(), spec)
	require.ErrorIs(t, err, hub.ErrInvalidArgument)
	require.Contains(t, err.Error(), "answer_window")
}

// The window is a term of the ask: a re-send that changes it is a different ask,
// never a silent change to the one the operator already has.
func TestAskWithSpec_TheAnswerWindowIsPartOfTheAsksTerms(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	at(service, now)
	spec := expiringSpec(now, "evt-window-terms")
	_, _, err := service.AskWithSpec(ctx, spec)
	require.NoError(t, err)
	spec.AnswerWindow = hub.AnswerWindowDeadline
	_, _, err = service.AskWithSpec(ctx, spec)
	require.ErrorIs(t, err, hub.ErrAskIdentityConflict)
}

// A producer that starts declaring a window re-sends its open decision: the Hub
// updates it in place, so the operator is not pushed the same decision again.
func TestSubject_ADeclaredWindowUpdatesTheOpenAskInPlace(t *testing.T) {
	service, db := testService(t)
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	at(service, now)
	first := askSubject(t, service, subjectSpec(now, "evt-window-1"))
	require.Equal(t, hub.AnswerWindowUntilAnswered, first.Ask.AnswerWindow)

	declared := subjectSpec(now, "evt-window-2")
	declared.AnswerWindow = hub.AnswerWindowDeadline
	second := askSubject(t, service, declared)
	require.Equal(t, hub.AskUpdated, second.Outcome)
	require.Equal(t, first.Ask.ID, second.Ask.ID)
	require.Equal(t, hub.AnswerWindowDeadline, second.Ask.AnswerWindow)
	require.Equal(t, 1, countAsks(t, db, `1=1`))
}
