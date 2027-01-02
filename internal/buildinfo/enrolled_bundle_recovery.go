package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/coreactivation"
)

type enrolledRestoreCoordinatorObservation struct {
	Update RootUpdateResult
	Phase  coreactivation.Phase
	Exists bool
}

// ResolvePendingEnrolledBundleRestoreIntent reconciles a pre-handoff intent
// against current coordinator state. The caller must hold the root workflow
// lock so no other request can be admitted during reconciliation.
func ResolvePendingEnrolledBundleRestoreIntent(ctx context.Context, destination string) error {
	if ctx == nil {
		return errors.New("enrolled restore reconciliation context is required")
	}
	home, canonical, err := canonicalRootTarget(destination)
	if err != nil || !canonical {
		if err != nil {
			return err
		}
		return errors.New("enrolled restore reconciliation requires the canonical root executable")
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return err
	}
	current, exists, err := store.Current()
	if err != nil {
		return fmt.Errorf("read coordinator state while reconciling pre-handoff restore intent: %w", err)
	}
	observed := enrolledRestoreCoordinatorObservation{Exists: exists}
	if exists {
		observed.Update = RootUpdateResult{ID: current.ID, CandidateSHA: current.CandidateSHA}
		observed.Phase = current.Phase
	}
	return reconcileUnboundEnrolledBundleRestoreIntent(ctx, destination, observed)
}

func reconcileUnboundEnrolledBundleRestoreIntent(ctx context.Context, destination string, observed enrolledRestoreCoordinatorObservation) error {
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return err
	}
	release, err := lockExecutableBundleContext(ctx, canonical)
	if err != nil {
		return err
	}
	defer release()
	path, err := enrolledBundleRestoreJournalPath(canonical)
	if err != nil {
		return err
	}
	journal, err := readEnrolledBundleRestoreJournal(path, canonical)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if journal.Phase != "awaiting_coordinator" {
		return nil
	}
	if observed.Exists && observed.Update.CandidateSHA == journal.CandidateSHA {
		if strings.TrimSpace(observed.Update.ID) == "" {
			return errors.New("matching coordinator candidate lacks operation identity")
		}
		if err := bindEnrolledBundleRestoreJournal(path, &journal, observed.Update); err != nil {
			return err
		}
		if observed.Phase != coreactivation.Verified && observed.Phase != coreactivation.FailedRestored {
			return EnrolledBundleRestorePendingError{Destination: canonical, CoordinatorID: observed.Update.ID, CandidateSHA: journal.CandidateSHA}
		}
		return nil
	}
	if observed.Exists && observed.Phase != coreactivation.Verified && observed.Phase != coreactivation.FailedRestored {
		return EnrolledBundleRestorePendingError{Destination: canonical, CoordinatorID: observed.Update.ID, CandidateSHA: journal.CandidateSHA}
	}
	if err := validateEnrolledSnapshotFiles(journal); err != nil {
		return err
	}
	journal.Phase = "abandoned"
	if err := writeEnrolledBundleRestoreJournal(path, journal); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("sync abandoned pre-handoff restore intent: %w", err)
	}
	if err := distributionPublishCheckpoint("enrolled-bundle-restore-unsubmitted"); err != nil {
		return err
	}
	return cleanupEnrolledBundleRestoreJournal(path, journal)
}

func recoverEnrolledBundleRestoreIntent(destination string, update *RootUpdateResult) (bool, error) {
	path, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		return false, err
	}
	journal, err := readEnrolledBundleRestoreJournal(path, destination)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if journal.Phase == "committed" || journal.Phase == "abandoned" {
		return false, cleanupEnrolledBundleRestoreJournal(path, journal)
	}
	if update == nil || update.ID != journal.CoordinatorID || update.CandidateSHA != journal.CandidateSHA {
		return false, EnrolledBundleRestorePendingError{Destination: destination, CoordinatorID: journal.CoordinatorID}
	}
	if err := validateEnrolledSnapshotFiles(journal); err != nil {
		return false, err
	}
	return true, nil
}

func completeEnrolledBundleRestore(ctx context.Context, destination string, update RootUpdateResult, request func(context.Context, RootUpdateResult) error) error {
	if ctx == nil || request == nil {
		return errors.New("enrolled bundle restoration requires context and coordinator rollback operation")
	}
	if err := request(ctx, update); err != nil {
		return fmt.Errorf("prior executable bundle restoration remains pending coordinator rollback: %w", err)
	}
	if err := confirmEnrolledBundleCoordinatorRollback(ctx, destination, update); err != nil {
		return err
	}
	return restoreEnrolledPriorBundle(ctx, destination, update)
}

