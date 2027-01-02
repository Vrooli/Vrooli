package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func captureExecutableBuildBundle(destination string) (string, []string, error) {
	directory, err := os.MkdirTemp(filepath.Dir(destination), ".vrooli-prior-bundle-*")
	if err != nil {
		return "", nil, fmt.Errorf("prepare prior executable bundle snapshot: %w", err)
	}
	staged := []string{
		filepath.Join(directory, filepath.Base(destination)),
		filepath.Join(directory, filepath.Base(destination)+".fp"),
		VersionedBuildReceiptPath(filepath.Join(directory, filepath.Base(destination))),
	}
	paths := []string{destination, destination + ".fp", VersionedBuildReceiptPath(destination)}
	for index, source := range paths {
		info, err := os.Lstat(source)
		if errors.Is(err, os.ErrNotExist) && index > 0 {
			staged[index] = ""
			continue
		}
		if err != nil {
			_ = os.RemoveAll(directory)
			return "", nil, fmt.Errorf("inspect prior executable bundle file %s: %w", source, err)
		}
		if !info.Mode().IsRegular() {
			_ = os.RemoveAll(directory)
			return "", nil, fmt.Errorf("prior executable bundle file %s is not a regular file", source)
		}
		if err := copyFileForBundleSnapshot(source, staged[index], info.Mode().Perm()); err != nil {
			_ = os.RemoveAll(directory)
			return "", nil, fmt.Errorf("capture prior executable bundle file %s: %w", source, err)
		}
	}
	return directory, staged, nil
}

func repairExecutableBuildBundle(executable string, receipt ExecutableBuildReceipt) error {
	executable, err := filepath.Abs(executable)
	if err != nil {
		return fmt.Errorf("resolve executable for receipt repair: %w", err)
	}
	info, err := os.Lstat(executable)
	if err != nil {
		return fmt.Errorf("inspect executable for receipt repair: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("executable for receipt repair is not a regular file: %s", executable)
	}
	stageDir, err := os.MkdirTemp(filepath.Dir(executable), ".vrooli-receipt-repair-*")
	if err != nil {
		return fmt.Errorf("create executable receipt repair stage: %w", err)
	}
	defer os.RemoveAll(stageDir)
	staged := filepath.Join(stageDir, filepath.Base(executable))
	if err := copyFileForBundleSnapshot(executable, staged, info.Mode().Perm()); err != nil {
		return fmt.Errorf("stage executable for receipt repair: %w", err)
	}
	if err := WriteExecutableBuildReceipt(staged, receipt); err != nil {
		return fmt.Errorf("stage executable receipts for repair: %w", err)
	}
	if err := PublishExecutableBuildBundleContext(context.Background(), staged, executable); err != nil {
		return fmt.Errorf("publish repaired executable bundle: %w", err)
	}
	return nil
}

func copyFileForBundleSnapshot(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	syncErr := output.Sync()
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
