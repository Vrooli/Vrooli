package androidadb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type appDataWriteRunner struct {
	files   map[string][]byte
	staging map[string][]byte
	stats   map[string]string
	modes   map[string]string
	running bool
	calls   []string
}

func newAppDataWriteRunner(files map[string][]byte) *appDataWriteRunner {
	return &appDataWriteRunner{files: files, staging: map[string][]byte{}, modes: map[string]string{}}
}

type helperRequest struct {
	Mode            string   `json:"mode"`
	Statements      []string `json:"statements"`
	ExpectedChanges *int64   `json:"expected_changes"`
	BackupPath      string   `json:"backup_path"`
	Query           string   `json:"query"`
	MaxRows         int      `json:"max_rows"`
	MaxBytes        int      `json:"max_bytes"`
}

type helperResponse struct {
	Error         string   `json:"error,omitempty"`
	Code          string   `json:"code,omitempty"`
	RowsAffected  int64    `json:"rows_affected,omitempty"`
	Integrity     string   `json:"integrity,omitempty"`
	Verified      bool     `json:"verified,omitempty"`
	BackupBytes   uint64   `json:"backup_bytes,omitempty"`
	BackupSHA256  string   `json:"backup_sha256,omitempty"`
	WrittenBytes  uint64   `json:"written_bytes,omitempty"`
	WrittenSHA256 string   `json:"written_sha256,omitempty"`
	Columns       []string `json:"columns,omitempty"`
	Rows          [][]any  `json:"rows,omitempty"`
	Truncated     bool     `json:"truncated,omitempty"`
}

func (r *appDataWriteRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.RunBounded(ctx, name, 1<<30, args...)
}

func (r *appDataWriteRunner) RunBounded(_ context.Context, name string, _ int, args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	if name != "adb" || len(args) < 3 || args[0] != "-s" {
		return nil, fmt.Errorf("unexpected command: %s %v", name, args)
	}
	args = args[2:]
	switch args[0] {
	case "push":
		data, err := os.ReadFile(args[1])
		if err != nil {
			return nil, err
		}
		r.staging[args[2]] = data
		return nil, nil
	case "shell":
		rest := args[1:]
		if len(rest) == 0 {
			return nil, errors.New("missing shell command")
		}
		switch rest[0] {
		case "pidof":
			if r.running {
				return []byte("4242\n"), nil
			}
			return nil, errors.New("exit status 1")
		case "chmod":
			return nil, nil
		case "rm":
			delete(r.staging, rest[len(rest)-1])
			return nil, nil
		case "run-as":
			return r.runAs(rest[1], rest[2:])
		}
	}
	return nil, fmt.Errorf("unexpected adb args %v", args)
}

