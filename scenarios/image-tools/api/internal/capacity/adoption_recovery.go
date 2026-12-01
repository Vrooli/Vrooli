package capacity

import (
	"context"
	"errors"
	"fmt"
	"os"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// RecoverAdoptionDiskJob transfers an abandoned reservation before removing
// payload, and retains its marker until the ledger records cleanup.
func (b *CLIBroker) RecoverAdoptionDiskJob(ctx context.Context, attempt, parent string, cleanup, finish func() error) error {
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return err
	}
	defer broker.Close()
	return recoverAdoptionDiskJob(ctx, broker, attempt, parent, cleanup, finish)
}

type adoptionRecoveryLedger interface {
	ListDiskJobs(context.Context, string, bool) ([]sharedcapacity.DiskJobReceipt, error)
	ReattachDiskJobForCleanup(context.Context, string, string, string) (sharedcapacity.DiskJobLease, error)
}

// AdoptionRecoveryParents lists receipt destinations, not arbitrary cache
// paths. The caller must still check containment and the scratch marker.
func (b *CLIBroker) AdoptionRecoveryParents(ctx context.Context) ([]string, error) {
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return nil, err
	}
	defer broker.Close()
	rows, err := broker.ListDiskJobs(ctx, "image-tools:stray-adopt", false)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var parents []string
	for _, row := range rows {
		if len(row.Paths) != 1 || row.Paths[0].Role != "stray-adoption" {
			continue
		}
		path := row.Paths[0].Path
		if path != "" && !seen[path] {
			seen[path] = true
			parents = append(parents, path)
		}
	}
	return parents, nil
}

func recoverAdoptionDiskJob(ctx context.Context, ledger adoptionRecoveryLedger, attempt, parent string, cleanup, finish func() error) error {
	const owner = "image-tools:stray-adopt"
	if cleanup == nil || finish == nil {
		return errors.New("adoption recovery requires cleanup callbacks")
	}
	rows, err := ledger.ListDiskJobs(ctx, owner, false)
	if err != nil {
		return err
	}
	var match *sharedcapacity.DiskJobReceipt
	for i := range rows {
		if rows[i].JobID != attempt {
			continue
		}
		if match != nil {
			return errors.New("ambiguous adoption disk receipt")
		}
		match = &rows[i]
	}
	if match == nil {
		return errors.New("adoption disk receipt not found; scratch retained")
	}
	if len(match.Paths) != 1 || match.Paths[0].Role != "stray-adoption" {
		return errors.New("unexpected adoption disk receipt paths")
	}
	actual, err := os.Stat(parent)
	if err != nil {
		return err
	}
	recorded, err := os.Stat(match.Paths[0].Path)
	if err != nil {
		return err
	}
	if !os.SameFile(actual, recorded) {
		return errors.New("adoption receipt destination mismatch")
	}
	if match.CleanupVerified {
		return finish()
	}
	if match.Status != "active" && match.Status != "reconciled" {
		return fmt.Errorf("adoption receipt is %s without verified cleanup", match.Status)
	}
	lease, err := ledger.ReattachDiskJobForCleanup(ctx, owner, attempt, match.ID)
	if err != nil {
		return fmt.Errorf("reattach adoption disk receipt: %w", err)
	}
	if err := cleanup(); err != nil {
		return fmt.Errorf("clean adoption scratch: %w", err)
	}
	if _, err := lease.Complete(ctx); err != nil {
		return fmt.Errorf("complete adoption disk receipt: %w", err)
	}
	return finish()
}
