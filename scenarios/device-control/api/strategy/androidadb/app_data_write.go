package androidadb

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// WriteAppDataSQLite applies one governed write or bounded atomic migration to
// a SQLite database below an Android package's declared data directory using
// an on-device transactional authority. It requires the application process to
// be stopped, stages the pinned source-built SQLite helper dex inside the
// application sandbox, checkpoints and copies a complete pre-write backup on
// the device, applies the statements in one SQLite transaction as the app UID,
// verifies integrity before commit, checkpoints the result and reports
// device-side digests. The live database is changed by SQLite itself on the
// device; no host snapshot is copied back or replacement file pushed.
func (a *Adapter) WriteAppDataSQLite(ctx context.Context, packageName, relativePath string, request strategy.AppDataSQLiteWriteSpec) (strategy.AppDataWriteResult, error) {
	if len(packageName) > 256 || !applicationIdentityPattern.MatchString(packageName) {
		return strategy.AppDataWriteResult{}, fmt.Errorf("app-data write requires one exact package identity")
	}
	normalized, err := safeAppDataPath(relativePath)
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	if normalized == "" {
		return strategy.AppDataWriteResult{}, appdata.ErrInvalidPath
	}
	spec := appdata.WriteSpec{
		Statement: request.Statement, Statements: append([]string(nil), request.Statements...),
		ExpectedChanges: request.ExpectedChanges, MaxSnapshotBytes: request.MaxSnapshotBytes,
	}
	if err := spec.Validate(); err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	limit, err := appdata.NormalizeSnapshotLimit(request.MaxSnapshotBytes)
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	if err := verifyAppDataHelperPin(); err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	running, err := a.appDataProcessRunning(ctx, packageName)
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	if running {
		return strategy.AppDataWriteResult{}, fmt.Errorf("application %q is running; stop it before writing its SQLite database", packageName)
	}
	image, err := a.statAppDataSQLite(ctx, packageName, normalized, uint64(limit))
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	statements := spec.Statements
	if len(statements) == 0 {
		statements = []string{spec.Statement}
	}

	session, err := a.newAppDataHelperSession(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	defer session.Close()
	backupRel := normalized + ".dc-backup-" + sessionSuffix(session)
	backupAbs := "/data/data/" + packageName + "/" + backupRel
	committed := false
	defer func() {
		if !committed {
			a.cleanupAppDataFiles(packageName, backupRel)
		}
	}()

	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{Stage: "backup", BytesTotal: image.totalBytes})
	backupResponse, err := session.run(ctx, appDataHelperRequest{Mode: "backup", BackupPath: backupAbs})
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	if backupResponse.BackupBytes == 0 || !validSHA256(backupResponse.BackupSHA256) {
		return strategy.AppDataWriteResult{}, fmt.Errorf("Android on-device SQLite backup returned incomplete digest evidence")
	}
	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{
		Stage: "backup", BytesDone: backupResponse.BackupBytes, BytesTotal: backupResponse.BackupBytes,
	})

	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{Stage: "write", BytesTotal: image.totalBytes})
	writeResponse, err := session.run(ctx, appDataHelperRequest{
		Mode: "write", Statements: statements, ExpectedChanges: spec.ExpectedChanges,
	})
	if err != nil {
		return strategy.AppDataWriteResult{}, err
	}
	if !writeResponse.Verified || !strings.EqualFold(strings.TrimSpace(writeResponse.Integrity), "ok") ||
		writeResponse.WrittenBytes == 0 || !validSHA256(writeResponse.WrittenSHA256) {
		return strategy.AppDataWriteResult{}, fmt.Errorf("Android on-device SQLite write returned incomplete verification evidence")
	}
	committed = true
	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{
		Stage: "verify", BytesDone: writeResponse.WrittenBytes, BytesTotal: writeResponse.WrittenBytes,
	})

	dataDir := "/data/data/" + packageName
	result := strategy.AppDataWriteResult{
		Package: packageName, DataDir: dataDir,
		Path:          dataDir + "/" + normalized,
		BackupPath:    dataDir + "/" + backupRel,
		RowsAffected:  writeResponse.RowsAffected,
		SnapshotBytes: backupResponse.BackupBytes, SnapshotSHA256: backupResponse.BackupSHA256,
		BackupBytes: backupResponse.BackupBytes, BackupSHA256: backupResponse.BackupSHA256,
		BytesWritten: writeResponse.WrittenBytes, WrittenSHA256: writeResponse.WrittenSHA256,
		SnapshotLimitBytes: uint64(limit), Verified: writeResponse.Verified,
		WriteAuthority: appDataWriteAuthority,
	}
	stat, statErr := a.statAppDataFile(ctx, packageName, normalized)
	if statErr != nil || !stat.regular() || stat.size != writeResponse.WrittenBytes {
		result.Verified = false
		return result, fmt.Errorf("Android app-data write completed but the written size could not be verified; backup is %s; inspect before retrying", result.BackupPath)
	}
	return result, nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (a *Adapter) appDataProcessRunning(ctx context.Context, packageName string) (bool, error) {
	output, err := a.runner.Run(ctx, "adb", a.args("shell", "pidof", packageName)...)
	if strings.TrimSpace(string(output)) != "" {
		return true, nil
	}
	if err != nil && ctx.Err() != nil {
		return false, ctx.Err()
	}
	// pidof exits non-zero when no process matches; that is the stopped state.
	return false, nil
}

func (a *Adapter) runAs(ctx context.Context, packageName string, args ...string) error {
	command := append([]string{"shell", "run-as", packageName}, args...)
	_, err := a.runner.Run(ctx, "adb", a.args(command...)...)
	return err
}
