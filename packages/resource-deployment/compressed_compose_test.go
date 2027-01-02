package resourcedeployment

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"github.com/vrooli/binaryfetch"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixtureBytes(dir string) int64 {
	if filepath.Base(dir) == "payload" {
		return 100000
	}
	return 4096
}

func expandedComposeFixture(t *testing.T) (string, string, ArtifactCacheKey) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := ArtifactCacheKey{Resource: "voice", Version: "compose-part", Platform: Platform{OS: OSLinux, Arch: ArchAMD64}, SourceIdentity: strings.Repeat("a", 64)}
	_, err = StageCachedArtifacts(context.Background(), root, t.TempDir(), key, func(ctx context.Context, stage string) error {
		dir := filepath.Join(stage, "payload", "bin")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "voice"), []byte(strings.Repeat("voice", 20000)), 0755)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := artifactCacheDirectory(root, key)
	if err != nil {
		t.Fatal(err)
	}
	return root, dir, key
}

func TestCompressedComposeOfflineAndRetention(t *testing.T) {
	ctx := context.Background()
	root, dir, key := expandedComposeFixture(t)
	old, hit, err := InspectCachedArtifacts(ctx, root, key)
	if err != nil || !hit || old[0].ArchiveSHA256 != "" {
		t.Fatal(old, hit, err)
	}
	for range 2 {
		if err := CompressCachedComposePart(ctx, root, key, fixtureBytes); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "payload")); !os.IsNotExist(err) {
		t.Fatal("expanded tree survived compression", err)
	}
	packed, hit, err := InspectCachedArtifacts(ctx, root, key)
	if err != nil || !hit || packed[0].ArchiveSHA256 == "" || packed[0].SHA256 != old[0].SHA256 {
		t.Fatal(packed, hit, err)
	}
	out := t.TempDir()
	if _, err := StageCachedArtifacts(ctx, root, out, key, func(context.Context, string) error { return errors.New("unexpected build") }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(out, "payload", "bin", "voice")
	if b, err := os.ReadFile(path); err != nil || string(b) != strings.Repeat("voice", 20000) {
		t.Fatal("wrong expanded payload", err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode()&0100 == 0) {
		t.Fatal("missing executable", err)
	}
	before := time.Now().Add(time.Hour)
	if _, ok := StaleComposeKey(dir, []ArtifactCacheKey{key}, before); ok {
		t.Fatal("active key became stale")
	}
	next := key
	next.SourceIdentity = strings.Repeat("b", 64)
	if _, ok := StaleComposeKey(dir, []ArtifactCacheKey{next}, before); !ok {
		t.Fatal("inactive compressed cache invisible to retention")
	}
}

func TestCompressedComposeRejectsInvalidRepresentations(t *testing.T) {
	for _, kind := range []string{"tamper", "tree", "traversal", "link", "duplicate", "symlink-archive"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			root, dir, key := expandedComposeFixture(t)
			if err := CompressCachedComposePart(ctx, root, key, fixtureBytes); err != nil {
				t.Fatal(err)
			}
			m, ok := readCacheManifest(dir)
			if !ok {
				t.Fatal("missing compressed record")
			}
			path := filepath.Join(dir, composeArchive)
			switch kind {
			case "tamper":
				if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
			case "tree":
				m.Artifacts[0].SHA256 = strings.Repeat("b", 64)
			case "symlink-archive":
				outside := filepath.Join(t.TempDir(), "original")
				if err := os.Rename(path, outside); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Skip(err)
				}
			default:
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				z := zip.NewWriter(f)
				h := &zip.FileHeader{Name: "bin/voice"}
				if kind == "traversal" {
					h.Name = "../escape"
				}
				if kind == "link" {
					h.SetMode(os.ModeSymlink | 0777)
				}
				for i := 0; i < 2; i++ {
					w, err := z.CreateHeader(h)
					if err != nil {
						t.Fatal(err)
					}
					if _, err = w.Write([]byte(strings.Repeat("voice", 20000))); err != nil {
						t.Fatal(err)
					}
					if kind != "duplicate" {
						break
					}
					h = &zip.FileHeader{Name: "bin/voice"}
				}
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
				m.Artifacts[0].ArchiveSHA256, err = binaryfetch.FileDigestContext(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
			}
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, packedManifestName), data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, hit, err := InspectCachedArtifacts(ctx, root, key); hit || err != nil {
				t.Fatal("invalid archive reported as offline hit", err)
			}
			out := t.TempDir()
			if _, err := StageCachedArtifacts(ctx, root, out, key, func(context.Context, string) error { return errors.New("offline") }); err == nil {
				t.Fatal("published invalid archive")
			}
			if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
				t.Fatal("destination changed", err)
			}
		})
	}
}

func TestComposeCompressionPreservesCacheOnRefusal(t *testing.T) {
	root, dir, key := expandedComposeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := CompressCachedComposePart(ctx, root, key, fixtureBytes); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unowned"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := CompressCachedComposePart(context.Background(), root, key, fixtureBytes); err == nil {
		t.Fatal("unexpected file discarded")
	}
	if _, hit, err := InspectCachedArtifacts(context.Background(), root, key); !hit || err != nil {
		t.Fatal("lost original cache", err)
	}
}
