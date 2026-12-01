package capacity

import (
	"context"
	"errors"
	"testing"

	shared "github.com/vrooli/vrooli/packages/capacity"
)

type recoveryLedgerStub struct {
	row      shared.DiskJobReceipt
	live     bool
	complete bool
}

func (s *recoveryLedgerStub) ListDiskJobs(context.Context, string, bool) ([]shared.DiskJobReceipt, error) {
	return []shared.DiskJobReceipt{s.row}, nil
}
func (s *recoveryLedgerStub) ReattachDiskJobForCleanup(context.Context, string, string, string) (shared.DiskJobLease, error) {
	if s.live {
		return nil, errors.New("producer still running")
	}
	return recoveryLeaseStub{ledger: s}, nil
}

type recoveryLeaseStub struct {
	shared.DiskJobLease
	ledger *recoveryLedgerStub
}

func (s recoveryLeaseStub) Complete(context.Context) (shared.DiskJobReceipt, error) {
	s.ledger.complete = true
	return shared.DiskJobReceipt{}, nil
}

func TestAdoptionRecoveryOrderingAndFailures(t *testing.T) {
	parent := t.TempDir()
	makeLedger := func() *recoveryLedgerStub {
		return &recoveryLedgerStub{row: shared.DiskJobReceipt{ID: "lease", JobID: "attempt", Status: "active", Paths: []shared.DiskJobPathReceipt{{Path: parent, Role: "stray-adoption"}}}}
	}
	t.Run("cleanup before settlement", func(t *testing.T) {
		l := makeLedger()
		cleaned, finished := false, false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", parent, func() error {
			if l.complete {
				t.Fatal("settled before cleanup")
			}
			cleaned = true
			return nil
		}, func() error {
			if !l.complete || !cleaned {
				t.Fatal("finished too early")
			}
			finished = true
			return nil
		})
		if err != nil || !finished {
			t.Fatalf("finished=%v err=%v", finished, err)
		}
	})
	t.Run("live producer retains scratch", func(t *testing.T) {
		l := makeLedger()
		l.live = true
		touched := false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", parent, func() error { touched = true; return nil }, func() error { touched = true; return nil })
		if err == nil || touched || l.complete {
			t.Fatalf("err=%v touched=%v complete=%v", err, touched, l.complete)
		}
	})
	t.Run("failed cleanup retains receipt", func(t *testing.T) {
		l := makeLedger()
		finished := false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", parent, func() error { return errors.New("disk failure") }, func() error { finished = true; return nil })
		if err == nil || finished || l.complete {
			t.Fatalf("err=%v finished=%v complete=%v", err, finished, l.complete)
		}
	})
	t.Run("lapsed receipt is completed after cleanup", func(t *testing.T) {
		l := makeLedger()
		l.row.Status = "reconciled"
		cleaned, finished := false, false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", parent, func() error { cleaned = true; return nil }, func() error { finished = true; return nil })
		if err != nil || !cleaned || !l.complete || !finished {
			t.Fatalf("err=%v cleaned=%v complete=%v finished=%v", err, cleaned, l.complete, finished)
		}
	})
	t.Run("wrong destination retains scratch", func(t *testing.T) {
		l := makeLedger()
		touched := false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", t.TempDir(), func() error { touched = true; return nil }, func() error { touched = true; return nil })
		if err == nil || touched {
			t.Fatalf("err=%v touched=%v", err, touched)
		}
	})
	t.Run("settled receipt finishes marker cleanup", func(t *testing.T) {
		l := makeLedger()
		l.row.Status = "completed"
		l.row.CleanupVerified = true
		finished := false
		err := recoverAdoptionDiskJob(context.Background(), l, "attempt", parent, func() error { t.Fatal("unexpected payload cleanup"); return nil }, func() error { finished = true; return nil })
		if err != nil || !finished {
			t.Fatalf("err=%v finished=%v", err, finished)
		}
	})
}
