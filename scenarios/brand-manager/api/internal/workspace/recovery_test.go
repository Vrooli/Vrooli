package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapshotRecoveryOfInterruptedFirstApproval(t *testing.T) {
	for _, stage := range []string{"pending", "version", "published"} {
		t.Run(stage, func(t *testing.T) {
			s, mux := fixture(t)
			dir := filepath.Join(s.root, "brands", "river")
			b := doc{"id": "river", "name": "River", "legacyId": "river", "ver": 1}
			require.NoError(t, normalize(b))
			pending := filepath.Join(dir, "pending.json")
			require.NoError(t, save(pending, doc{"brand": b, "approve": true}, true))
			if stage != "pending" {
				require.NoError(t, save(versionFile(dir, 1), b, true))
			}
			if stage == "published" {
				require.NoError(t, project(dir, b))
			}
			require.NoError(t, ValidateSnapshot(s.root))
			require.FileExists(t, pending, "validation must not replay the live write")
			require.NoError(t, s.migrate())
			require.NoFileExists(t, pending)
			require.Contains(t, request(t, mux, "GET", "/brands/river/versions/1", "", 200), "River")
			require.NoError(t, ValidateSnapshot(s.root))
		})
	}
}

func TestSnapshotAndStartupBothRejectUnsafePendingChanges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version int
		approve any
		legacy  string
	}{
		{"wrong flag", 1, "false", "river"},
		{"wrong index identity", 1, false, "elsewhere"},
		{"rewind", 0, false, "river"},
		{"skipped version", 3, true, "river"},
		{"replace approval", 1, true, "river"},
		{"draft advancing version", 2, false, "river"},
		{"conflicting immutable version", 2, true, "river"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, mux := fixture(t)
			request(t, mux, "PUT", "/brands/river", `{"id":"river","name":"Original","ver":1}`, 200)
			dir := filepath.Join(s.root, "brands", "river")
			pending := filepath.Join(dir, "pending.json")
			before, err := os.ReadFile(filepath.Join(dir, "brand.json"))
			require.NoError(t, err)

			b := doc{"id": "river", "name": "Changed", "legacyId": tc.legacy, "ver": tc.version}
			require.NoError(t, normalize(b))
			require.NoError(t, save(pending, doc{"brand": b, "approve": tc.approve}, false))
			if tc.version == 2 && tc.approve == true {
				require.NoError(t, save(versionFile(dir, 2), doc{"ver": 2, "name": "Existing"}, true))
			}
			require.Error(t, ValidateSnapshot(s.root))
			require.Error(t, s.migrate())
			after, err := os.ReadFile(filepath.Join(dir, "brand.json"))
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.FileExists(t, pending)
		})
	}
}

func TestInterruptedDraftResumesOnlyAgainstItsOwnRevision(t *testing.T) {
	for _, stage := range []string{"original", "published", "newer draft"} {
		t.Run(stage, func(t *testing.T) {
			s, mux := fixture(t)
			request(t, mux, "PUT", "/brands/river", `{"id":"river","name":"Original","ver":0}`, 200)
			dir := filepath.Join(s.root, "brands", "river")
			file := filepath.Join(dir, "brand.json")
			b, err := read(file)
			require.NoError(t, err)
			base := revision(b)
			b["name"] = "Interrupted"
			pending := filepath.Join(dir, "pending.json")
			require.NoError(t, save(pending, doc{"brand": b, "approve": false, "baseRevision": base}, true))
			switch stage {
			case "published":
				require.NoError(t, project(dir, b))
			case "newer draft":
				b["name"] = "Newer"
				require.NoError(t, project(dir, b))
				require.ErrorIs(t, s.resume(dir), errChanged)
				require.Error(t, ValidateSnapshot(s.root))
				require.FileExists(t, pending)
				saved, err := read(file)
				require.NoError(t, err)
				require.Equal(t, "Newer", saved["name"])
				return
			}
			require.NoError(t, ValidateSnapshot(s.root))
			require.NoError(t, s.resume(dir))
			require.NoFileExists(t, pending)
			saved, err := read(file)
			require.NoError(t, err)
			require.Equal(t, "Interrupted", saved["name"])
		})
	}
}
