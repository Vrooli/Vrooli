package control

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func newCaptureService(t testing.TB, adapter strategy.Strategy) *Service {
	t.Helper()
	svc, err := NewWithDB(strategyregistry.New(adapter), nil, evidenceRoots(t))
	require.NoError(t, err)
	return svc
}

func evidenceRoots(t testing.TB) *filerouting.RoutedRoots {
	t.Helper()
	return filerouting.New(storage.Paths{DataDir: t.TempDir()})
}

func TestEvidenceResolvesEachRequestInsideCurrentRoots(t *testing.T) {
	ctx := t.Context()
	shadow := database.WithTestMode(ctx)
	roots := evidenceRoots(t)
	svc, err := NewWithDB(nil, nil, roots)
	require.NoError(t, err)
	require.NoError(t, svc.persistArtifact(ctx, "item", []byte("primary"), "log"))
	_, _, err = testArtifact(svc, shadow, "item")
	require.Error(t, err, "test mode without a lease must not see primary evidence")
	testRoots := storage.Paths{DataDir: t.TempDir()}
	require.NoError(t, roots.InstallTestRoots(testRoots, "lease", time.Minute))
	_, _, err = testArtifact(svc, shadow, "item")
	require.Error(t, err, "matching id in a different namespace")
	require.NoError(t, svc.persistRecording(shadow, "item", []byte("isolated"), "device", "session"))
	data, kind, err := testArtifact(svc, ctx, "item")
	require.NoError(t, err)
	require.Equal(t, "primary", string(data))
	require.Equal(t, "log", kind)
	reopened, err := NewWithDB(nil, nil, roots)
	require.NoError(t, err)
	data, kind, err = testArtifact(reopened, shadow, "item")
	require.NoError(t, err)
	require.Equal(t, "isolated", string(data))
	require.Equal(t, "video", kind)
	require.NoError(t, roots.ClearTestRoots("lease"))
	_, _, err = testArtifact(svc, shadow, "item")
	require.Error(t, err)
}

func TestEvidencePrivateRootAndImmutableIDs(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: root})
	svc, err := NewWithDB(nil, nil, roots)
	require.NoError(t, err)
	_, _, err = testArtifact(svc, ctx, "missing")
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(root, "evidence"), "read must not change disk")
	require.NoError(t, svc.persistArtifact(ctx, "kept", []byte("one"), "log"))
	require.Error(t, svc.persistArtifact(ctx, "kept", []byte("overwrite"), "log"))
	for _, id := range []string{"", "../private", "path/to", "other:stream", "..", "x\\y"} {
		require.Error(t, svc.persistArtifact(ctx, id, []byte("bad"), "image"))
		_, _, err = testArtifact(svc, ctx, id)
		require.Error(t, err)
	}
	data, _, err := testArtifact(svc, ctx, "kept")
	require.NoError(t, err)
	require.Equal(t, "one", string(data))
	require.NoError(t, os.WriteFile(filepath.Join(root, "evidence", "kept.bin"), []byte("corrupt"), 0600))
	_, _, err = testArtifact(svc, ctx, "kept")
	require.Error(t, err)
}

func TestEvidenceRefusesLinkedContent(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	svc, err := NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: root}))
	require.NoError(t, err)
	external := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(external, []byte("outside"), 0600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "evidence"), 0700))
	if err := os.Symlink(external, filepath.Join(root, "evidence", "link.bin")); err != nil {
		t.Skip(err)
	}
	_, _, err = testArtifact(svc, ctx, "link")
	require.Error(t, err)
	require.Error(t, svc.persistArtifact(ctx, "link", []byte("overwrite"), "image"))
	data, err := os.ReadFile(external)
	require.NoError(t, err)
	require.Equal(t, "outside", string(data))
}

func testArtifact(s *Service, ctx context.Context, id string) ([]byte, string, error) {
	f, kind, err := s.OpenArtifact(ctx, id)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	return data, kind, err
}

func TestEvidenceMatchesTheDeclaredBackupTarget(t *testing.T) {
	var service struct {
		Storage struct {
			Entries map[string]struct {
				Kind, Class, Subpath string
			}
		}
	}
	data, err := os.ReadFile("../../../.vrooli/service.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &service))
	entry := service.Storage.Entries["evidence"]
	require.Equal(t, "dir", entry.Kind)
	require.Equal(t, "data", entry.Class)
	require.Equal(t, "evidence", entry.Subpath, "a root backup would capture unrelated sensitive browser profiles")
	primary := t.TempDir()
	svc, err := NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: primary}))
	require.NoError(t, err)
	require.NoError(t, svc.persistArtifact(t.Context(), "frame", []byte("captured"), "image"))
	path := filepath.Join(primary, entry.Subpath, "frame.bin")
	require.FileExists(t, path)
	require.FileExists(t, path+".provenance")
}

func TestEvidenceUnconfiguredServiceNeverWritesToUserConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	svc := New(nil)
	require.Error(t, svc.persistArtifact(t.Context(), "frame", []byte("captured"), "image"))
	require.NoDirExists(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "vrooli"))
}

func TestEvidenceDirectoryCannotRedirectToPrivateProfiles(t *testing.T) {
	dataDir := t.TempDir()
	profiles := filepath.Join(dataDir, "session-profiles")
	require.NoError(t, os.Mkdir(profiles, 0700))
	if err := os.Symlink(profiles, filepath.Join(dataDir, "evidence")); err != nil {
		t.Skip(err)
	}
	svc, err := NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: dataDir}))
	require.NoError(t, err)
	require.Error(t, svc.persistArtifact(t.Context(), "frame", []byte("captured"), "image"))
	require.NoFileExists(t, filepath.Join(profiles, "frame.bin"))
}

func TestEvidenceReadHonorsAbandonedRequest(t *testing.T) {
	svc, err := NewWithDB(nil, nil, evidenceRoots(t))
	require.NoError(t, err)
	require.NoError(t, svc.persistArtifact(t.Context(), "clip", []byte("frame"), "image"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err = testArtifact(svc, ctx, "clip")
	require.ErrorIs(t, err, context.Canceled)
}

func TestEvidenceNeverAttachesALeaseToExistingRawBytes(t *testing.T) {
	root := t.TempDir()
	svc, err := NewWithDB(nil, nil, filerouting.New(storage.Paths{DataDir: root}))
	require.NoError(t, err)
	ctx := t.Context()
	name := filepath.Join(root, "evidence", "old.bin")
	require.NoError(t, os.Mkdir(filepath.Dir(name), 0700))
	require.NoError(t, os.WriteFile(name, []byte("raw"), 0600))
	require.ErrorIs(t, svc.persistRecording(ctx, "old", []byte("raw"), "device", "lease"), os.ErrExist)
	require.NoFileExists(t, name+".provenance")
	data, kind, err := testArtifact(svc, ctx, "old")
	require.NoError(t, err)
	require.Empty(t, kind)
	require.Equal(t, "raw", string(data))
	_, err = svc.readChapter(ctx, "old", "device", "lease")
	require.Error(t, err)
}
