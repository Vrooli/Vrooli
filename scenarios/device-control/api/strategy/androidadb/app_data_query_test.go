package androidadb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

type queryAppDataRunner struct {
	stats map[string]string
	files map[string][]byte
	calls []string
}

func (r *queryAppDataRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.RunBounded(ctx, name, 1<<30, args...)
}

func (r *queryAppDataRunner) RunBounded(_ context.Context, name string, _ int, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if len(args) == 0 {
		return nil, errors.New("missing args")
	}
	switch {
	case strings.Contains(call, "tail -c"):
		target := strings.Trim(args[len(args)-3], "'")
		offsetPlusOne, err := strconv.Atoi(args[len(args)-2])
		if err != nil || offsetPlusOne < 1 {
			return nil, errors.New("bad slice offset")
		}
		count, err := strconv.Atoi(args[len(args)-1])
		if err != nil || count < 0 {
			return nil, errors.New("bad slice count")
		}
		file, ok := r.files[target]
		if !ok {
			return nil, errors.New("slice: not found")
		}
		start := offsetPlusOne - 1
		if start >= len(file) {
			return []byte{}, nil
		}
		end := start + count
		if end > len(file) {
			end = len(file)
		}
		return append([]byte(nil), file[start:end]...), nil
	case strings.Contains(call, "if [ -L"):
		target := strings.Trim(args[len(args)-1], "'")
		stat, ok := r.stats[target]
		if !ok {
			return nil, errors.New("stat: not found")
		}
		return []byte(stat + "\n"), nil
	case strings.Contains(call, "head -c"):
		target := strings.Trim(args[len(args)-1], "'")
		file, ok := r.files[target]
		if !ok {
			return nil, errors.New("cat: not found")
		}
		return file, nil
	}
	return nil, errors.New("unexpected query app-data command")
}

func writeSQLiteFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('alpha'), ('beta');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

func TestQueryAppDataSQLiteRunsOnDeviceWithoutHostSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meta.db")
	writeSQLiteFixture(t, path)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	runner := newAppDataWriteRunner(map[string][]byte{"databases/meta.db": data})
	adapter := NewWithRunner(runner, "usb")
	result, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", "SELECT name FROM items ORDER BY id", 1, 0, 0)
	require.NoError(t, err)
	require.Equal(t, "com.example.app", result.Package)
	require.Equal(t, "/data/data/com.example.app/databases/meta.db", result.Path)
	require.Equal(t, []string{"name"}, result.Columns)
	require.Equal(t, [][]any{{"alpha"}}, result.Rows)
	require.True(t, result.Truncated)
	require.Equal(t, "on-device", result.QueryAuthority)
	require.Zero(t, result.SnapshotBytes)
	require.Zero(t, result.SnapshotChunks)
	require.Equal(t, data, runner.files["databases/meta.db"], "query must not change the live database")
	assertNoHelperFiles(t, runner)
	assertHelperDexReadOnly(t, runner)
	require.NotEmpty(t, runner.calls)
	foundHelper := false
	for _, call := range runner.calls {
		if strings.Contains(call, "SqliteHelper") {
			foundHelper = true
		}
	}
	require.True(t, foundHelper, "query must execute the pinned on-device helper")

	runner.files["databases/plain.txt"] = []byte("not a database")
	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/plain.txt", "SELECT 1", 10, 0, 0)
	require.ErrorIs(t, err, appdata.ErrNotSQLite)
	assertNoHelperFiles(t, runner)

	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", "DELETE FROM items", 0, 0, 0)
	require.ErrorIs(t, err, appdata.ErrInvalidQuery)
	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", "SELECT name FROM items", 201, 0, 0)
	require.Error(t, err)
	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "", "SELECT 1", 0, 0, 0)
	require.Error(t, err)
	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "../meta.db", "SELECT 1", 0, 0, 0)
	require.Error(t, err)
	_, err = adapter.QueryAppDataSQLite(context.Background(), "not a package", "databases/meta.db", "SELECT 1", 0, 0, 0)
	require.Error(t, err)
}

