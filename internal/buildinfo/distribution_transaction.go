package buildinfo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
)

const executableBundleJournalVersion = 3

// UnsupportedExecutableBundleDurabilityError reports that the destination
// filesystem/platform cannot provide the directory flush required to claim
// crash-recoverable publication.
type UnsupportedExecutableBundleDurabilityError struct {
	Directory string
	Cause     error
}

func (e UnsupportedExecutableBundleDurabilityError) Error() string {
	return fmt.Sprintf("crash-recoverable executable bundle publication is unsupported for directory %s: directory metadata could not be flushed: %v", e.Directory, e.Cause)
}

func (e UnsupportedExecutableBundleDurabilityError) Unwrap() error { return e.Cause }

type executableBundleJournal struct {
	Version                     int                           `json:"version"`
	Destination                 string                        `json:"destination"`
	Phase                       string                        `json:"phase"`
	Files                       []executableBundleJournalFile `json:"files"`
	CoordinatorRollbackRequired bool                          `json:"coordinator_rollback_required,omitempty"`
	CoordinatorID               string                        `json:"coordinator_id,omitempty"`
	CandidateSHA                string                        `json:"candidate_sha256,omitempty"`
	RollbackFromPhase           string                        `json:"rollback_from_phase,omitempty"`
	DiskRestored                bool                          `json:"disk_restored,omitempty"`
}

type executableBundleJournalFile struct {
	Staged      string `json:"staged"`
	Destination string `json:"destination"`
	Backup      string `json:"backup"`
	HadPrior    bool   `json:"had_prior"`
	PriorDigest string `json:"prior_digest,omitempty"`
}

// distributionPublishCheckpoint is a fault-injection seam. Returning an error
// models abrupt process loss: the journal is intentionally left for recovery.
var (
	distributionPublishCheckpoint = func(string) error { return nil }
	syncDirectory                 = syncExecutableBundleDirectory
)

