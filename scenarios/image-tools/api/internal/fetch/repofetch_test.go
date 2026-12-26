package fetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"image-tools/internal/smoke"
)

// writeTree materializes a small diffusers-like file tree under dir.
func writeTree(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"model_index.json":                       `{"_class_name":"QwenImageEditPlusPipeline"}`,
		"transformer/config.json":                `{"x":1}`,
		"transformer/diffusion_pytorch_model.sf": "shard-bytes-shard-bytes",
		"vae/config.json":                        `{"y":2}`,
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
}

func TestTreeManifestHashDeterministicAndSensitive(t *testing.T) {
	digest := func(dir string) string {
		t.Helper()
		sum, size, err := TreeManifestHash(dir)
		require.NoError(t, err)
		require.True(t, ValidSHA256(sum))
		require.Positive(t, size)
		return sum
	}
	a, b := t.TempDir(), t.TempDir()
	writeTree(t, a)
	writeTree(t, b)
	want := digest(a)
	require.Equal(t, want, digest(b), "the receipt is relative to the root")
	require.NoError(t, os.MkdirAll(filepath.Join(b, ".cache", "huggingface"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(b, ".cache", "huggingface", "x"), []byte("noise"), 0o644))
	require.Equal(t, want, digest(b), "Hub bookkeeping is excluded")
	require.NoError(t, os.WriteFile(filepath.Join(b, smoke.VerdictFile), []byte(`{"pass":true}`), 0o644))
	require.Equal(t, want, digest(b), "the post-install verdict is excluded")
	require.NoError(t, os.WriteFile(filepath.Join(b, "vae", "config.json"), []byte(`{"y":99}`), 0o644))
	require.NotEqual(t, want, digest(b), "tracked files contribute to the receipt")
}

func TestHFSnapshotFetcher(t *testing.T) {
	useManagedRoot(t)
	ctx := t.Context()

	// Validation: empty repo_id / revision are refused before invoking python.
	f := &HFSnapshotFetcher{Python: "/nonexistent-python"}
	require.ErrorIs(t, f.Snapshot(ctx, RepoSpec{Revision: "abc"}, t.TempDir(), nil), ErrRepoRevisionUnpinned)
	require.ErrorIs(t, f.Snapshot(ctx, RepoSpec{RepoID: "Org/Repo"}, t.TempDir(), nil), ErrRepoRevisionUnpinned)

	// Success path via a fake interpreter that mimics snapshot_download: argv is
	// [-c, script, repo, revision, dest, layout, allow...]; it materializes dest/$repo file.
	fakePy := filepath.Join(t.TempDir(), "fakepy.sh")
	script := "#!/bin/sh\n# $1=-c $2=script $3=repo $4=rev $5=dest\nmkdir -p \"$5\" && printf 123456789 > \"$5/model_index.json\"\n"
	require.NoError(t, os.WriteFile(fakePy, []byte(script), 0o755))
	dest := t.TempDir()
	emitted := false
	okF := &HFSnapshotFetcher{Python: fakePy}
	repo := RepoSpec{RepoID: "Org/Repo", Revision: "deadbeef"}
	require.NoError(t, okF.Snapshot(ctx, repo, dest, func(_, _ int64) { emitted = true }))
	require.True(t, emitted)
	require.FileExists(t, filepath.Join(dest, "model_index.json"))
	var finalDone, finalTotal int64
	err := okF.SnapshotObserved(ctx, repo, t.TempDir(), func(done, total int64) error {
		finalDone, finalTotal = done, total
		if done > 0 {
			return errors.New("disk growth refused")
		}
		return nil
	})
	require.ErrorContains(t, err, "disk growth refused")
	require.EqualValues(t, 9, finalDone)
	require.EqualValues(t, 9, finalTotal)

	// A non-zero interpreter exit surfaces the captured output.
	failPy := filepath.Join(t.TempDir(), "failpy.sh")
	if err := os.WriteFile(failPy, []byte("#!/bin/sh\nhead -c 1100000 /dev/zero >&2\necho boom >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	badF := &HFSnapshotFetcher{Python: failPy}
	require.ErrorContains(t, badF.Snapshot(ctx, repo, t.TempDir(), nil), "boom")
}

func TestSnapshotObserverRefusalStopsProducer(t *testing.T) {
	root := useManagedRoot(t)
	exe := filepath.Join(root, "fake")
	require.NoError(t, os.WriteFile(exe, []byte("#!/bin/sh\nprintf 123 > \"$5/model\"\nexec sleep 5\n"), 0o755))
	a := Acquirer{Root: root, RepoFetch: &HFSnapshotFetcher{Python: exe}}
	stopped := errors.New("lease withdrawn")
	a.DiskProgressObserver = func(_ context.Context, _ string, done, total int64) error {
		if done > 0 && total < 0 {
			return stopped
		}
		return nil
	}
	dest := filepath.Join(root, "model")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err := a.Acquire(ctx, repoSource(companionSHA), dest, "", 1, nil)
	require.ErrorIs(t, err, stopped)
	require.NoDirExists(t, dest)
	require.NoDirExists(t, StageDir(root, dest, repoSource(companionSHA)))
}

func TestManifestExclusionsStillCheckExplicitPins(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".cache"), 0o700))
	key := ".cache/pinned"
	require.NoError(t, os.WriteFile(filepath.Join(dir, key), []byte("content"), 0o600))
	a := Acquirer{}
	s := repoSource(companionSHA)
	s.Repo.FileSHA256 = map[string]string{key: hashBytes([]byte("content"))}
	require.NoError(t, a.ValidateInstalled(s, dir, ""))
	require.NoError(t, os.WriteFile(filepath.Join(dir, key), []byte("other"), 0o600))
	require.ErrorIs(t, a.ValidateInstalled(s, dir, ""), ErrChecksumMismatch)
	for _, name := range []string{"../outside", "absent", "./config", "."} {
		s.Repo.FileSHA256 = map[string]string{name: hashBytes(nil)}
		require.Error(t, a.ValidateInstalled(s, dir, ""), name)
	}
	s.Repo.FileSHA256 = map[string]string{key: "short"}
	require.Error(t, a.ValidateInstalled(s, dir, ""))
}