func resumeEnrolledBundleRestore(ctx context.Context, destination string, update RootUpdateResult, current coreactivation.Record, request func(context.Context, RootUpdateResult) error) error {
	if ctx == nil || current.ID != update.ID || current.CandidateSHA != update.CandidateSHA {
		return errors.New("enrolled restore replay requires the exact current coordinator identity")
	}
	switch current.Phase {
	case coreactivation.Verified:
		if err := verifyCurrentEnrolledRootUpdate(ctx, current.Home, destination, update); err != nil {
			return err
		}
		return completeEnrolledBundleRestore(ctx, destination, update, request)
	case coreactivation.FailedRestored:
		if current.FailureClass == coreactivation.FailurePostVerificationPublication {
			return completeEnrolledBundleRestore(ctx, destination, update, request)
		}
		return completeEnrolledAutoRestoredBundle(ctx, destination, update, current)
	default:
		return fmt.Errorf("enrolled bundle restore replay requires a terminal coordinator rollback, got phase %q", current.Phase)
	}
}

func resumeEnrolledBundleRestoreForCurrent(ctx context.Context, home, destination string, update RootUpdateResult, request func(context.Context, RootUpdateResult) error) error {
	if ctx == nil {
		return errors.New("enrolled restore replay context is required")
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return err
	}
	current, exists, err := store.Current()
	if err != nil {
		return fmt.Errorf("read coordinator before replaying enrolled bundle restore: %w", err)
	}
	if !exists || current.ID != update.ID || current.CandidateSHA != update.CandidateSHA {
		return fmt.Errorf("enrolled restore update %s is no longer the exact current coordinator identity", update.ID)
	}
	return resumeEnrolledBundleRestore(ctx, destination, update, current, request)
}