func (r *appDataWriteRunner) runAs(pkg string, cmd []string) ([]byte, error) {
	if len(cmd) == 0 {
		return nil, errors.New("missing run-as command")
	}
	switch cmd[0] {
	case "sh":
		if len(cmd) < 5 || cmd[1] != "-c" {
			return nil, fmt.Errorf("unexpected run-as shell %v", cmd)
		}
		script := cmd[2]
		if strings.Contains(script, "SqliteHelper") {
			if len(cmd) < 7 {
				return nil, fmt.Errorf("unexpected helper command %v", cmd)
			}
			dexAbs := strings.Trim(cmd[4], "'")
			dbAbs := strings.Trim(cmd[5], "'")
			reqAbs := strings.Trim(cmd[6], "'")
			prefix := "/data/data/" + pkg + "/"
			if !strings.HasPrefix(dexAbs, prefix) || !strings.HasPrefix(dbAbs, prefix) || !strings.HasPrefix(reqAbs, prefix) {
				return nil, fmt.Errorf("helper paths leave app data: %v", cmd[4:7])
			}
			dexRel := strings.TrimPrefix(dexAbs, prefix)
			if _, ok := r.files[dexRel]; !ok {
				return nil, errors.New("helper dex missing")
			}
			return r.simulateHelper(pkg, strings.TrimPrefix(dbAbs, prefix), strings.TrimPrefix(reqAbs, prefix))
		}
		if strings.Contains(script, "tail -c") {
			if len(cmd) < 7 {
				return nil, fmt.Errorf("unexpected slice command %v", cmd)
			}
			target := strings.Trim(cmd[4], "'")
			offsetPlusOne, err := strconv.Atoi(cmd[5])
			if err != nil || offsetPlusOne < 1 {
				return nil, errors.New("bad slice offset")
			}
			count, err := strconv.Atoi(cmd[6])
			if err != nil || count < 0 {
				return nil, errors.New("bad slice count")
			}
			data, ok := r.files[target]
			if !ok {
				return nil, errors.New("slice source missing")
			}
			start := offsetPlusOne - 1
			if start >= len(data) {
				return []byte{}, nil
			}
			end := start + count
			if end > len(data) {
				end = len(data)
			}
			return append([]byte(nil), data[start:end]...), nil
		}
		target := strings.Trim(cmd[4], "'")
		if strings.Contains(script, "if [ -L") {
			if stat, ok := r.stats[target]; ok {
				return []byte(stat + "\n"), nil
			}
			data, ok := r.files[target]
			if !ok {
				return nil, errors.New("exit status 1")
			}
			return []byte(fmt.Sprintf("%d|regular file\n", len(data))), nil
		}
		return nil, fmt.Errorf("unexpected run-as script %q", script)
	case "head":
		target := cmd[len(cmd)-1]
		data, ok := r.files[target]
		if !ok {
			return nil, errors.New("exit status 1")
		}
		return append([]byte(nil), data...), nil
	case "cat":
		data, ok := r.files[cmd[len(cmd)-1]]
		if !ok {
			return nil, errors.New("exit status 1")
		}
		return append([]byte(nil), data...), nil
	case "chmod":
		if len(cmd) < 3 {
			return nil, errors.New("chmod missing mode or path")
		}
		r.modes[cmd[2]] = cmd[1]
		return nil, nil
	case "cp":
		src, dst := cmd[1], cmd[2]
		data, ok := r.staging[src]
		if !ok {
			data, ok = r.files[src]
		}
		if !ok {
			return nil, errors.New("cp source missing")
		}
		r.files[dst] = append([]byte(nil), data...)
		return nil, nil
	case "mv":
		src, dst := cmd[1], cmd[2]
		data, ok := r.files[src]
		if !ok {
			return nil, errors.New("mv source missing")
		}
		r.files[dst] = data
		delete(r.files, src)
		return nil, nil
	case "rm":
		for _, arg := range cmd[1:] {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			delete(r.files, arg)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected run-as command %v", cmd)
}

func digestBytes(data []byte) (string, uint64) {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), uint64(len(data))
}

func (r *appDataWriteRunner) simulateHelper(pkg, dbRel, reqRel string) ([]byte, error) {
	raw, ok := r.files[reqRel]
	if !ok {
		return nil, errors.New("helper request missing")
	}
	var request helperRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	resRel := reqRel + ".result"
	respond := func(response helperResponse, exitErr error) ([]byte, error) {
		payload, err := json.Marshal(response)
		if err != nil {
			return nil, err
		}
		r.files[resRel] = payload
		return nil, exitErr
	}
	tempDir, err := os.MkdirTemp("", "dc-helper-test-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)
	copyLive := func() (string, error) {
		for _, suffix := range []string{"", "-wal", "-journal"} {
			data, ok := r.files[dbRel+suffix]
			if !ok {
				continue
			}
			target := filepath.Join(tempDir, dbRel+suffix)
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return "", err
			}
			if err := os.WriteFile(target, data, 0o600); err != nil {
				return "", err
			}
		}
		return filepath.Join(tempDir, dbRel), nil
	}
	switch request.Mode {
	case "backup":
		prefix := "/data/data/" + pkg + "/"
		if !strings.HasPrefix(request.BackupPath, prefix) {
			return respond(helperResponse{Error: "backup path must stay beside the database", Code: "helper_failed"}, errors.New("exit status 1"))
		}
		backupRel := strings.TrimPrefix(request.BackupPath, prefix)
		livePath, err := copyLive()
		if err != nil {
			return nil, err
		}
		if err := appdata.CheckpointSQLiteSnapshot(context.Background(), livePath); err != nil {
			return respond(helperResponse{Error: err.Error(), Code: "helper_failed"}, errors.New("exit status 1"))
		}
		checkpointed, err := os.ReadFile(livePath)
		if err != nil {
			return nil, err
		}
		r.files[dbRel] = append([]byte(nil), checkpointed...)
		delete(r.files, dbRel+"-wal")
		delete(r.files, dbRel+"-journal")
		delete(r.files, dbRel+"-shm")
		r.files[backupRel] = append([]byte(nil), checkpointed...)
		digest, size := digestBytes(checkpointed)
		return respond(helperResponse{BackupBytes: size, BackupSHA256: digest}, nil)
	case "query":
		livePath, err := copyLive()
		if err != nil {
			return nil, err
		}
		result, err := appdata.QuerySQLiteSnapshot(context.Background(), livePath, request.Query, request.MaxRows, request.MaxBytes)
		if err != nil {
			code := "helper_failed"
			switch {
			case errors.Is(err, appdata.ErrQueryTooLarge):
				code = "query_too_large"
			case errors.Is(err, appdata.ErrNotSQLite), strings.Contains(strings.ToLower(err.Error()), "not a database"):
				code = "not_sqlite"
			}
			return respond(helperResponse{Error: err.Error(), Code: code}, errors.New("exit status 1"))
		}
		return respond(helperResponse{Columns: result.Columns, Rows: result.Rows, Truncated: result.Truncated}, nil)
	case "write":
		if len(request.Statements) == 0 {
			return respond(helperResponse{Error: "no statements supplied", Code: "helper_failed"}, errors.New("exit status 1"))
		}
		livePath, err := copyLive()
		if err != nil {
			return nil, err
		}
		var result appdata.WriteResult
		if len(request.Statements) == 1 {
			result, err = appdata.ExecuteSQLiteWriteSnapshot(context.Background(), livePath, request.Statements[0], request.ExpectedChanges)
		} else {
			result, err = appdata.ExecuteSQLiteWriteStatementsSnapshot(context.Background(), livePath, request.Statements)
		}
		if err != nil {
			code := "helper_failed"
			if errors.Is(err, appdata.ErrUnexpectedChanges) {
				code = "unexpected_changes"
			}
			return respond(helperResponse{Error: err.Error(), Code: code, RowsAffected: result.RowsAffected}, errors.New("exit status 1"))
		}
		written, err := os.ReadFile(livePath)
		if err != nil {
			return nil, err
		}
		r.files[dbRel] = append([]byte(nil), written...)
		delete(r.files, dbRel+"-wal")
		delete(r.files, dbRel+"-journal")
		delete(r.files, dbRel+"-shm")
		digest, size := digestBytes(written)
		return respond(helperResponse{
			RowsAffected: result.RowsAffected, Integrity: "ok", Verified: result.Verified,
			WrittenBytes: size, WrittenSHA256: digest,
		}, nil)
	}
	return respond(helperResponse{Error: "unknown helper mode", Code: "helper_failed"}, errors.New("exit status 1"))
}

func assertNoHelperFiles(t *testing.T, runner *appDataWriteRunner) {
	t.Helper()
	for key := range runner.files {
		require.NotContains(t, key, ".dc-helper-", "helper staging files must be removed")
		require.NotContains(t, key, ".dc-new-")
		require.NotContains(t, key, ".dc-old-")
	}
}

func assertHelperDexReadOnly(t *testing.T, runner *appDataWriteRunner) {
	t.Helper()
	found := false
	for path, mode := range runner.modes {
		if strings.Contains(path, ".dc-helper-") && strings.HasSuffix(path, ".dex") {
			require.Equal(t, "400", mode, "Android 14+ refuses writable dex files loaded through app_process")
			found = true
		}
	}
	require.True(t, found, "helper dex must be staged before execution")
}

func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "meta.db")
	writeSQLiteFixture(t, path)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func TestWriteAppDataSQLiteRunsOnDeviceTransactionWithBackupAndVerifiedDigests(t *testing.T) {
	original := fixtureBytes(t)
	runner := newAppDataWriteRunner(map[string][]byte{"databases/meta.db": append([]byte(nil), original...)})
	adapter := NewWithRunner(runner, "usb")
	one := int64(1)
	result, err := adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{Statement: "UPDATE items SET name = 'updated' WHERE id = 1", ExpectedChanges: &one})
	require.NoError(t, err)
	require.Equal(t, int64(1), result.RowsAffected)
	require.True(t, result.Verified)
	require.Equal(t, "on-device", result.WriteAuthority)
	require.Equal(t, "/data/data/com.example.app/databases/meta.db", result.Path)
	require.Contains(t, result.BackupPath, "/data/data/com.example.app/databases/meta.db.dc-backup-")
	assertNoHelperFiles(t, runner)
	assertHelperDexReadOnly(t, runner)
	writtenDigest, writtenSize := digestBytes(runner.files["databases/meta.db"])
	require.Equal(t, writtenSize, result.BytesWritten)
	require.Equal(t, writtenDigest, result.WrittenSHA256)
	require.NotEqual(t, original, runner.files["databases/meta.db"])

	query, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", "SELECT name FROM items ORDER BY id", 10, 0, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"updated"}, {"beta"}}, query.Rows)

	backupPath := strings.TrimPrefix(result.BackupPath, "/data/data/com.example.app/")
	backupBytes, ok := runner.files[backupPath]
	require.True(t, ok)
	backupDigest, backupSize := digestBytes(backupBytes)
	require.Equal(t, backupSize, result.BackupBytes)
	require.Equal(t, backupSize, result.SnapshotBytes)
	require.Equal(t, backupDigest, result.BackupSHA256)
	require.Equal(t, backupDigest, result.SnapshotSHA256)
	backupFile := filepath.Join(t.TempDir(), "backup.db")
	require.NoError(t, os.WriteFile(backupFile, backupBytes, 0o600))
	backupQuery, err := appdata.QuerySQLiteSnapshot(context.Background(), backupFile, "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, backupQuery.Rows, "backup retains the complete pre-write database")

	backupsBefore := countBackups(runner)
	mismatch := int64(5)
	before := append([]byte(nil), runner.files["databases/meta.db"]...)
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items WHERE id = 2", ExpectedChanges: &mismatch})
	require.ErrorIs(t, err, appdata.ErrUnexpectedChanges)
	require.Equal(t, before, runner.files["databases/meta.db"], "failed expectation leaves the device database untouched")
	require.Equal(t, backupsBefore, countBackups(runner), "failed write must not retain a new backup")
	assertNoHelperFiles(t, runner)

	runner.running = true
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items WHERE id = 2"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "is running")
	runner.running = false
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{Statement: "SELECT * FROM items"})
	require.ErrorIs(t, err, appdata.ErrInvalidWriteStatement)
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "../meta.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items"})
	require.Error(t, err)
}

