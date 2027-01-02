package androidadb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb/appdatahelper"
)

const (
	appDataHelperMainClass      = "com.vrooli.devicecontrol.appdata.SqliteHelper"
	appDataHelperMaxOutputBytes = 16 * 1024
	// appDataHelperMaxResponseBytes covers the largest allowed query result
	// payload plus JSON metadata.
	appDataHelperMaxResponseBytes = appdata.MaxQueryBytes + 64*1024
	// appDataHelperScript runs the pinned helper dex from inside the app's own
	// UID with Android's SQLite engine. $1 is the app-owned dex path, $2 the
	// database, $3 the request JSON path; user input never enters the script.
	appDataHelperScript   = `CLASSPATH="$1" app_process /system/bin ` + appDataHelperMainClass + ` "$2" "$3"`
	appDataWriteAuthority = appdata.WriteAuthorityOnDevice
	appDataQueryAuthority = appdata.QueryAuthorityOnDevice
)

type appDataHelperRequest struct {
	Mode            string   `json:"mode"`
	Statements      []string `json:"statements,omitempty"`
	ExpectedChanges *int64   `json:"expected_changes,omitempty"`
	BackupPath      string   `json:"backup_path,omitempty"`
	Query           string   `json:"query,omitempty"`
	MaxRows         int      `json:"max_rows,omitempty"`
	MaxBytes        int      `json:"max_bytes,omitempty"`
}

type appDataHelperResponse struct {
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

// appDataHelperSession owns one staged pinned helper dex and its temporary
// request/result files inside the application's declared data directory. Close
// removes the app-side helper files, the /data/local/tmp staging files and the
// host temp directory; a caller's persistent output (for example a write
// backup) is managed separately.
type appDataHelperSession struct {
	adapter     *Adapter
	packageName string
	suffix      string
	tempDir     string

	stagingDex string
	stagingReq string
	dexRel     string
	reqRel     string
	resRel     string
	dexAbs     string
	dbAbs      string
	reqAbs     string
	closed     bool
}

func verifyAppDataHelperPin() error {
	if got := appdatahelper.Digest(); got != appdatahelper.DexSHA256 {
		return fmt.Errorf("embedded Android SQLite helper digest %s does not match the pinned digest", got)
	}
	return nil
}

func (a *Adapter) newAppDataHelperSession(ctx context.Context, packageName, normalized string) (*appDataHelperSession, error) {
	if err := verifyAppDataHelperPin(); err != nil {
		return nil, err
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	helperBase := normalized + ".dc-helper-" + suffix
	s := &appDataHelperSession{
		adapter: a, packageName: packageName, suffix: suffix,
		stagingDex: "/data/local/tmp/device-control-appdata-" + suffix + "-helper.dex",
		stagingReq: "/data/local/tmp/device-control-appdata-" + suffix + "-helper-request.json",
		dexRel:     helperBase + ".dex",
		reqRel:     helperBase + ".request.json",
	}
	s.resRel = s.reqRel + ".result"
	dataDir := "/data/data/" + packageName
	s.dexAbs = dataDir + "/" + s.dexRel
	s.dbAbs = dataDir + "/" + normalized
	s.reqAbs = dataDir + "/" + s.reqRel
	tempDir, err := os.MkdirTemp("", "device-control-appdata-helper-")
	if err != nil {
		return nil, err
	}
	s.tempDir = tempDir
	cleanupOnError := true
	defer func() {
		if cleanupOnError {
			s.Close()
		}
	}()
	dexLocal := filepath.Join(tempDir, "helper.dex")
	if err := os.WriteFile(dexLocal, appdatahelper.Dex, 0o600); err != nil {
		return nil, err
	}
	if err := a.pushAppDataFile(ctx, packageName, dexLocal, s.stagingDex, s.dexRel, uint64(len(appdatahelper.Dex)), "400"); err != nil {
		return nil, fmt.Errorf("stage Android SQLite helper: %w", err)
	}
	cleanupOnError = false
	return s, nil
}

func sessionSuffix(session *appDataHelperSession) string { return session.suffix }

func (s *appDataHelperSession) Close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	if s.adapter != nil && s.packageName != "" {
		s.adapter.cleanupAppDataFiles(s.packageName, s.dexRel, s.reqRel, s.resRel)
		s.adapter.cleanupAppDataStaging(s.stagingDex, s.stagingReq)
	}
	if s.tempDir != "" {
		_ = os.RemoveAll(s.tempDir)
	}
}

func (s *appDataHelperSession) run(ctx context.Context, request appDataHelperRequest) (appDataHelperResponse, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return appDataHelperResponse{}, err
	}
	requestLocal := filepath.Join(s.tempDir, "request.json")
	if err := os.WriteFile(requestLocal, payload, 0o600); err != nil {
		return appDataHelperResponse{}, err
	}
	if err := s.adapter.pushAppDataFile(ctx, s.packageName, requestLocal, s.stagingReq, s.reqRel, uint64(len(payload)), "600"); err != nil {
		return appDataHelperResponse{}, fmt.Errorf("stage Android SQLite helper request: %w", err)
	}
	output, runErr := s.adapter.boundedCommand(ctx, appDataHelperMaxOutputBytes, "shell", "run-as", s.packageName, "sh", "-c",
		shellQuote(appDataHelperScript), "sh", shellQuote(s.dexAbs), shellQuote(s.dbAbs), shellQuote(s.reqAbs))
	resultData, readErr := s.adapter.boundedCommand(ctx, appDataHelperMaxResponseBytes, "shell", "run-as", s.packageName, "cat", s.resRel)
	if readErr != nil {
		if runErr != nil {
			return appDataHelperResponse{}, fmt.Errorf("Android on-device SQLite helper failed: %w: %s", runErr, strings.TrimSpace(string(output)))
		}
		return appDataHelperResponse{}, fmt.Errorf("read Android on-device SQLite helper result: %w", readErr)
	}
	response, parseErr := decodeAppDataHelperResponse(resultData)
	if parseErr != nil {
		return appDataHelperResponse{}, fmt.Errorf("parse Android on-device SQLite helper result: %w", parseErr)
	}
	if response.Error != "" {
		switch response.Code {
		case "unexpected_changes":
			return response, fmt.Errorf("%w: %s", appdata.ErrUnexpectedChanges, response.Error)
		case "query_too_large":
			return response, fmt.Errorf("%w: %s", appdata.ErrQueryTooLarge, response.Error)
		case "not_sqlite":
			return response, fmt.Errorf("%w: %s", appdata.ErrNotSQLite, response.Error)
		default:
			return response, errors.New(response.Error)
		}
	}
	if runErr != nil {
		return appDataHelperResponse{}, fmt.Errorf("Android on-device SQLite helper failed: %w", runErr)
	}
	return response, nil
}