func publishExecutableBundleFilesTransaction(stagedFiles []string, destination string) error {
	if err := syncDirectory(filepath.Dir(destination)); err != nil {
		return fmt.Errorf("confirm executable bundle directory durability before recovery: %w", err)
	}
	if err := rejectPendingEnrolledBundleRestore(destination); err != nil {
		return fmt.Errorf("recover enrolled prior-bundle restoration before publication: %w", err)
	}
	journalPath, err := executableBundleJournalPath(destination)
	if err != nil {
		return err
	}
	if err := recoverExecutableBundleJournal(destination, journalPath); err != nil {
		return fmt.Errorf("recover interrupted executable bundle publication: %w", err)
	}
	journal := executableBundleJournal{
		Version: executableBundleJournalVersion, Destination: destination, Phase: "backing_up",
		Files: []executableBundleJournalFile{
			{Staged: stagedFiles[0], Destination: destination},
			{Staged: stagedFiles[1], Destination: destination + ".fp"},
			{Staged: stagedFiles[2], Destination: VersionedBuildReceiptPath(destination)},
		},
	}
	for index := range journal.Files {
		file := &journal.Files[index]
		if file.Staged != "" {
			if info, err := os.Lstat(file.Staged); err != nil {
				return fmt.Errorf("inspect staged executable bundle file %s: %w", file.Staged, err)
			} else if !info.Mode().IsRegular() {
				return fmt.Errorf("staged executable bundle file %s is not a regular file", file.Staged)
			}
		}
		backup, err := os.CreateTemp(filepath.Dir(destination), ".vrooli-distribution-backup-*")
		if err != nil {
			cleanupJournalBackups(journal.Files)
			return fmt.Errorf("reserve prior artifact backup: %w", err)
		}
		file.Backup = backup.Name()
		if err := backup.Close(); err != nil {
			_ = os.Remove(backup.Name())
			cleanupJournalBackups(journal.Files)
			return fmt.Errorf("close prior artifact backup: %w", err)
		}
		if err := os.Remove(backup.Name()); err != nil {
			cleanupJournalBackups(journal.Files)
			return fmt.Errorf("prepare prior artifact backup: %w", err)
		}
		if _, err := os.Lstat(file.Destination); err == nil {
			file.HadPrior = true
			file.PriorDigest, err = fileSHA256(file.Destination)
			if err != nil {
				cleanupJournalBackups(journal.Files)
				return fmt.Errorf("fingerprint prior artifact %s: %w", file.Destination, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			cleanupJournalBackups(journal.Files)
			return fmt.Errorf("inspect prior artifact %s: %w", file.Destination, err)
		}
	}
	if err := writeExecutableBundleJournal(journalPath, journal); err != nil {
		cleanupJournalBackups(journal.Files)
		return fmt.Errorf("write executable bundle journal: %w", err)
	}
	if err := syncDirectory(filepath.Dir(journalPath)); err != nil {
		_ = os.Remove(journalPath)
		cleanupJournalBackups(journal.Files)
		return fmt.Errorf("sync executable bundle journal before mutation: %w", err)
	}
	for index := range journal.Files {
		file := &journal.Files[index]
		if !file.HadPrior {
			continue
		}
		if err := os.Rename(file.Destination, file.Backup); err != nil {
			return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("backup prior artifact %s: %w", file.Destination, err))
		}
		if err := syncDirectory(filepath.Dir(destination)); err != nil {
			return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("sync prior artifact backup directory: %w", err))
		}
		if err := distributionPublishCheckpoint(fmt.Sprintf("backup:%d", index)); err != nil {
			return fmt.Errorf("executable bundle publication interrupted after backup %d: %w", index, err)
		}
	}
	journal.Phase = "publishing"
	if err := writeExecutableBundleJournal(journalPath, journal); err != nil {
		return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("record executable bundle publication phase: %w", err))
	}
	if err := syncDirectory(filepath.Dir(journalPath)); err != nil {
		return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("sync executable bundle publication phase before mutation: %w", err))
	}
	if err := distributionPublishCheckpoint("publishing-phase-durable"); err != nil {
		return fmt.Errorf("executable bundle publication interrupted after durable publication phase: %w", err)
	}
	for index := range journal.Files {
		file := &journal.Files[index]
		if file.Staged == "" {
			if err := removeAnyPath(file.Destination); err != nil {
				return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("remove absent prior bundle slot %s: %w", file.Destination, err))
			}
		} else if err := distributionPublishFile(file.Staged, file.Destination); err != nil {
			return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("publish %s: %w", file.Destination, err))
		}
		if err := syncDirectory(filepath.Dir(destination)); err != nil {
			return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("sync published executable bundle directory: %w", err))
		}
		if err := distributionPublishCheckpoint(fmt.Sprintf("publish:%d", index)); err != nil {
			return fmt.Errorf("executable bundle publication interrupted after file %d: %w", index, err)
		}
	}
	journal.Phase = "committed"
	if err := writeExecutableBundleJournal(journalPath, journal); err != nil {
		return failExecutableBundlePublication(journalPath, &journal, fmt.Errorf("record committed executable bundle: %w", err))
	}
	if err := syncDirectory(filepath.Dir(journalPath)); err != nil {
		return fmt.Errorf("sync committed executable bundle journal; retained recovery journal %s and prior backups: %w", journalPath, err)
	}
	if err := distributionPublishCheckpoint("commit-durable"); err != nil {
		return fmt.Errorf("executable bundle publication interrupted after durable commit marker: %w", err)
	}
	if err := cleanupCommittedExecutableBundle(journalPath, journal.Files); err != nil {
		// The new bundle is committed. Leave the committed journal so the next
		// publisher can finish cleanup without rolling back a valid artifact.
		return nil
	}
	return nil
}