func countBackups(runner *appDataWriteRunner) int {
	count := 0
	for key := range runner.files {
		if strings.Contains(key, ".dc-backup-") {
			count++
		}
	}
	return count
}

func TestWriteAppDataSQLiteCheckpointsWALDatabaseOnDevice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wal.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('alpha'), ('beta');`)
	require.NoError(t, err)
	mainBytes, err := os.ReadFile(path)
	require.NoError(t, err)
	walBytes, err := os.ReadFile(path + "-wal")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	runner := newAppDataWriteRunner(map[string][]byte{
		"databases/wal.db":     append([]byte(nil), mainBytes...),
		"databases/wal.db-wal": append([]byte(nil), walBytes...),
	})
	adapter := NewWithRunner(runner, "usb")
	one := int64(1)
	result, err := adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/wal.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items WHERE id = 2", ExpectedChanges: &one})
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.NotContains(t, runner.files, "databases/wal.db-wal")
	assertNoHelperFiles(t, runner)
	query, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/wal.db", "SELECT name FROM items ORDER BY id", 10, 0, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}}, query.Rows)
	backupPath := strings.TrimPrefix(result.BackupPath, "/data/data/com.example.app/")
	require.Equal(t, uint64(len(runner.files[backupPath])), result.BackupBytes)
	backupFile := filepath.Join(t.TempDir(), "backup.db")
	require.NoError(t, os.WriteFile(backupFile, runner.files[backupPath], 0o600))
	backupQuery, err := appdata.QuerySQLiteSnapshot(context.Background(), backupFile, "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, backupQuery.Rows)
}

func digestAppDataBytes(t *testing.T, data []byte) appdata.FileDigest {
	t.Helper()
	path := filepath.Join(t.TempDir(), "digest.bin")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	digest, err := appdata.DigestFile(path, appdata.MaxSQLiteSnapshotBytes)
	require.NoError(t, err)
	return digest
}

func TestWriteAppDataSQLiteHandlesLargeDatabaseOnDeviceWithBoundedLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, payload BLOB); INSERT INTO items(payload) VALUES (zeroblob(?));`, 33<<20)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Greater(t, len(original), 32<<20)

	runner := newAppDataWriteRunner(map[string][]byte{"databases/large.db": append([]byte(nil), original...)})
	adapter := NewWithRunner(runner, "usb")
	one := int64(1)
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/large.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &one})
	require.ErrorIs(t, err, appdata.ErrSnapshotTooLarge)
	assertNoHelperFiles(t, runner)
	require.Equal(t, original, runner.files["databases/large.db"])

	var progress []appdata.WriteProgress
	writeCtx := appdata.WithWriteProgress(context.Background(), func(item appdata.WriteProgress) {
		progress = append(progress, item)
	})
	result, err := adapter.WriteAppDataSQLite(writeCtx, "com.example.app", "databases/large.db", strategy.AppDataSQLiteWriteSpec{Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &one, MaxSnapshotBytes: 64 << 20})
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.Equal(t, int64(1), result.RowsAffected)
	require.Equal(t, "on-device", result.WriteAuthority)
	require.Equal(t, uint64(64<<20), result.SnapshotLimitBytes)
	assertNoHelperFiles(t, runner)

	backupPath := strings.TrimPrefix(result.BackupPath, "/data/data/com.example.app/")
	backupDigest := digestAppDataBytes(t, runner.files[backupPath])
	require.Equal(t, backupDigest.SizeBytes, result.BackupBytes)
	require.Equal(t, backupDigest.SizeBytes, result.SnapshotBytes)
	require.Equal(t, backupDigest.SHA256, result.BackupSHA256)
	require.Equal(t, backupDigest.SHA256, result.SnapshotSHA256)
	newDigest := digestAppDataBytes(t, runner.files["databases/large.db"])
	require.Equal(t, newDigest.SizeBytes, result.BytesWritten)
	require.Equal(t, newDigest.SHA256, result.WrittenSHA256)

	stages := map[string]bool{}
	backupDone := uint64(0)
	verifiedDone := uint64(0)
	for _, item := range progress {
		stages[item.Stage] = true
		if item.Stage == "backup" && item.BytesDone > backupDone {
			backupDone = item.BytesDone
		}
		if item.Stage == "verify" && item.BytesDone > verifiedDone {
			verifiedDone = item.BytesDone
		}
	}
	for _, stage := range []string{"backup", "write", "verify"} {
		require.True(t, stages[stage], "missing stage %q in %+v", stage, progress)
	}
	require.Equal(t, result.BackupBytes, backupDone)
	require.Equal(t, result.BytesWritten, verifiedDone)

	backupFile := filepath.Join(t.TempDir(), "backup.db")
	require.NoError(t, os.WriteFile(backupFile, runner.files[backupPath], 0o600))
	backupQuery, err := appdata.QuerySQLiteSnapshot(context.Background(), backupFile, "SELECT count(*) AS n FROM items", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, backupQuery.Rows)
	newFile := filepath.Join(t.TempDir(), "new.db")
	require.NoError(t, os.WriteFile(newFile, runner.files["databases/large.db"], 0o600))
	newQuery, err := appdata.QuerySQLiteSnapshot(context.Background(), newFile, "SELECT count(*) AS n FROM items", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(0)}}, newQuery.Rows)
}

