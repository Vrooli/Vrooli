package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const enrolledBundleRestoreJournalVersion = 2

var verifyEnrolledRootUpdateFn = verifyCurrentEnrolledRootUpdate

type enrolledBundleRestoreJournal struct {
	Version       int                         `json:"version"`
	Destination   string                      `json:"destination"`
	Phase         string                      `json:"phase"`
	CoordinatorID string                      `json:"coordinator_id"`
	CandidateSHA  string                      `json:"candidate_sha256"`
	SnapshotDir   string                      `json:"snapshot_dir"`
	Files         []enrolledBundleRestoreFile `json:"files"`
}

type enrolledBundleRestoreFile struct {
	SnapshotPath string `json:"snapshot_path,omitempty"`
	Destination  string `json:"destination"`
	Digest       string `json:"sha256,omitempty"`
	Mode         uint32 `json:"mode,omitempty"`
}

type EnrolledBundleRestorePendingError struct {
	Destination   string
	CoordinatorID string
	CandidateSHA  string
}

func (e EnrolledBundleRestorePendingError) Error() string {
	if e.CoordinatorID == "" {
		return fmt.Sprintf("enrolled executable bundle %s has a durable pre-handoff restore intent for candidate %s; retry root refresh to reconcile it", e.Destination, e.CandidateSHA)
	}
	return fmt.Sprintf("enrolled executable bundle %s has pending prior-bundle restoration for update %s", e.Destination, e.CoordinatorID)
}

type UnboundEnrolledBundleTransactionError struct {
	Destination string
}

func (e UnboundEnrolledBundleTransactionError) Error() string {
	return fmt.Sprintf("interrupted enrolled executable bundle transaction at %s lacks a durable prior-bundle restore intent; preserving its journal for owner recovery", e.Destination)
}

func enrolledBundleRestoreJournalPath(destination string) (string, error) {
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(canonical), ".vrooli-bundle-"+bundleDestinationKey(canonical)+".restore.journal"), nil
}

// BeginEnrolledBundleRestoreIntent durably binds a verified coordinator update
// to the exact saved bundle that must be restored if companion publication
// cannot commit. The caller must hold the root bundle workflow lock.
func BeginEnrolledBundleRestoreIntent(ctx context.Context, destination, snapshotDir string, snapshotFiles []string, update RootUpdateResult) error {
	if ctx == nil || strings.TrimSpace(update.ID) == "" || !isSHA256(update.CandidateSHA) {
		return errors.New("enrolled bundle restore intent requires context and exact coordinator identity")
	}
	return beginEnrolledBundleRestoreIntent(ctx, destination, snapshotDir, snapshotFiles, update.CandidateSHA, update.ID, "awaiting_receipts")
}

// BeginEnrolledBundleRestoreCandidateIntent durably saves the prior bundle
// before an enrolled coordinator request. Admission later binds the exact
// returned update ID under the workflow lock.
func BeginEnrolledBundleRestoreCandidateIntent(ctx context.Context, destination, snapshotDir string, snapshotFiles []string, candidateSHA string) error {
	if ctx == nil || !isSHA256(candidateSHA) {
		return errors.New("pre-handoff restore intent requires context and candidate SHA-256")
	}
	return beginEnrolledBundleRestoreIntent(ctx, destination, snapshotDir, snapshotFiles, candidateSHA, "", "awaiting_coordinator")
}

func beginEnrolledBundleRestoreIntent(ctx context.Context, destination, snapshotDir string, snapshotFiles []string, candidateSHA, coordinatorID, phase string) error {
	if len(snapshotFiles) != 3 {
		return errors.New("enrolled bundle restore intent requires three saved bundle slots")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	destination = filepath.Clean(destination)
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return err
	}
	release, err := lockExecutableBundleContext(ctx, canonical)
	if err != nil {
		return err
	}
	defer release()
	if err := rejectPendingEnrolledBundleRestore(canonical); err != nil {
		return err
	}
	genericJournal, err := executableBundleJournalPath(canonical)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(genericJournal); err == nil {
		cleaned, cleanupErr := cleanupCommittedBundleJournalForCoordinatorCandidate(canonical, genericJournal, RootUpdateResult{ID: coordinatorID, CandidateSHA: candidateSHA})
		if cleanupErr != nil {
			return cleanupErr
		}
		if !cleaned {
			return UnboundEnrolledBundleTransactionError{Destination: canonical}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect generic bundle transaction before enrolled restore intent: %w", err)
	}
	journalPath, err := enrolledBundleRestoreJournalPath(canonical)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(journalPath); err == nil {
		return EnrolledBundleRestorePendingError{Destination: canonical}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect prior enrolled bundle restore intent: %w", err)
	}
	snapshotDir, err = filepath.Abs(snapshotDir)
	if err != nil {
		return err
	}
	snapshotDir, err = filepath.EvalSymlinks(snapshotDir)
	if err != nil {
		return fmt.Errorf("resolve saved prior executable bundle snapshot: %w", err)
	}
	journal := enrolledBundleRestoreJournal{
		Version:       enrolledBundleRestoreJournalVersion,
		Destination:   canonical,
		Phase:         phase,
		CoordinatorID: coordinatorID,
		CandidateSHA:  candidateSHA,
		SnapshotDir:   filepath.Clean(snapshotDir),
		Files:         make([]enrolledBundleRestoreFile, 3),
	}
	wantDestinations := []string{canonical, canonical + ".fp", VersionedBuildReceiptPath(canonical)}
	for index, source := range snapshotFiles {
		file := enrolledBundleRestoreFile{Destination: wantDestinations[index]}
		if source != "" {
			absolute, err := filepath.Abs(source)
			if err != nil {
				return err
			}
			absolute, err = filepath.EvalSymlinks(absolute)
			if err != nil {
				return fmt.Errorf("resolve saved bundle file %s: %w", absolute, err)
			}
			absolute = filepath.Clean(absolute)
			relative, err := filepath.Rel(journal.SnapshotDir, absolute)
			if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return fmt.Errorf("saved bundle file %s is outside snapshot directory %s", absolute, journal.SnapshotDir)
			}
			info, err := os.Lstat(absolute)
			if err != nil {
				return fmt.Errorf("inspect saved bundle file %s: %w", absolute, err)
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("saved bundle file %s is not regular", absolute)
			}
			file.SnapshotPath = absolute
			file.Mode = uint32(info.Mode().Perm())
			file.Digest, err = fileSHA256(absolute)
			if err != nil {
				return fmt.Errorf("fingerprint saved bundle file %s: %w", absolute, err)
			}
		}
		journal.Files[index] = file
	}
	if err := syncDirectory(journal.SnapshotDir); err != nil {
		return fmt.Errorf("sync prior executable bundle snapshot: %w", err)
	}
	if err := syncDirectory(filepath.Dir(journal.SnapshotDir)); err != nil {
		return fmt.Errorf("sync prior executable bundle snapshot parent: %w", err)
	}
	if err := writeEnrolledBundleRestoreJournal(journalPath, journal); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Dir(journalPath)); err != nil {
		return fmt.Errorf("sync enrolled prior-bundle restore intent: %w", err)
	}
	return distributionPublishCheckpoint("prior-bundle-restore-intent-durable")
}

