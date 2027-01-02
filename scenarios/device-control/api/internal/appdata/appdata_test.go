package appdata

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateRelativeAcceptsOnlyCleanSlashPaths(t *testing.T) {
	for input, want := range map[string]string{"": "", ".": "", "databases": "databases", "Default/History": "Default/History"} {
		got, err := ValidateRelative(input)
		require.NoError(t, err, input)
		require.Equal(t, want, got)
	}
	for _, input := range []string{"/etc", "../secret", "a/../b", "a//b", "./a", "a/", `a\b`, "x\x00y"} {
		_, err := ValidateRelative(input)
		require.ErrorIs(t, err, ErrInvalidPath, input)
	}
}

func TestListReportsBoundedMetadataAndSQLiteWithoutContents(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "databases"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "databases", "app.db"), append([]byte(sqliteHeader), make([]byte, 64)...), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "plain.bin"), []byte("not sqlite"), 0o600))

	listing, err := List([]string{root}, "", 50)
	require.NoError(t, err)
	require.False(t, listing.Truncated)
	require.Len(t, listing.Entries, 3)
	byName := map[string]Entry{}
	for _, entry := range listing.Entries {
		byName[entry.Name] = entry
		require.True(t, filepath.IsAbs(entry.Path))
		require.False(t, entry.ModifiedAt.IsZero())
	}
	require.True(t, byName["databases"].Directory)
	require.False(t, byName["databases"].SQLite)
	require.Equal(t, uint64(len("hello")), byName["notes.txt"].SizeBytes)
	require.False(t, byName["notes.txt"].SQLite)
	require.False(t, byName["plain.bin"].SQLite)

	nested, err := List([]string{root}, "databases", 50)
	require.NoError(t, err)
	require.Len(t, nested.Entries, 1)
	require.Equal(t, "app.db", nested.Entries[0].Name)
	require.True(t, nested.Entries[0].SQLite)
	require.Equal(t, uint64(len(sqliteHeader)+64), nested.Entries[0].SizeBytes)
}

func TestListBoundsEntriesAndReportsTruncationOnlyWhenMoreExist(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(name), 0o600))
	}
	exact, err := List([]string{root}, "", 3)
	require.NoError(t, err)
	require.Len(t, exact.Entries, 3)
	require.False(t, exact.Truncated)
	limited, err := List([]string{root}, "", 2)
	require.NoError(t, err)
	require.Len(t, limited.Entries, 2)
	require.True(t, limited.Truncated)
	_, err = List([]string{root}, "", MaxLimit+1)
	require.Error(t, err)
}

func TestListRefusesTraversalAndSkipsSymlinksOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "inside"), []byte("inside"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escape-dir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "escape-file")))

	listing, err := List([]string{root}, "", 50)
	require.NoError(t, err)
	names := make([]string, 0, len(listing.Entries))
	for _, entry := range listing.Entries {
		names = append(names, entry.Name)
	}
	require.Equal(t, []string{"inside"}, names)
	_, err = List([]string{root}, "../"+filepath.Base(outside), 50)
	require.ErrorIs(t, err, ErrInvalidPath)
	_, err = List([]string{"relative/root"}, "", 50)
	require.ErrorIs(t, err, ErrInvalidRoot)
}

func TestReadFileReadsBoundedRegularFilesAndRefusesEscapes(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "nested"), 0o700))
	content := []byte("0123456789")
	require.NoError(t, os.WriteFile(filepath.Join(root, "nested", "state.json"), content, 0o600))
	require.NoError(t, os.Symlink(filepath.Join(root, "nested"), filepath.Join(root, "link")))

	read, err := ReadFile([]string{root}, "nested/state.json", 0)
	require.NoError(t, err)
	require.Equal(t, content, read.Data)
	require.Equal(t, uint64(len(content)), read.SizeBytes)
	require.False(t, read.Truncated)
	require.Equal(t, filepath.Join(root, "nested", "state.json"), read.Path)

	partial, err := ReadFile([]string{root}, "nested/state.json", 4)
	require.NoError(t, err)
	require.Equal(t, []byte("0123"), partial.Data)
	require.True(t, partial.Truncated)

	for name, path := range map[string]string{
		"empty":     "",
		"directory": "nested",
		"traversal": "../secret",
		"absolute":  "/etc/passwd",
		"missing":   "nested/missing",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadFile([]string{root}, path, 0)
			require.Error(t, err)
			if name != "directory" {
				require.NotEqual(t, nil, err)
			}
		})
	}
	_, err = ReadFile([]string{root}, "nested", 0)
	require.ErrorIs(t, err, ErrNotRegular)
	_, err = ReadFile([]string{root}, "nested/state.json", MaxReadBytes+1)
	require.Error(t, err)

	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "escape")))
	_, err = ReadFile([]string{root}, "escape", 0)
	require.ErrorIs(t, err, ErrInvalidPath)
	// A symlink staying inside the root is acceptable.
	require.NoError(t, os.Symlink(filepath.Join(root, "nested", "state.json"), filepath.Join(root, "inside-link")))
	viaLink, err := ReadFile([]string{root}, "inside-link", 0)
	require.NoError(t, err)
	require.Equal(t, content, viaLink.Data)
}

func TestListSkipsMissingRootsAndReportsMissingSubpath(t *testing.T) {
	existing := t.TempDir()
	missing := filepath.Join(t.TempDir(), "not-yet")
	require.NoError(t, os.WriteFile(filepath.Join(existing, "present"), []byte("x"), 0o600))

	listing, err := List([]string{missing, existing}, "", 50)
	require.NoError(t, err)
	require.Len(t, listing.Entries, 1)
	require.Equal(t, "present", listing.Entries[0].Name)

	_, err = List([]string{missing, existing}, "nope", 50)
	require.True(t, errors.Is(err, os.ErrNotExist))
	require.False(t, listing.Truncated)
}
