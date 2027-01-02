package bundle

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"scenario-to-cloud/domain"

	"github.com/vrooli/vrooli/packages/artifactlease"
	"github.com/vrooli/vrooli/packages/cloudrelease"
)

// ReleasesDirName is the directory beneath the bundle store that holds
// release artifact sets (releases/<release_digest>/…).
const ReleasesDirName = "releases"

// ReleaseProtectedBundleSHA256s returns the bundle digests of every release
// under releasesDir that holds an unexpired artifact lease. Garbage collection
// treats those digests as protected: a release the cloud side still owns
// (active, rollback predecessor) is never reclaimed for convenience.
//
// Leases live beside the release directory at
// releases/<digest>.lease.json, the shape packages/artifactlease defines. A
// release without a lease, or with an expired one, is not protected by this
// rule (the retention count still applies).
func ReleaseProtectedBundleSHA256s(releasesDir string, now time.Time) ([]string, error) {
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var protected []string
	for _, entry := range entries {
		if !entry.IsDir() || !cloudrelease.IsDigest(entry.Name()) {
			continue
		}
		releaseDir := filepath.Join(releasesDir, entry.Name())
		expires, ok := localLeaseExpiry(releaseDir)
		if !ok || !expires.After(now) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(releaseDir, cloudrelease.ManifestFileName))
		if err != nil {
			continue
		}
		manifest, err := cloudrelease.ParseManifest(raw)
		if err != nil {
			continue
		}
		protected = append(protected, manifest.BundleSHA256)
	}
	sort.Strings(protected)
	return protected, nil
}

// releaseProtectionFn resolves the lease-protected bundle digests for GC. The
// default reads the local bundle store; tests inject a fixture directory.
var releaseProtectionFn = func(now time.Time) ([]string, error) {
	dir, err := GetLocalBundlesDir()
	if err != nil {
		return nil, err
	}
	return ReleaseProtectedBundleSHA256s(filepath.Join(dir, ReleasesDirName), now)
}

// localReleaseStats counts logical file bytes including provenance, lease
// sidecars and partial builds. It never follows links or consults a target.
// A lease is only one protection signal. No result grants deletion authority.
func localReleaseStats(bundlesDir string, now time.Time) (domain.ReleaseStorageStats, error) {
	var stats domain.ReleaseStorageStats
	root := filepath.Join(bundlesDir, ReleasesDirName)
	var next time.Time
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		// A missing store or a concurrent promotion can remove a path.
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if path == root {
			if !entry.IsDir() {
				return errors.New("local release store is not a directory")
			}
			return nil
		}
		if entry.IsDir() {
			if filepath.Dir(path) == root && cloudrelease.IsDigest(entry.Name()) {
				stats.Count++
				expiry, ok := localLeaseExpiry(path)
				switch {
				case !ok:
					stats.UnknownLeases++
				case !expiry.After(now):
					stats.ExpiredLeases++
				default:
					stats.ActiveLeases++
					if next.IsZero() || expiry.Before(next) {
						next = expiry
					}
				}
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		stats.SizeBytes += info.Size()
		return nil
	})
	if !next.IsZero() {
		stats.NextExpiry = next.UTC().Format(time.RFC3339Nano)
	}
	return stats, err
}

func localLeaseExpiry(dir string) (time.Time, bool) {
	info, err := os.Lstat(artifactlease.Path(dir))
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, false
	}
	lease, found, err := artifactlease.Load(dir)
	if err != nil || !found || lease.Artifact != dir {
		return time.Time{}, false
	}
	expiry, err := time.Parse(time.RFC3339Nano, lease.ExpiresAt)
	return expiry, err == nil
}
