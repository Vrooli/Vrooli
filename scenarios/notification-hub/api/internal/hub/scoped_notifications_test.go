package hub_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"notification-hub/internal/hub"
)

func TestScopedNotificationDoesNotRepeatUnconfirmedProviderDelivery(t *testing.T) {
	ctx := t.Context()
	service, db := testService(t)
	const recipient = "scoped-fixture@invalid"
	registerSubscription(t, service, recipient)
	sender := &recordingSender{errors: []error{errors.New("provider response lost")}}
	service.SetPushSender(sender)
	_, err := db.ExecContext(ctx, `CREATE TRIGGER simulated_lost_final_status BEFORE INSERT ON notification_events
		WHEN NEW.state='failed' BEGIN SELECT RAISE(ABORT,'synthetic loss of final status'); END`)
	require.NoError(t, err)
	n, err := service.SendScopedFrom(ctx, "fixture", hub.SendInput{
		RequestedBy: recipient, Body: "Synthetic notice", SensitivityLabel: "private",
		IdempotencyKey: "fixture-scoped", SourceScenario: "personal-planner", Category: "fixed",
	}, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var recorded int
		err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delivery_attempts WHERE notification_id=?`, n.ID).Scan(&recorded)
		return err == nil && recorded == 1
	}, asyncWait, 10*time.Millisecond)
	_, err = db.ExecContext(ctx, `DROP TRIGGER simulated_lost_final_status`)
	require.NoError(t, err)
	require.NoError(t, service.Process(ctx, n.ID))
	resolved, receipts, err := service.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", resolved.State)
	require.Empty(t, receipts)
	sender.mu.Lock()
	defer sender.mu.Unlock()
	require.Equal(t, 1, sender.attempts)
}

func TestScopedNotificationExpiresDuringHubQuietHours(t *testing.T) {
	ctx := t.Context()
	service, _ := testService(t)
	const recipient = "scoped-fixture@invalid"
	clock := schedule.NewFake(time.Date(2026, time.March, 2, 22, 30, 0, 0, time.UTC))
	service.SetClockForTest(clock)
	registerSubscription(t, service, recipient)
	sender := &recordingSender{}
	service.SetPushSender(sender)
	_, err := service.SetQuietWindow(ctx, recipient, hub.QuietWindow{Weekday: 1, Start: "22:00", End: "23:00", Timezone: "UTC"})
	require.NoError(t, err)
	n, err := service.SendScopedFrom(ctx, "fixture", hub.SendInput{
		RequestedBy: recipient, Body: "Synthetic notice", SensitivityLabel: "private",
		IdempotencyKey: "expire-scoped", SourceScenario: "personal-planner", Category: "fixed",
	}, clock.Now().Add(15*time.Minute))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		notice, _, err := service.Get(ctx, n.ID)
		return err == nil && notice.State == "held"
	}, asyncWait, 10*time.Millisecond)
	clock.Advance(31 * time.Minute)
	require.NoError(t, service.Process(ctx, n.ID))
	expired, receipts, err := service.Get(ctx, n.ID)
	require.NoError(t, err)
	require.Equal(t, "suppressed", expired.State)
	require.Empty(t, receipts)
	sender.mu.Lock()
	defer sender.mu.Unlock()
	require.Zero(t, sender.attempts)
}

func TestScopedNotificationRecoveryKeepsClaimWhenPairedAppRouteChanges(t *testing.T) {
	t.Run("device-group claim", func(t *testing.T) { scopedAppRouteReplay(t, false) })
	t.Run("older endpoint-only claim", func(t *testing.T) { scopedAppRouteReplay(t, true) })
}

func scopedAppRouteReplay(t *testing.T, legacy bool) {
	t.Helper()
	ctx := t.Context()
	f := newAppFixture(t)
	app := f.pairApp(t, "personal-planner")
	targets := make(chan string, 4)
	f.service.SetPushSender(callbackPushSender(func(_ context.Context, sub hub.PushSubscription, _ hub.PushMessage) (string, error) {
		targets <- sub.Endpoint
		if sub.Endpoint == app {
			return "", errors.New("the device provider lost its acknowledgment")
		}
		return "synthetic-receipt", nil
	}))
	_, err := f.db.ExecContext(ctx, `CREATE TRIGGER simulated_lost_route_state BEFORE INSERT ON notification_events
		WHEN NEW.state='delivered' BEGIN SELECT RAISE(ABORT,'synthetic delivery interruption'); END`)
	require.NoError(t, err)
	n, err := f.service.SendScopedFrom(ctx, "service:personal-planner", hub.SendInput{
		RequestedBy: "alice", Body: "Synthetic notice", SensitivityLabel: "private",
		IdempotencyKey: "fixture-route-failover", SourceScenario: "personal-planner", Category: "fixed",
	}, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var attempts int
		err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delivery_attempts WHERE notification_id=?`, n.ID).Scan(&attempts)
		return err == nil && attempts == 2
	}, asyncWait, 10*time.Millisecond)

	if legacy {
		_, err = f.db.ExecContext(ctx, `DELETE FROM scoped_notification_attempts
			WHERE notification_id=? AND target_key GLOB 'scope:*'`, n.ID)
		require.NoError(t, err)
	}

	// Recovery recomputes the app route. This device now uses Chimesail.
	healthy, err := f.service.ConfirmApp(ctx, "alice", "personal-planner", app, "denied", iPhoneAgent)
	require.NoError(t, err)
	require.False(t, healthy)
	_, err = f.db.ExecContext(ctx, `DROP TRIGGER simulated_lost_route_state`)
	require.NoError(t, err)
	require.NoError(t, f.service.Process(ctx, n.ID))

	require.Len(t, targets, 2, "route recovery must not try another app on a device with an unconfirmed delivery")
	require.ElementsMatch(t, []string{f.mac, app}, []string{<-targets, <-targets})
	read, receipts, err := f.service.GetForRecipient(ctx, n.ID, "alice")
	require.NoError(t, err)
	require.Equal(t, "delivered", read.State)
	require.Len(t, receipts, 1)
}