func executableBundleJournalPath(destination string) (string, error) {
	canonical, err := canonicalizeDestinationParent(destination)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(canonical), ".vrooli-bundle-"+bundleDestinationKey(canonical)+".journal"), nil
}

func bundleDestinationKey(destination string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(destination)))
	return hex.EncodeToString(sum[:])
}

func writeExecutableBundleJournal(path string, journal executableBundleJournal) error {
	data, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	return config.WriteOwnedFileAtomicLocked(path, data, 0o600)
}

func recoverExecutableBundleJournal(destination, path string) error {
	_, err := recoverExecutableBundleJournalWithResult(destination, path)
	return err
}

func recoverExecutableBundleJournalWithResult(destination, path string) (bool, error) {
	return recoverExecutableBundleJournalWithCoordinator(destination, path, nil)
}

func recoverExecutableBundleJournalWithCoordinator(destination, path string, update *RootUpdateResult) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(data) > 64<<10 {
		return false, fmt.Errorf("journal exceeds size limit")
	}
	var journal executableBundleJournal
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return false, fmt.Errorf("decode journal: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return false, fmt.Errorf("journal has trailing content")
	}
	if err := validateExecutableBundleJournal(journal, destination); err != nil {
		return false, err
	}
	if journal.CoordinatorRollbackRequired {
		return false, UnboundEnrolledBundleTransactionError{Destination: destination}
	}
	if update != nil {
		return false, UnboundEnrolledBundleTransactionError{Destination: destination}
	}
	if journal.Phase == "committed" {
		return false, cleanupCommittedExecutableBundle(path, journal.Files)
	}
	if journal.Phase == "rolled_back" {
		return true, cleanupCommittedExecutableBundle(path, journal.Files)
	}
	if err := rollbackExecutableBundleJournal(journal); err != nil {
		return false, err
	}
	journal.Phase = "rolled_back"
	if err := writeExecutableBundleJournal(path, journal); err != nil {
		return false, fmt.Errorf("record completed bundle rollback: %w", err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return false, fmt.Errorf("sync completed bundle rollback journal: %w", err)
	}
	cleanupJournalBackups(journal.Files)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("remove recovered journal: %w", err)
	}
	return true, syncDirectory(filepath.Dir(path))
}

func cleanupCommittedBundleJournalForCoordinatorCandidate(destination, path string, update RootUpdateResult) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var journal executableBundleJournal
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return false, fmt.Errorf("decode executable bundle journal: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return false, errors.New("executable bundle journal has trailing content")
	}
	if err := validateExecutableBundleJournal(journal, destination); err != nil {
		return false, err
	}
	if journal.Phase != "committed" {
		return false, UnboundEnrolledBundleTransactionError{Destination: destination}
	}
	digest, err := fileSHA256(destination)
	if err != nil || digest != update.CandidateSHA {
		return false, UnboundEnrolledBundleTransactionError{Destination: destination}
	}
	if err := cleanupCommittedExecutableBundle(path, journal.Files); err != nil {
		return false, err
	}
	return true, nil
}

func validateExecutableBundleJournal(journal executableBundleJournal, destination string) error {
	if (journal.Version < 1 || journal.Version > executableBundleJournalVersion) || journal.Destination != destination || len(journal.Files) != 3 {
		return fmt.Errorf("journal identity or version is invalid")
	}
	if journal.Phase != "backing_up" && journal.Phase != "publishing" && journal.Phase != "committed" && journal.Phase != "rolled_back" && journal.Phase != "coordinator_rollback_required" {
		return fmt.Errorf("journal phase %q is invalid", journal.Phase)
	}
	if journal.CoordinatorRollbackRequired || journal.Phase == "coordinator_rollback_required" || journal.CoordinatorID != "" || journal.CandidateSHA != "" || journal.RollbackFromPhase != "" || journal.DiskRestored {
		return fmt.Errorf("journal has coordinator recovery fields without a pending rollback")
	}
	wantDestinations := []string{destination, destination + ".fp", VersionedBuildReceiptPath(destination)}
	for index, file := range journal.Files {
		if filepath.Clean(file.Destination) != wantDestinations[index] || filepath.Dir(file.Backup) != filepath.Dir(destination) || !strings.HasPrefix(filepath.Base(file.Backup), ".vrooli-distribution-backup-") {
			return fmt.Errorf("journal file %d paths are invalid", index)
		}
		if (file.HadPrior && !isSHA256(file.PriorDigest)) || (!file.HadPrior && file.PriorDigest != "") {
			return fmt.Errorf("journal file %d prior identity is invalid", index)
		}
	}
	return nil
}