func TestQueryAppDataSQLiteReadsWALOnDeviceAndRejectsNonRegular(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wal.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('in-wal');`)
	require.NoError(t, err)
	mainBytes, err := os.ReadFile(path)
	require.NoError(t, err)
	walBytes, err := os.ReadFile(path + "-wal")
	require.NoError(t, err)
	require.NotEmpty(t, walBytes)
	require.NoError(t, db.Close())

	runner := newAppDataWriteRunner(map[string][]byte{
		"databases/wal.db":     mainBytes,
		"databases/wal.db-wal": walBytes,
	})
	adapter := NewWithRunner(runner, "usb")
	result, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/wal.db", "SELECT name FROM items", 10, 0, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"in-wal"}}, result.Rows)
	require.Equal(t, "on-device", result.QueryAuthority)
	require.Zero(t, result.SnapshotBytes)
	assertNoHelperFiles(t, runner)
	require.Equal(t, mainBytes, runner.files["databases/wal.db"], "query must not rewrite the live database")
	require.Equal(t, walBytes, runner.files["databases/wal.db-wal"], "query must not rewrite the live WAL")

	runner.stats = map[string]string{"databases/wal.db": "128|directory"}
	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/wal.db", "SELECT 1", 10, 0, 0)
	require.ErrorIs(t, err, appdata.ErrNotRegular)
	assertNoHelperFiles(t, runner)
}

func TestExportAppDataChunkSupportsResumableOffsetsAboveThirtyTwoMegabytes(t *testing.T) {
	const size = 33<<20 + 64
	data := make([]byte, size)
	copy(data[size-15:], []byte("tail-marker-123"))
	runner := &queryAppDataRunner{
		stats: map[string]string{"files/large.bin": fmt.Sprintf("%d|regular file", size)},
		files: map[string][]byte{"files/large.bin": data},
	}
	adapter := NewWithRunner(runner, "usb")

	offset := uint64(size - 15)
	chunk, err := adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", offset, 64)
	require.NoError(t, err)
	require.Equal(t, offset, chunk.Offset)
	require.Equal(t, uint64(size), chunk.SizeBytes)
	require.Equal(t, []byte("tail-marker-123"), chunk.Data)
	require.Equal(t, offset+15, chunk.NextOffset)
	require.Equal(t, uint64(15), chunk.BytesRead)
	require.True(t, chunk.EOF)
	sum := sha256.Sum256(chunk.Data)
	require.Equal(t, hex.EncodeToString(sum[:]), chunk.SHA256)

	first, err := adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", 0, 8)
	require.NoError(t, err)
	require.False(t, first.EOF)
	require.Equal(t, uint64(8), first.NextOffset)
	require.Equal(t, data[:8], first.Data)

	_, err = adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", uint64(size+1), 64)
	require.ErrorIs(t, err, appdata.ErrInvalidOffset)
	_, err = adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", 0, appdata.MaxExportBytes+1)
	require.Error(t, err)
	_, err = adapter.ExportAppDataChunk(context.Background(), "com.example.app", "../large.bin", 0, 64)
	require.Error(t, err)
	runner.stats["files/large.bin"] = "16|directory"
	_, err = adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", 0, 64)
	require.ErrorIs(t, err, appdata.ErrNotRegular)
	runner.stats["files/large.bin"] = fmt.Sprintf("%d|regular file", size)
	runner.files["files/large.bin"] = data[:10]
	_, err = adapter.ExportAppDataChunk(context.Background(), "com.example.app", "files/large.bin", 0, 64)
	require.ErrorIs(t, err, appdata.ErrExportChanged)
}

func TestQueryAppDataSQLiteQueriesLargeDatabaseOnDeviceWithoutHostSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, payload BLOB); INSERT INTO items(payload) VALUES (zeroblob(?));`, 33<<20)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Greater(t, len(data), 32<<20)
	runner := newAppDataWriteRunner(map[string][]byte{"databases/large.db": data})
	adapter := NewWithRunner(runner, "usb")

	// The legacy snapshot bound is accepted and validated for compatibility, but
	// on-device queries no longer copy the database so no snapshot limit applies.
	result, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/large.db", "SELECT length(payload) AS n FROM items", 10, 0, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(33 << 20)}}, result.Rows)
	require.Equal(t, "on-device", result.QueryAuthority)
	require.Zero(t, result.SnapshotBytes)
	require.Zero(t, result.SnapshotChunks)
	assertNoHelperFiles(t, runner)
	require.Equal(t, data, runner.files["databases/large.db"])

	_, err = adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/large.db", "SELECT 1", 10, 0, appdata.MaxSQLiteSnapshotBytes+1)
	require.ErrorIs(t, err, appdata.ErrInvalidSnapshotLimit)
}

func TestAppDataStatRegularAcceptsEmptyRegularFile(t *testing.T) {
	for _, kind := range []string{"regular file", "regular empty file", "file"} {
		if !(appDataStat{kind: kind}).regular() {
			t.Fatalf("expected %q to be regular", kind)
		}
	}
	for _, kind := range []string{"directory", "symbolic link", "fifo"} {
		if (appDataStat{kind: kind}).regular() {
			t.Fatalf("expected %q not to be regular", kind)
		}
	}
}
