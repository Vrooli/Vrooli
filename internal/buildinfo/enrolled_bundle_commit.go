package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func commitEnrolledBundleRestoreIntent(ctx context.Context, destination string, update RootUpdateResult, candidate string) error {
	return mutateEnrolledBundleRestoreJournal(ctx, destination, update, func(path string, journal *enrolledBundleRestoreJournal) error {
		digest, err := fileSHA256(destination)
		if err != nil || digest != update.CandidateSHA {
			return fmt.Errorf("installed executable no longer matches coordinator candidate %s", update.ID)
		}
		if journal.Phase != "awaiting_receipts" {
			return fmt.Errorf("cannot commit enrolled root bundle in phase %q", journal.Phase)
		}
		if err := verifyCandidateReceiptFiles(candidate, destination); err != nil {
			return err
		}
		if err := clearSupersededGenericBundleJournal(journal.Destination); err != nil {
			return fmt.Errorf("clear superseded executable bundle transaction after candidate verification: %w", err)
		}
		journal.Phase = "committed"
		if err := writeEnrolledBundleRestoreJournal(path, *journal); err != nil {
			return fmt.Errorf("record committed enrolled root bundle: %w", err)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return fmt.Errorf("sync committed enrolled root bundle: %w", err)
		}
		if err := distributionPublishCheckpoint("enrolled-root-bundle-commit-durable"); err != nil {
			return err
		}
		return cleanupEnrolledBundleRestoreJournal(path, *journal)
	})
}

func publishEnrolledCandidateReceipts(ctx context.Context, candidate, destination string, update RootUpdateResult) error {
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
	if journal.Phase != "awaiting_receipts" || journal.CoordinatorID != update.ID || journal.CandidateSHA != update.CandidateSHA {
		return fmt.Errorf("candidate receipt publication does not match pending enrolled update %s", update.ID)
	}
	digest, err := fileSHA256(canonical)
	if err != nil || digest != update.CandidateSHA {
		return fmt.Errorf("installed executable does not match enrolled candidate %s", update.ID)
	}
	for _, suffix := range []string{".fp", ".build.json"} {
		source := candidate + suffix
		target := destination + suffix
		if _, err := os.Lstat(source); errors.Is(err, os.ErrNotExist) {
			if err := removeAnyPath(target); err != nil {
				return fmt.Errorf("remove absent candidate receipt %s: %w", target, err)
			}
		} else if err != nil {
			return fmt.Errorf("inspect candidate receipt %s: %w", source, err)
		} else {
			if err := distributionPublishFile(source, target); err != nil {
				return fmt.Errorf("publish candidate receipt %s: %w", target, err)
			}
		}
		if err := syncDirectory(filepath.Dir(target)); err != nil {
			return fmt.Errorf("sync candidate receipt %s: %w", target, err)
		}
	}
	return nil
}

func verifyCandidateReceiptFiles(candidate, destination string) error {
	for _, suffix := range []string{".fp", ".build.json"} {
		candidatePath, targetPath := candidate+suffix, destination+suffix
		_, candidateErr := os.Lstat(candidatePath)
		_, targetErr := os.Lstat(targetPath)
		if errors.Is(candidateErr, os.ErrNotExist) {
			if !errors.Is(targetErr, os.ErrNotExist) {
				return fmt.Errorf("candidate receipt slot %s should be absent", targetPath)
			}
			continue
		}
		if candidateErr != nil {
			return fmt.Errorf("inspect staged candidate receipt %s: %w", candidatePath, candidateErr)
		}
		if targetErr != nil {
			return fmt.Errorf("inspect installed candidate receipt %s: %w", targetPath, targetErr)
		}
		want, err := fileSHA256(candidatePath)
		if err != nil {
			return err
		}
		got, err := fileSHA256(targetPath)
		if err != nil || got != want {
			return fmt.Errorf("installed candidate receipt %s does not match staged candidate", targetPath)
		}
	}
	return nil
}

func validateEnrolledSnapshotFiles(journal enrolledBundleRestoreJournal) error {
	for _, file := range journal.Files {
		if file.SnapshotPath == "" {
			continue
		}
		digest, err := fileSHA256(file.SnapshotPath)
		if err != nil {
			return fmt.Errorf("saved prior bundle file %s is unavailable: %w", file.SnapshotPath, err)
		}
		if digest != file.Digest {
			return fmt.Errorf("saved prior bundle file %s changed after capture", file.SnapshotPath)
		}
	}
	return nil
}

func verifyEnrolledPriorBundle(journal enrolledBundleRestoreJournal) error {
	for _, file := range journal.Files {
		if file.SnapshotPath == "" {
			if _, err := os.Lstat(file.Destination); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("prior bundle slot %s should be absent after restoration: %v", file.Destination, err)
			}
			continue
		}
		got, err := fileSHA256(file.Destination)
		if err != nil {
			return fmt.Errorf("read restored prior bundle file %s: %w", file.Destination, err)
		}
		if got != file.Digest {
			return fmt.Errorf("restored prior bundle file %s does not match saved identity", file.Destination)
		}
	}
	return nil
}