func rollbackExecutableBundleJournal(journal executableBundleJournal) error {
	var failures []string
	for index := len(journal.Files) - 1; index >= 0; index-- {
		file := journal.Files[index]
		backupExists := false
		if _, err := os.Lstat(file.Backup); err == nil {
			backupExists = true
		} else if !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, fmt.Sprintf("inspect backup %s: %v", file.Backup, err))
			continue
		}
		if file.HadPrior {
			if !backupExists {
				digest, digestErr := fileSHA256(file.Destination)
				if digestErr == nil && digest == file.PriorDigest {
					continue
				}
				failures = append(failures, fmt.Sprintf("prior artifact %s has no recoverable backup at %s", file.Destination, file.Backup))
				continue
			}
			if err := removeAnyPath(file.Destination); err != nil {
				failures = append(failures, fmt.Sprintf("remove incomplete artifact %s: %v (prior backup: %s)", file.Destination, err, file.Backup))
				continue
			}
			if err := os.Rename(file.Backup, file.Destination); err != nil {
				failures = append(failures, fmt.Sprintf("restore prior artifact %s from %s: %v", file.Destination, file.Backup, err))
			}
			continue
		}
		if journal.Phase == "publishing" || journal.Phase == "committed" {
			if err := removeAnyPath(file.Destination); err != nil {
				failures = append(failures, fmt.Sprintf("remove new artifact %s: %v", file.Destination, err))
			}
		}
	}
	if len(failures) > 0 {
		var backups []string
		for _, file := range journal.Files {
			if _, err := os.Lstat(file.Backup); err == nil {
				backups = append(backups, file.Backup)
			}
		}
		return fmt.Errorf("rollback failed: %s; retained prior artifacts: %s", strings.Join(failures, "; "), strings.Join(backups, ", "))
	}
	return syncDirectory(filepath.Dir(journal.Destination))
}

func failExecutableBundlePublication(journalPath string, journal *executableBundleJournal, actionErr error) error {
	if err := rollbackExecutableBundleJournal(*journal); err != nil {
		return fmt.Errorf("%w (rollback also failed: %v; recovery journal: %s)", actionErr, err, journalPath)
	}
	journal.Phase = "rolled_back"
	if err := writeExecutableBundleJournal(journalPath, *journal); err != nil {
		return fmt.Errorf("%w (rollback completed but journal finalization failed at %s: %v)", actionErr, journalPath, err)
	}
	cleanupJournalBackups(journal.Files)
	if err := os.Remove(journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w (remove completed rollback journal %s: %v)", actionErr, journalPath, err)
	}
	return actionErr
}

func cleanupCommittedExecutableBundle(journalPath string, files []executableBundleJournalFile) error {
	for _, file := range files {
		if err := os.Remove(file.Backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Remove(journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDirectory(filepath.Dir(journalPath))
}

func cleanupJournalBackups(files []executableBundleJournalFile) {
	for _, file := range files {
		_ = os.Remove(file.Backup)
	}
}

func removeAnyPath(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func syncExecutableBundleDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return UnsupportedExecutableBundleDurabilityError{
			Directory: path,
			Cause:     errors.New("no verified Windows directory-metadata flush primitive is available"),
		}
	}
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