func TestScopedNotificationCanRouteToStandaloneApp(t *testing.T) {
	ctx := t.Context()
	service, _ := testService(t)
	const recipient = "standalone-fixture@invalid"
	const endpoint = "https://push.example.test/standalone"
	service.SetAppEligibility(func(context.Context, string) (string, error) {
		return "https://personal-planner.example.test", nil
	})
	_, err := service.RegisterApp(ctx, recipient, hub.AppRegistration{
		Scenario: "personal-planner", Endpoint: endpoint, P256DH: "synthetic-key", Auth: "synthetic-auth",
		Origin: "https://personal-planner.example.test", Permission: "granted", Standalone: true,
	})
	require.NoError(t, err)
	target := make(chan string, 1)
	service.SetPushSender(callbackPushSender(func(_ context.Context, sub hub.PushSubscription, msg hub.PushMessage) (string, error) {
		target <- sub.Endpoint + " " + msg.Navigate
		return "synthetic-standalone-receipt", nil
	}))
	n, err := service.SendScopedFrom(ctx, "service:personal-planner", hub.SendInput{
		RequestedBy: recipient, Body: "Synthetic notice", SensitivityLabel: "private",
		IdempotencyKey: "fixture-standalone", SourceScenario: "personal-planner", Category: "fixed",
		ContextURL: "https://personal-planner.example.test/plan",
	}, time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.NoError(t, service.Process(ctx, n.ID))
	got, receipts, err := service.GetForRecipient(ctx, n.ID, recipient)
	require.NoError(t, err)
	require.Equal(t, "delivered", got.State)
	require.Len(t, receipts, 1)
	require.Len(t, target, 1)
	require.Equal(t, endpoint+" https://personal-planner.example.test/plan", <-target)
}
