package sources_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/sources/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The engine restores folders only, so the artifact is a folder that holds the
// dump and nothing else.
func TestPostgresCaptureIsAFolderWithTheDump(t *testing.T) {
	_, capturer := newResourceCommandCapturer(t, sources.KindPostgres, mocks.CommandResult{Output: []byte("a dump")})
	artifact, err := capturer.Capture(context.Background(), sources.CaptureSpec{Locator: "mydb", StageDir: t.TempDir()})
	require.NoError(t, err)
	entries, err := os.ReadDir(artifact.Path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	saved, err := os.ReadFile(filepath.Join(artifact.Path, entries[0].Name()))
	require.NoError(t, err)
	assert.Equal(t, "a dump", string(saved))
	assert.EqualValues(t, len(saved), artifact.Bytes)
}

// The reason is what a person reads, and the code decides whether the target
// counts as late or as gone.
func TestAFailedPostgresCaptureSaysWhatIsWrong(t *testing.T) {
	failed := mocks.CommandResult{Err: errors.New("exit status 1")}
	for name, c := range map[string]struct {
		kind    sources.SourceKind
		locator string
		list    mocks.CommandResult
		code    failures.Code
		says    string
	}{
		"server off":            {sources.KindPostgres, "mydb", failed, failures.SourceUnreadable, "could not be reached"},
		"server off, for users": {sources.KindPostgresUsers, sources.PostgresUsers, failed, failures.SourceUnreadable, "could not be reached"},
		"database gone":         {sources.KindPostgres, "mydb", mocks.CommandResult{Stdout: []byte("mydb2\n")}, failures.SourceMissing, `no database "mydb" any more`},
		"something else":        {sources.KindPostgres, "mydb", mocks.CommandResult{Stdout: []byte("other\nmydb\n")}, failures.SourceCaptureFailed, "exit status 1"},
	} {
		t.Run(name, func(t *testing.T) {
			_, capturer := newResourceCommandCapturer(t, c.kind, failed, c.list)
			_, err := capturer.Capture(context.Background(), sources.CaptureSpec{Locator: c.locator, StageDir: t.TempDir()})
			cause := failures.ClassifyCapture(err)
			assert.Equal(t, c.code, cause.Code)
			assert.Contains(t, cause.Message, c.says)
		})
	}
}

func TestPostgresUsersAreSavedWithoutTheirPasswords(t *testing.T) {
	runner, capturer := newResourceCommandCapturer(t, sources.KindPostgresUsers, mocks.CommandResult{Output: []byte("users")})
	artifact, err := capturer.Capture(t.Context(), sources.CaptureSpec{Locator: sources.PostgresUsers, StageDir: t.TempDir()})
	require.NoError(t, err)
	assert.Equal(t, []string{"dump-users", "--output", filepath.Join(artifact.Path, "users.sql")}, runner.Calls[0].Args)
	require.NoError(t, capturer.Restore(t.Context(), sources.RestoreSpec{ArtifactPath: artifact.Path, Target: "users"}))
	assert.Equal(t, []string{"restore-users", "--input", filepath.Join(artifact.Path, "users.sql")}, runner.Calls[1].Args)
}

// A folder is where a person looks at other backups. Here it would change the
// running server, and so would no location at all.
func TestPostgresIsRestoredOnlyWhereSomebodyMeansTheServer(t *testing.T) {
	for _, kind := range []sources.SourceKind{sources.KindPostgres, sources.KindPostgresUsers} {
		for _, location := range []string{"/tmp/check", ""} {
			runner, capturer := newResourceCommandCapturer(t, kind)
			require.Error(t, capturer.Restore(t.Context(), sources.RestoreSpec{ArtifactPath: t.TempDir(), Target: location}))
			require.Empty(t, runner.Calls)
		}
	}
}

func TestPostgresCaptureWithoutADumpFails(t *testing.T) {
	_, capturer := newResourceCommandCapturer(t, sources.KindPostgres)
	_, err := capturer.Capture(context.Background(), sources.CaptureSpec{Locator: "mydb", StageDir: t.TempDir()})
	require.ErrorIs(t, err, os.ErrNotExist)
}