func TestWriteAppDataSQLiteAppliesAtomicMigrationAndRollsBackFailures(t *testing.T) {
	original := fixtureBytes(t)
	runner := newAppDataWriteRunner(map[string][]byte{"databases/meta.db": append([]byte(nil), original...)})
	adapter := NewWithRunner(runner, "usb")
	result, err := adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{
		Statements: []string{
			"CREATE TABLE audit (id INTEGER PRIMARY KEY, note TEXT)",
			"INSERT INTO audit(note) VALUES ('migrated')",
		},
	})
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.Equal(t, int64(1), result.RowsAffected)
	assertNoHelperFiles(t, runner)
	query, err := adapter.QueryAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", "SELECT note FROM audit", 10, 0, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"migrated"}}, query.Rows)

	backupsBefore := countBackups(runner)
	before := append([]byte(nil), runner.files["databases/meta.db"]...)
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{
		Statements: []string{
			"DELETE FROM items WHERE id = 1",
			"INSERT INTO missing_table (id) VALUES (1)",
		},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "no such table")
	require.Equal(t, before, runner.files["databases/meta.db"], "failed migration rolls back and leaves live database untouched")
	require.Equal(t, backupsBefore, countBackups(runner), "failed migration removes its pre-write backup")
	assertNoHelperFiles(t, runner)

	expected := int64(1)
	_, err = adapter.WriteAppDataSQLite(context.Background(), "com.example.app", "databases/meta.db", strategy.AppDataSQLiteWriteSpec{
		Statements:      []string{"DELETE FROM items WHERE id = 1"},
		ExpectedChanges: &expected,
	})
	require.ErrorIs(t, err, appdata.ErrInvalidWriteStatement)
}