func decodeAppDataHelperResponse(data []byte) (appDataHelperResponse, error) {
	var response appDataHelperResponse
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return appDataHelperResponse{}, err
	}
	for rowIndex := range response.Rows {
		for cellIndex, cell := range response.Rows[rowIndex] {
			number, ok := cell.(json.Number)
			if !ok {
				continue
			}
			if strings.ContainsAny(number.String(), ".eE") {
				if parsed, err := number.Float64(); err == nil {
					response.Rows[rowIndex][cellIndex] = parsed
					continue
				}
			} else if parsed, err := number.Int64(); err == nil {
				response.Rows[rowIndex][cellIndex] = parsed
				continue
			}
			response.Rows[rowIndex][cellIndex] = number.String()
		}
	}
	return response, nil
}

func (a *Adapter) cleanupAppDataFiles(packageName string, paths ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := append([]string{"shell", "run-as", packageName, "rm", "-f"}, paths...)
	_, _ = a.runner.Run(ctx, "adb", a.args(args...)...)
}

func (a *Adapter) pushAppDataFile(ctx context.Context, packageName, localPath, stagingPath, appTempPath string, expectedSize uint64, mode string) error {
	if _, err := a.runner.Run(ctx, "adb", a.args("push", localPath, stagingPath)...); err != nil {
		return fmt.Errorf("push app-data file to device staging: %w", err)
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "chmod", "644", stagingPath)...); err != nil {
		return fmt.Errorf("make device staging readable: %w", err)
	}
	if err := a.runAs(ctx, packageName, "cp", stagingPath, appTempPath); err != nil {
		return fmt.Errorf("copy staged app-data file into app data: %w", err)
	}
	// Android 14+ rejects a writable dex file loaded through app_process
	// ("Writable dex file ... is not allowed"). The helper dex is therefore
	// staged read-only for the app UID; the app-owned directory still lets
	// cleanup remove it. Request/result JSON stays private to the app.
	if err := a.runAs(ctx, packageName, "chmod", mode, appTempPath); err != nil {
		return fmt.Errorf("set staged app-data file mode: %w", err)
	}
	stat, err := a.statAppDataFile(ctx, packageName, appTempPath)
	if err != nil || !stat.regular() || stat.size != expectedSize {
		return fmt.Errorf("verify staged app-data file size: %v", err)
	}
	return nil
}

func (a *Adapter) cleanupAppDataStaging(paths ...string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, path := range paths {
		_, _ = a.runner.Run(ctx, "adb", a.args("shell", "rm", "-f", path)...)
	}
}
