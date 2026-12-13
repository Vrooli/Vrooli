package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/config"
)

func reconcileFailedRootUpdateHandoff(ctx context.Context, executable string) error {
	if ctx == nil {
		return errors.New("coordinator failure reconciliation context is required")
	}
	home, canonical, err := canonicalRootTarget(executable)
	if err != nil || !canonical {
		if err != nil {
			return err
		}
		return errors.New("coordinator failure reconciliation no longer targets the canonical root bundle")
	}
	release, err := AcquireRootBundleWorkflow(ctx, home)
	if err != nil {
		return err
	}
	defer release()
	return ResolvePendingEnrolledBundleRestoreIntent(ctx, executable)
}

func prepareRebuildDirectory(executable string) (string, error) {
	home, err := homeDirFn()
	if err != nil {
		return "", fmt.Errorf("resolve rebuild home: %w", err)
	}
	buildDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBuild)
	if err != nil {
		return "", fmt.Errorf("resolve rebuild directory: %w", err)
	}
	if _, err := config.EnsureOwnedDir(buildDir); err != nil {
		return "", fmt.Errorf("ensure rebuild directory: %w", err)
	}
	if err := sweepRebuildOrphans(buildDir, executable, nowFunc()); err != nil {
		return "", fmt.Errorf("sweep rebuild orphans: %w", err)
	}
	return buildDir, nil
}

func sweepRebuildOrphans(buildDir, executable string, now time.Time) error {
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), rebuildTempPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || now.Sub(info.ModTime()) < rebuildOrphanHorizon {
			continue
		}
		if err := os.Remove(filepath.Join(buildDir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	executableDir := filepath.Dir(executable)
	legacyPrefix := filepath.Base(executable) + ".tmp."
	legacyEntries, err := os.ReadDir(executableDir)
	if err != nil {
		return err
	}
	for _, entry := range legacyEntries {
		suffix, ok := strings.CutPrefix(entry.Name(), legacyPrefix)
		if !ok || suffix == "" || strings.Trim(suffix, "0123456789") != "" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(executableDir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
