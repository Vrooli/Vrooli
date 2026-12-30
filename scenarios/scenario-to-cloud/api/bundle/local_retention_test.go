package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/artifactlease"
	"github.com/vrooli/vrooli/packages/cloudrelease"
)

func TestLocalStatsAndCleanupSeparateReleaseSetsFromStandaloneArchives(t *testing.T) {
	root := t.TempDir()
	releases := filepath.Join(root, ReleasesDirName)
	expiry := time.Now().UTC().Add(24 * time.Hour)
	var kept []string
	for i, mode := range []string{"active", "expired", "missing", "malformed"} {
		end := expiry
		if mode == "expired" {
			end = expiry.Add(-48 * time.Hour)
		}
		digest := writeLeasedRelease(t, releases, strings.Repeat(string(rune('a'+i)), 64), mode != "missing", end)
		dir := filepath.Join(releases, digest)
		if mode == "malformed" {
			if err := os.WriteFile(artifactlease.Path(dir), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{cloudrelease.BundleFileName, cloudrelease.CompleteMarker, "vrooli-linux-amd64"} {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte("payload"), 0600); err != nil {
				t.Fatal(err)
			}
			kept = append(kept, path)
		}
	}
	var expected int64
	for _, pattern := range []string{"*.lease.json", "*/*"} {
		files, err := filepath.Glob(filepath.Join(releases, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			expected += info.Size()
		}
	}
	temp := filepath.Join(root, "mini-vrooli_123456789.tar.gz")
	kept = append(kept, temp)
	for _, path := range []string{temp, filepath.Join(root, "mini-vrooli_demo_"+strings.Repeat("1", 64)+".tar.gz")} {
		if err := os.WriteFile(path, []byte("flat"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := GetBundleStats(root)
	if err != nil {
		t.Fatal(err)
	}
	r := stats.Releases
	if stats.TotalCount != 1 || stats.TotalSizeBytes != 4 || stats.StoreSizeBytes != expected+4 || r.Count != 4 || r.SizeBytes != expected || r.ActiveLeases != 1 || r.ExpiredLeases != 1 || r.UnknownLeases != 2 || r.NextExpiry != expiry.Format(time.RFC3339Nano) {
		t.Fatalf("unexpected storage accounting %+v", stats)
	}
	deleted, freed, err := CleanupLocalBundles(root, "", 0)
	if err != nil || len(deleted) != 1 || freed != 4 {
		t.Fatalf("cleanup: %v %d %v", deleted, freed, err)
	}
	for _, path := range kept {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("lost retained file: %v", err)
		}
	}
	after, err := GetBundleStats(root)
	if err != nil || after.TotalCount != 0 || after.Releases != r || after.StoreSizeBytes != expected {
		t.Fatalf("release-only store: %+v %v", after, err)
	}
}

func TestLocalReleaseStatsDoNotFollowSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ReleasesDirName)); err != nil {
		t.Skip(err)
	}
	if _, err := GetBundleStats(root); err == nil {
		t.Fatal("followed redirected release store")
	}
}
