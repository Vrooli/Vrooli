package engine_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/testutil/realkopia"
)

// Kopia removes old snapshots while it makes a new one, by the numbers the
// source has at that moment.
func TestASnapshotIsMadeUnderTheNumbersItComesWith(t *testing.T) {
	kopia := &engine.KopiaCLI{Runner: realkopia.New(t)}
	folder, n := t.TempDir(), 0
	snapshot := func(keep engine.RetentionPolicy) engine.Snapshot {
		t.Helper()
		n++
		if err := os.WriteFile(filepath.Join(folder, "data"), []byte(strconv.Itoa(n)), 0o600); err != nil {
			t.Fatal(err)
		}
		made, err := kopia.SnapshotCreate(t.Context(), "repo", folder, engine.SnapshotMetadata{OverrideSource: "dbm://notes/data", Keep: keep})
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	first := snapshot(engine.RetentionPolicy{})
	if _, err := kopia.ApplyRetention(t.Context(), "repo", first.Source, engine.RetentionPolicy{KeepLatest: 1}); err != nil {
		t.Fatal(err)
	}
	second := snapshot(engine.RetentionPolicy{KeepLatest: 2})
	third := snapshot(engine.RetentionPolicy{})

	list, err := kopia.SnapshotList(t.Context(), "repo", first.Source)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, s := range list {
		kept = append(kept, s.ID)
	}
	slices.Sort(kept)
	want := []string{second.ID, third.ID}
	slices.Sort(want)
	if second.Source != first.Source || !slices.Equal(kept, want) {
		t.Fatalf("kept %v of %s, %s, %s; want the last two, all of one source", kept, first.ID, second.ID, third.ID)
	}
}

// Kopia does not compress by itself.
func TestACompressedSnapshotTakesLessRoomThanItsData(t *testing.T) {
	runner := realkopia.New(t)
	kopia := &engine.KopiaCLI{Runner: runner}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "data"), bytes.Repeat([]byte("a row like the others\n"), 200_000), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := kopia.SnapshotCreate(t.Context(), "repo", folder, engine.SnapshotMetadata{OverrideSource: "dbm://notes/database", Compress: true}); err != nil {
		t.Fatal(err)
	}
	var stored int64
	err := filepath.WalkDir(runner.Repository, func(_ string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		stored += info.Size()
		return err
	})
	if err != nil || stored > 1_000_000 {
		t.Fatalf("4.4 MB of the same row take %d bytes, %v", stored, err)
	}
}
