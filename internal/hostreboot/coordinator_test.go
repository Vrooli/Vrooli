package hostreboot

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type participantFuncs struct {
	prepare func(context.Context, Intent) error
	verify  func(context.Context, Intent, []Receipt) error
	release func(context.Context, Intent, string) error
}

func (p participantFuncs) Check(context.Context) error { return nil }

func (p participantFuncs) Prepare(ctx context.Context, intent Intent, record func(Receipt) error) error {
	if err := record(Receipt{Owner: "fixture", Token: intent.ID}); err != nil {
		return err
	}
	return p.prepare(ctx, intent)
}

func (p participantFuncs) Verify(ctx context.Context, intent Intent, receipts []Receipt) error {
	if p.verify != nil {
		return p.verify(ctx, intent, receipts)
	}
	return nil
}

func (p participantFuncs) Release(ctx context.Context, intent Intent, bootID string, _ []Receipt) error {
	return p.release(ctx, intent, bootID)
}

func newFixture(t *testing.T, path, boot string, participant Participant, power func(context.Context) error) *Coordinator {
	t.Helper()
	c, err := New(path, boot, participant, power)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDurableDispatchAndNextBootRelease(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	calls := 0
	p := participantFuncs{
		prepare: func(_ context.Context, intent Intent) error {
			calls++
			if intent.ID != "first" || intent.DecisionID != "decision" || intent.BootID != "boot-1" {
				t.Fatalf("unexpected prepare: %+v", intent)
			}
			return nil
		},
		release: func(_ context.Context, intent Intent, currentBoot string) error {
			calls++
			if currentBoot != "boot-2" || intent.BootID != "boot-1" || intent.ID != "first" {
				t.Fatalf("unexpected release: %+v, %q", intent, currentBoot)
			}
			return nil
		},
	}
	power := func(context.Context) error {
		calls++
		return nil
	}
	c := newFixture(t, path, "boot-1", p, power)
	if changed, err := c.Schedule(context.Background(), "first", "decision", now.Add(time.Minute), now.Add(time.Minute), now.Add(2*time.Minute)); !changed || err != nil {
		t.Fatalf("schedule = %v, %v", changed, err)
	}
	c = newFixture(t, path, "boot-1", p, power)
	if changed, err := c.Schedule(context.Background(), "retry", "decision", now, now, now.Add(time.Minute)); changed || err != nil {
		t.Fatalf("retry = %v, %v", changed, err)
	}
	if err := c.Reconcile(ctx, now); err != nil || calls != 0 {
		t.Fatalf("early reconcile = %v, %d calls", err, calls)
	}
	c.now = func() time.Time { return now.Add(time.Minute) }
	if err := c.Reconcile(ctx, now.Add(time.Minute)); err != nil || calls != 2 {
		t.Fatalf("due reconcile = %v, %d calls", err, calls)
	}
	if _, err := c.Cancel(); !errors.Is(err, ErrDispatchStarted) {
		t.Fatalf("cancel after dispatch = %v", err)
	}
	if err := c.Reconcile(ctx, now.Add(time.Minute)); err != nil || calls != 2 {
		t.Fatalf("same boot replay = %v, %d calls", err, calls)
	}
	c = newFixture(t, path, "boot-2", p, power)
	for range 2 {
		if err := c.Reconcile(ctx, now.Add(time.Minute)); err != nil || calls != 3 {
			t.Fatalf("new boot reconcile = %v, %d calls", err, calls)
		}
	}
}

func TestCancelDuringPreparationPreventsPower(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	started := make(chan struct{})
	released := false
	p := participantFuncs{
		prepare: func(ctx context.Context, _ Intent) error {
			close(started)
			<-ctx.Done()
			return nil
		},
		release: func(context.Context, Intent, string) error {
			released = true
			return nil
		},
	}
	c := newFixture(t, path, "boot-1", p, func(context.Context) error {
		t.Error("power called for cancelled operation")
		return nil
	})
	if _, err := c.Schedule(context.Background(), "first", "", now, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Reconcile(context.Background(), now) }()
	<-started
	recorded, err := c.read()
	if err != nil || recorded == nil || len(recorded.Receipts) != 1 || recorded.Receipts[0].Token != "first" {
		t.Fatalf("checkpoint was not committed before preparation continued: %+v, %v", recorded, err)
	}
	changed, err := c.Cancel()
	if !changed || err != nil {
		t.Fatalf("cancel = %v, %v", changed, err)
	}
	if err := <-done; err != nil || !released {
		t.Fatalf("reconcile = %v, released = %v", err, released)
	}
}

func TestFailedPreparationRetriesReleaseWithoutDispatch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	attempts := 0
	p := participantFuncs{
		prepare: func(context.Context, Intent) error { return errors.New("incomplete checkpoint") },
		release: func(context.Context, Intent, string) error {
			attempts++
			if attempts == 1 {
				return errors.New("participant temporarily unavailable")
			}
			return nil
		},
	}
	power := func(context.Context) error {
		t.Error("power called without checkpoint")
		return nil
	}
	c := newFixture(t, path, "boot", p, power)
	if _, err := c.Schedule(context.Background(), "first", "", now, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := c.Reconcile(ctx, now); err == nil {
		t.Fatal("failed preparation was not surfaced")
	}
	c = newFixture(t, path, "boot", p, power)
	recorded, err := c.read()
	if err != nil || recorded == nil || len(recorded.Receipts) != 1 || recorded.Receipts[0].Token != "first" {
		t.Fatalf("rollback lost the partially prepared receipt: %+v, %v", recorded, err)
	}
	if err := c.Reconcile(ctx, now); err != nil || attempts != 2 {
		t.Fatalf("release retry = %v, %d attempts", err, attempts)
	}
}

func TestPreparationCannotDispatchPastDeadline(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	deadline := now.Add(time.Minute)
	preparedTime := now
	released := false
	p := participantFuncs{
		prepare: func(context.Context, Intent) error {
			preparedTime = deadline
			return nil
		},
		release: func(context.Context, Intent, string) error {
			released = true
			return nil
		},
	}
	c := newFixture(t, path, "boot", p, func(context.Context) error {
		t.Error("power called at expired deadline")
		return nil
	})
	c.now = func() time.Time { return preparedTime }
	if _, err := c.Schedule(context.Background(), "first", "", now, now, deadline); err != nil {
		t.Fatal(err)
	}
	if err := c.Reconcile(ctx, now); err == nil || !released {
		t.Fatalf("reconcile = %v, release = %v", err, released)
	}
}

func TestCancellationTombstoneSurvivesReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	c := newFixture(t, path, "boot", participantFuncs{}, func(context.Context) error { return nil })
	if _, err := c.Schedule(context.Background(), "first", "decision-1", now, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if changed, err := c.Cancel(); !changed || err != nil {
		t.Fatalf("cancel = %v, %v", changed, err)
	}
	if _, err := c.Schedule(context.Background(), "second", "decision-2", now, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if changed, err := c.Schedule(context.Background(), "replay", "decision-1", now, now, now.Add(time.Minute)); changed || !errors.Is(err, ErrClosed) {
		t.Fatalf("replay = %v, %v", changed, err)
	}
}

func TestAmbiguousDispatchIsInspectableAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	now := time.Now()
	p := participantFuncs{prepare: func(context.Context, Intent) error { return nil }}
	power := func(context.Context) error { return errors.New("systemd reply lost") }
	c := newFixture(t, path, "boot", p, power)
	if _, err := c.Schedule(context.Background(), "first", "", now, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := c.Reconcile(ctx, now); !errors.Is(err, ErrDispatchStarted) {
		t.Fatalf("dispatch = %v", err)
	}
	c = newFixture(t, path, "boot", p, power)
	status, err := c.Inspect(ctx)
	if err != nil || status.Phase != dispatching || status.Failure != "systemd reply lost" {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

func TestScheduledWindDownPersistsReceiptAndRechecksAtDue(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reboot", "intent.json")
	start := time.Now()
	due := start.Add(10 * time.Minute)
	for _, valid := range []bool{true, false} {
		t.Run(map[bool]string{true: "valid", false: "lost fence"}[valid], func(t *testing.T) {
			path := filepath.Join(filepath.Dir(path), t.Name(), "intent.json")
			preparedCalls, verified, released, dispatched := 0, 0, 0, 0
			p := participantFuncs{
				prepare: func(context.Context, Intent) error {
					preparedCalls++
					return nil
				},
				verify: func(_ context.Context, intent Intent, receipts []Receipt) error {
					verified++
					if len(receipts) != 1 || receipts[0].Owner != "fixture" || receipts[0].Token != intent.ID {
						t.Fatalf("wrong durable receipts: %+v", receipts)
					}
					if !valid {
						return errors.New("owner fence changed")
					}
					return nil
				},
				release: func(context.Context, Intent, string) error {
					released++
					return nil
				},
			}
			power := func(context.Context) error { dispatched++; return nil }
			c := newFixture(t, path, "boot", p, power)
			if _, err := c.Schedule(ctx, "operation", "", start, due, due.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			if err := c.Reconcile(ctx, start); err != nil || preparedCalls != 1 || verified != 0 || dispatched != 0 {
				t.Fatalf("early preparation = %v (%d prepared, %d verified, %d dispatched)", err, preparedCalls, verified, dispatched)
			}
			c = newFixture(t, path, "boot", p, power)
			if err := c.Reconcile(ctx, due.Add(-time.Second)); err != nil || dispatched != 0 || verified != 0 {
				t.Fatalf("dispatched before due: %v, %d dispatches, %d verifications", err, dispatched, verified)
			}
			c.now = func() time.Time { return due }
			err := c.Reconcile(ctx, due)
			if valid && (err != nil || dispatched != 1 || released != 0) ||
				!valid && (err == nil || dispatched != 0 || released != 1) {
				t.Fatalf("at due: %v, %d dispatches, %d releases", err, dispatched, released)
			}
			if preparedCalls != 1 || verified != 1 {
				t.Fatalf("incorrect replay: %d prepares, %d verifications", preparedCalls, verified)
			}
		})
	}
}
