package buildinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
)

func mutateEnrolledBundleRestoreJournal(ctx context.Context, destination string, update RootUpdateResult, mutate func(string, *enrolledBundleRestoreJournal) error) error {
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
	if err != nil {
		return err
	}
	if journal.CoordinatorID != update.ID || journal.CandidateSHA != update.CandidateSHA {
		return fmt.Errorf("prior-bundle restore intent does not match coordinator update %s", update.ID)
	}
	return mutate(path, &journal)
}

func readEnrolledBundleRestoreJournal(path, destination string) (enrolledBundleRestoreJournal, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return enrolledBundleRestoreJournal{}, err
	}
	if len(data) > 64<<10 {
		return enrolledBundleRestoreJournal{}, errors.New("enrolled bundle restore journal exceeds size limit")
	}
	var journal enrolledBundleRestoreJournal
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return journal, fmt.Errorf("decode enrolled bundle restore journal: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return journal, errors.New("enrolled bundle restore journal has trailing content")
	}
	if err := validateEnrolledBundleRestoreJournal(journal, destination); err != nil {
		return journal, err
	}
	return journal, nil
}

func validateEnrolledBundleRestoreJournal(journal enrolledBundleRestoreJournal, destination string) error {
	versionValid := journal.Version == enrolledBundleRestoreJournalVersion || journal.Version == legacyEnrolledBundleRestoreJournalVersion
	if !versionValid || journal.Destination != destination || !isSHA256(journal.CandidateSHA) || !filepath.IsAbs(journal.SnapshotDir) || len(journal.Files) != 3 {
		return errors.New("enrolled bundle restore journal identity is invalid")
	}
	if filepath.Dir(journal.SnapshotDir) != filepath.Dir(destination) || !strings.HasPrefix(filepath.Base(journal.SnapshotDir), ".vrooli-prior-bundle-") {
		return errors.New("enrolled bundle restore snapshot is outside the destination's managed snapshot directory")
	}
	if journal.Phase == "awaiting_coordinator" {
		if journal.Version != enrolledBundleRestoreJournalVersion {
			return errors.New("legacy enrolled restore journal cannot await coordinator binding")
		}
	} else if journal.Phase != "abandoned" && strings.TrimSpace(journal.CoordinatorID) == "" {
		return errors.New("enrolled bundle restore journal lacks coordinator identity")
	}
	if journal.Phase != "awaiting_coordinator" && journal.Phase != "awaiting_receipts" && journal.Phase != "coordinator_confirmed" && journal.Phase != "restoring" && journal.Phase != "committed" && journal.Phase != "abandoned" {
		return fmt.Errorf("enrolled bundle restore journal phase %q is invalid", journal.Phase)
	}
	wantDestinations := []string{destination, destination + ".fp", VersionedBuildReceiptPath(destination)}
	for index, file := range journal.Files {
		if filepath.Clean(file.Destination) != wantDestinations[index] {
			return fmt.Errorf("enrolled bundle restore file %d destination is invalid", index)
		}
		if file.SnapshotPath == "" {
			if file.Digest != "" || file.Mode != 0 {
				return fmt.Errorf("absent enrolled prior bundle slot %d has file metadata", index)
			}
			continue
		}
		relative, err := filepath.Rel(journal.SnapshotDir, file.SnapshotPath)
		if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || !isSHA256(file.Digest) || file.Mode == 0 {
			return fmt.Errorf("enrolled bundle restore file %d snapshot identity is invalid", index)
		}
	}
	return nil
}

func writeEnrolledBundleRestoreJournal(path string, journal enrolledBundleRestoreJournal) error {
	data, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	return config.WriteOwnedFileAtomicLocked(path, data, 0o600)
}

func cleanupEnrolledBundleRestoreJournal(path string, journal enrolledBundleRestoreJournal) error {
	if journal.Phase != "committed" && journal.Phase != "abandoned" {
		return errors.New("cannot clean an uncommitted enrolled bundle restore journal")
	}
	if err := os.RemoveAll(journal.SnapshotDir); err != nil {
		return fmt.Errorf("remove saved prior executable bundle %s: %w", journal.SnapshotDir, err)
	}
	if err := syncDirectory(filepath.Dir(journal.SnapshotDir)); err != nil {
		return fmt.Errorf("sync saved prior executable bundle cleanup: %w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove terminal enrolled bundle restore journal: %w", err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("sync terminal enrolled bundle restore journal removal: %w", err)
	}
	return distributionPublishCheckpoint("enrolled-bundle-restore-finalized")
}

func clearSupersededGenericBundleJournal(destination string) error {
	path, err := executableBundleJournalPath(destination)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal executableBundleJournal
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return fmt.Errorf("decode superseded executable bundle journal: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("superseded executable bundle journal has trailing content")
	}
	if err := validateExecutableBundleJournal(journal, destination); err != nil {
		return err
	}
	if journal.CoordinatorRollbackRequired {
		return UnboundEnrolledBundleTransactionError{Destination: destination}
	}
	for _, file := range journal.Files {
		if err := os.Remove(file.Backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove superseded executable bundle backup %s: %w", file.Backup, err)
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove superseded executable bundle journal: %w", err)
	}
	return syncDirectory(filepath.Dir(path))
}

func rejectPendingEnrolledBundleRestore(destination string) error {
	path, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		return err
	}
	journal, err := readEnrolledBundleRestoreJournal(path, destination)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if journal.Phase == "committed" || journal.Phase == "abandoned" {
		return cleanupEnrolledBundleRestoreJournal(path, journal)
	}
	return EnrolledBundleRestorePendingError{Destination: destination, CoordinatorID: journal.CoordinatorID, CandidateSHA: journal.CandidateSHA}
}

func acquireRootBundleWorkflowForUpdate(ctx context.Context, home, executable string, update RootUpdateResult, verify func(context.Context, string, string, RootUpdateResult) error) (func(), error) {
	release, err := AcquireRootBundleWorkflow(ctx, home)
	if err != nil {
		return nil, fmt.Errorf("lock enrolled root bundle workflow: %w", err)
	}
	if verify == nil {
		release()
		return nil, errors.New("enrolled root update verifier is required")
	}
	if err := verify(ctx, home, executable, update); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func verifyCurrentEnrolledRootUpdate(ctx context.Context, home, executable string, update RootUpdateResult) error {
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return err
	}
	current, exists, err := store.Current()
	if err != nil {
		return err
	}
	if !exists || current.ID != update.ID || current.CandidateSHA != update.CandidateSHA || current.Phase != coreactivation.Verified {
		return fmt.Errorf("enrolled root update %s is no longer the current verified operation; preserving the newer bundle", update.ID)
	}
	digest, err := fileSHA256(executable)
	if err != nil {
		return err
	}
	if digest != update.CandidateSHA {
		return fmt.Errorf("installed root executable no longer matches update %s; preserving its current bundle", update.ID)
	}
	return nil
}

func lockExecutableBundleContext(ctx context.Context, canonical string) (func(), error) {
	key := sha256.Sum256([]byte(canonical))
	lockKey := "executable-bundle:" + hex.EncodeToString(key[:])
	return artifactlock.AcquireWithPathContext(ctx, lockKey, func(string) (string, error) {
		return filepath.Join(filepath.Dir(canonical), ".vrooli-bundle-"+hex.EncodeToString(key[:])+".lock"), nil
	})
}
