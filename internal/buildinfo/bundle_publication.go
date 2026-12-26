package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/artifactlock"
)

type stagedDistributionFile struct {
	staged      string
	destination string
	backup      string
	backedUp    bool
	attempted   bool
}

// PublishExecutableBuildBundle publishes a staged executable and its legacy
// source fingerprint and versioned build receipt as one rollback-safe bundle.
// All three staged files must already exist beside stagedBinary.
func PublishExecutableBuildBundle(stagedBinary, destination string) error {
	return PublishExecutableBuildBundleContext(context.Background(), stagedBinary, destination)
}

// PublishExecutableBuildBundleContext serializes publication by destination
// across processes and rolls back the complete prior executable bundle if any
// replacement fails.
func PublishExecutableBuildBundleContext(ctx context.Context, stagedBinary, destination string) error {
	return publishExecutableBundleFilesContext(ctx, destination, []string{
		stagedBinary,
		stagedBinary + ".fp",
		VersionedBuildReceiptPath(stagedBinary),
	})
}

func publishExecutableBundleFilesContext(ctx context.Context, destination string, stagedFiles []string) error {
	if ctx == nil {
		return errors.New("executable bundle publication context is required")
	}
	if len(stagedFiles) != 3 {
		return errors.New("executable bundle publication requires binary, fingerprint, and context receipt slots")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve executable bundle destination: %w", err)
	}
	destination = filepath.Clean(destination)
	lockDestination, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return fmt.Errorf("resolve executable bundle lock destination: %w", err)
	}
	destinationKey := sha256.Sum256([]byte(lockDestination))
	lockKey := "executable-bundle:" + hex.EncodeToString(destinationKey[:])
	release, err := artifactlock.AcquireWithPathContext(ctx, lockKey, func(string) (string, error) {
		return filepath.Join(filepath.Dir(lockDestination), ".vrooli-bundle-"+hex.EncodeToString(destinationKey[:])+".lock"), nil
	})
	if err != nil {
		return fmt.Errorf("lock executable bundle destination: %w", err)
	}
	defer release()
	return publishExecutableBundleFilesTransaction(stagedFiles, lockDestination)
}

// RecoverExecutableBuildBundleContext completes or rolls back a prior
// interrupted executable-bundle transaction before callers trust its embedded
// or sidecar freshness signals.
func RecoverExecutableBuildBundleContext(ctx context.Context, destination string, coordinatorUpdate ...RootUpdateResult) (bool, error) {
	if ctx == nil {
		return false, errors.New("executable bundle recovery context is required")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return false, fmt.Errorf("resolve executable bundle recovery destination: %w", err)
	}
	destination = filepath.Clean(destination)
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return false, fmt.Errorf("resolve executable bundle recovery lock destination: %w", err)
	}
	destinationKey := sha256.Sum256([]byte(canonical))
	lockKey := "executable-bundle:" + hex.EncodeToString(destinationKey[:])
	release, err := artifactlock.AcquireWithPathContext(ctx, lockKey, func(string) (string, error) {
		return filepath.Join(filepath.Dir(canonical), ".vrooli-bundle-"+hex.EncodeToString(destinationKey[:])+".lock"), nil
	})
	if err != nil {
		return false, fmt.Errorf("lock executable bundle recovery: %w", err)
	}
	defer release()
	var update *RootUpdateResult
	if len(coordinatorUpdate) > 1 {
		return false, errors.New("executable bundle recovery accepts at most one coordinator identity")
	}
	if len(coordinatorUpdate) == 1 {
		update = &coordinatorUpdate[0]
	}
	restoreJournalPath, err := enrolledBundleRestoreJournalPath(canonical)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(restoreJournalPath); err == nil {
		if err := syncDirectory(filepath.Dir(canonical)); err != nil {
			return false, fmt.Errorf("confirm prior-bundle restore journal durability before recovery: %w", err)
		}
		return recoverEnrolledBundleRestoreIntent(canonical, update)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("inspect enrolled prior-bundle restore journal: %w", err)
	}
	journalPath, err := executableBundleJournalPath(canonical)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(journalPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("inspect executable bundle recovery journal: %w", err)
	}
	if err := syncDirectory(filepath.Dir(canonical)); err != nil {
		return false, fmt.Errorf("confirm executable bundle directory durability before recovery: %w", err)
	}
	if update != nil {
		cleaned, cleanupErr := cleanupCommittedBundleJournalForCoordinatorCandidate(canonical, journalPath, *update)
		if cleanupErr != nil {
			return false, cleanupErr
		}
		if cleaned {
			return false, nil
		}
		return false, UnboundEnrolledBundleTransactionError{Destination: canonical}
	}
	return recoverExecutableBundleJournalWithCoordinator(canonical, journalPath, nil)
}

func canonicalizeDestinationParent(destination string) (string, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return "", fmt.Errorf("resolve destination parent %s: %w", filepath.Dir(destination), err)
	}
	return filepath.Clean(filepath.Join(parent, filepath.Base(destination))), nil
}

func publishExecutableBuildBundle(stagedBinary, destination string) error {
	return publishExecutableBundleFilesTransaction([]string{
		stagedBinary,
		stagedBinary + ".fp",
		VersionedBuildReceiptPath(stagedBinary),
	}, destination)
}