// GuardRootBundleRestoreWorkflow refuses a new rebaseline while the enrolled
// root has a pending saved-prior restore. Callers must hold the root bundle
// workflow lock so a restore cannot be created between this check and admission.
func GuardRootBundleRestoreWorkflow(ctx context.Context, destination string) error {
	return GuardRootBundleRestoreWorkflowForCandidate(ctx, destination, "")
}

// GuardRootBundleRestoreWorkflowForCandidate admits only the exact candidate
// named by an unbound pre-handoff intent. All other mutations remain blocked.
func GuardRootBundleRestoreWorkflowForCandidate(ctx context.Context, destination, candidateSHA string) error {
	return guardRootBundleRestore(ctx, destination, candidateSHA, true)
}

func guardRootBundleRestore(ctx context.Context, destination, candidateSHA string, retire bool) error {
	if ctx == nil {
		return errors.New("root bundle restore guard context is required")
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	canonical, err := canonicalizeDestinationParent(filepath.Clean(absolute))
	if errors.Is(err, os.ErrNotExist) {
		// A restore journal is adjacent to the executable. If its parent does not
		// exist, there can be no pending journal for this destination yet.
		return nil
	}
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
	if journal.Phase == "committed" || journal.Phase == "abandoned" {
		if !retire {
			return nil
		}
		return cleanupEnrolledBundleRestoreJournal(path, journal)
	}
	if journal.Phase == "awaiting_coordinator" && journal.CoordinatorID == "" && isSHA256(candidateSHA) && candidateSHA == journal.CandidateSHA {
		return nil
	}
	return EnrolledBundleRestorePendingError{Destination: canonical, CoordinatorID: journal.CoordinatorID, CandidateSHA: journal.CandidateSHA}
}

// BindEnrolledBundleRestoreIntent records the coordinator identity for a
// pre-handoff restore intent. Callers must hold the root workflow lock and
// verify the matching current candidate before binding.
func BindEnrolledBundleRestoreIntent(ctx context.Context, destination string, update RootUpdateResult) error {
	if ctx == nil || strings.TrimSpace(update.ID) == "" || !isSHA256(update.CandidateSHA) {
		return errors.New("enrolled restore binding requires context and exact coordinator identity")
	}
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
	return bindEnrolledBundleRestoreJournal(path, &journal, update)
}

func bindEnrolledBundleRestoreJournal(path string, journal *enrolledBundleRestoreJournal, update RootUpdateResult) error {
	if journal.CandidateSHA != update.CandidateSHA {
		return fmt.Errorf("pre-handoff restore candidate does not match coordinator update %s", update.ID)
	}
	if journal.Phase != "awaiting_coordinator" {
		if journal.CoordinatorID == update.ID && journal.Phase != "abandoned" {
			return nil
		}
		return fmt.Errorf("restore intent phase %q cannot bind coordinator update %s", journal.Phase, update.ID)
	}
	if journal.CoordinatorID != "" && journal.CoordinatorID != update.ID {
		return fmt.Errorf("pre-handoff restore intent is already bound to coordinator update %s", journal.CoordinatorID)
	}
	journal.CoordinatorID = update.ID
	journal.Phase = "awaiting_receipts"
	if err := writeEnrolledBundleRestoreJournal(path, *journal); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("sync bound enrolled prior-bundle restore intent: %w", err)
	}
	return distributionPublishCheckpoint("enrolled-bundle-restore-coordinator-bound")
}