func completeEnrolledAutoRestoredBundle(ctx context.Context, destination string, update RootUpdateResult, current coreactivation.Record) error {
	if ctx == nil || current.ID != update.ID || current.CandidateSHA != update.CandidateSHA || current.Phase != coreactivation.FailedRestored || current.Fence != coreactivation.Revoked || !current.RestorationRequired || current.FailureClass == "" || current.FailureClass == coreactivation.FailurePostVerificationPublication {
		return errors.New("automatic enrolled bundle restore requires an exact non-publication FailedRestored coordinator record")
	}
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return err
	}
	committed := false
	err = func() error {
		release, err := lockExecutableBundleContext(ctx, canonical)
		if err != nil {
			return err
		}
		defer release()
		path, err := enrolledBundleRestoreJournalPath(canonical)
		if err != nil {
			return err
		}
		journal, err := readEnrolledBundleRestoreJournal(path, canonical)
		if err != nil {
			return err
		}
		if journal.CoordinatorID != update.ID || journal.CandidateSHA != update.CandidateSHA {
			return fmt.Errorf("automatic coordinator rollback does not match saved prior bundle for update %s", update.ID)
		}
		if journal.Phase == "committed" {
			committed = true
			return cleanupEnrolledBundleRestoreJournal(path, journal)
		}
		if journal.Phase != "awaiting_receipts" && journal.Phase != "coordinator_confirmed" && journal.Phase != "restoring" {
			return fmt.Errorf("automatic coordinator rollback cannot recover prior bundle from phase %q", journal.Phase)
		}
		if err := validateEnrolledSnapshotFiles(journal); err != nil {
			return err
		}
		prior := journal.Files[0]
		if prior.SnapshotPath == "" || prior.Digest != current.PriorSHA {
			return fmt.Errorf("saved prior executable digest does not match coordinator prior image %s", current.PriorSHA)
		}
		servingDigest, err := fileSHA256(canonical)
		if err != nil || servingDigest != current.PriorSHA {
			return fmt.Errorf("coordinator reports automatic rollback to %s but serving executable is %s (%v)", current.PriorSHA, servingDigest, err)
		}
		if journal.Phase == "awaiting_receipts" {
			journal.Phase = "coordinator_confirmed"
			if err := writeEnrolledBundleRestoreJournal(path, journal); err != nil {
				return fmt.Errorf("record coordinator-confirmed automatic prior-image rollback: %w", err)
			}
			if err := syncDirectory(filepath.Dir(path)); err != nil {
				return fmt.Errorf("sync automatic prior-image rollback confirmation: %w", err)
			}
			if err := distributionPublishCheckpoint("prior-bundle-auto-rollback-confirmed"); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil || committed {
		return err
	}
	// Release the journal lock before entering the existing restoration owner,
	// which takes the same lock while replaying each durable file slot.
	return restoreEnrolledPriorBundle(ctx, canonical, update)
}

func confirmEnrolledBundleCoordinatorRollback(ctx context.Context, destination string, update RootUpdateResult) error {
	return mutateEnrolledBundleRestoreJournal(ctx, destination, update, func(path string, journal *enrolledBundleRestoreJournal) error {
		if journal.Phase == "committed" {
			return errors.New("cannot confirm rollback for a committed enrolled bundle")
		}
		if journal.Phase == "coordinator_confirmed" || journal.Phase == "restoring" {
			return nil
		}
		if journal.Phase != "awaiting_receipts" {
			return fmt.Errorf("cannot confirm coordinator rollback in enrolled bundle phase %q", journal.Phase)
		}
		journal.Phase = "coordinator_confirmed"
		if err := writeEnrolledBundleRestoreJournal(path, *journal); err != nil {
			return fmt.Errorf("record confirmed coordinator rollback for prior-bundle recovery: %w", err)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return fmt.Errorf("sync confirmed coordinator rollback for prior-bundle recovery: %w", err)
		}
		return distributionPublishCheckpoint("prior-bundle-coordinator-confirmed")
	})
}

func restoreEnrolledPriorBundle(ctx context.Context, destination string, update RootUpdateResult) error {
	return mutateEnrolledBundleRestoreJournal(ctx, destination, update, func(path string, journal *enrolledBundleRestoreJournal) error {
		if journal.Phase != "coordinator_confirmed" && journal.Phase != "restoring" {
			return fmt.Errorf("prior-bundle restoration requires coordinator confirmation, got phase %q", journal.Phase)
		}
		journal.Phase = "restoring"
		if err := writeEnrolledBundleRestoreJournal(path, *journal); err != nil {
			return fmt.Errorf("record prior-bundle restoration phase: %w", err)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return fmt.Errorf("sync prior-bundle restoration phase: %w", err)
		}
		if err := distributionPublishCheckpoint("prior-bundle-restoring-durable"); err != nil {
			return err
		}
		for index, file := range journal.Files {
			if file.SnapshotPath == "" {
				if err := removeAnyPath(file.Destination); err != nil {
					return fmt.Errorf("remove absent prior bundle slot %s: %w", file.Destination, err)
				}
			} else {
				digest, err := fileSHA256(file.SnapshotPath)
				if err != nil {
					return fmt.Errorf("saved prior bundle file %s is unavailable: %w", file.SnapshotPath, err)
				}
				if digest != file.Digest {
					return fmt.Errorf("saved prior bundle file %s changed after capture", file.SnapshotPath)
				}
				if err := distributionPublishFile(file.SnapshotPath, file.Destination); err != nil {
					return fmt.Errorf("restore prior bundle file %s: %w", file.Destination, err)
				}
			}
			if err := syncDirectory(filepath.Dir(file.Destination)); err != nil {
				return fmt.Errorf("sync restored prior bundle file %s: %w", file.Destination, err)
			}
			if err := distributionPublishCheckpoint(fmt.Sprintf("prior-bundle-restored:%d", index)); err != nil {
				return fmt.Errorf("prior-bundle restoration interrupted after file %d: %w", index, err)
			}
		}
		if err := verifyEnrolledPriorBundle(*journal); err != nil {
			return err
		}
		if err := clearSupersededGenericBundleJournal(journal.Destination); err != nil {
			return fmt.Errorf("clear superseded executable bundle transaction after restoring saved prior bytes: %w", err)
		}
		journal.Phase = "committed"
		if err := writeEnrolledBundleRestoreJournal(path, *journal); err != nil {
			return fmt.Errorf("record restored prior executable bundle: %w", err)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return fmt.Errorf("sync restored prior executable bundle marker: %w", err)
		}
		if err := distributionPublishCheckpoint("prior-bundle-restored-commit-durable"); err != nil {
			return err
		}
		return cleanupEnrolledBundleRestoreJournal(path, *journal)
	})
}
