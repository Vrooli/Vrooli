package resources

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestStaleComposeRetention(t *testing.T) {
	c := composeStepCache{root: t.TempDir(), lockRoot: t.TempDir()}
	key := deployment.ArtifactCacheKey{Resource: "voice", Version: "compose-part", Platform: deployment.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}}
	var keys []deployment.ArtifactCacheKey
	for _, letter := range []string{"a", "b", "c", "d", "e"} {
		key.SourceIdentity = strings.Repeat(letter, 64)
		keys = append(keys, key)
		_, err := deployment.StageCachedArtifacts(t.Context(), c.root, t.TempDir(), key, func(_ context.Context, dir string) error {
			root := filepath.Join(dir, "payload")
			if err := os.Mkdir(root, 0700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(root, "file"), []byte(letter), 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Now().Add(time.Hour)
	files, err := filepath.Glob(filepath.Join(c.root, "*", "payload", "file"))
	if err != nil || len(files) != 5 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		switch string(b) {
		case "e":
			if err := os.WriteFile(f, []byte("repurposed"), 0600); err != nil {
				t.Fatal(err)
			}
		case "c":
			if err := os.Chtimes(f, cutoff, cutoff); err != nil {
				t.Fatal(err)
			}
		case "d":
			if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(f)), "extra"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, test := range []struct {
		age   time.Time
		apply bool
		count int
	}{
		{time.Now().Add(-time.Hour), true, 0}, {cutoff, false, 1}, {cutoff, true, 1}, {cutoff, true, 0},
	} {
		plan, err := c.sweepStale(t.Context(), keys[:1], test.age, ArtifactRetentionPlan{Applied: test.apply})
		if err != nil || len(plan.StalePaths) != test.count {
			t.Fatalf("plan %+v: %v", plan, err)
		}
	}
	retained, err := filepath.Glob(filepath.Join(c.root, "*", "payload", "file"))
	if err != nil || len(retained) != 4 {
		t.Fatalf("expected even old mismatched payload to survive: %v %v", retained, err)
	}
	for i, k := range keys {
		_, hit, err := deployment.InspectCachedArtifacts(t.Context(), c.root, k)
		if err != nil || hit != (i != 1 && i != 4) {
			t.Fatalf("cache %d hit %t err %v", i, hit, err)
		}
	}
}
