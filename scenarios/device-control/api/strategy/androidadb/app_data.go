package androidadb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	maxAppDataListingBytes = 512 * 1024
	maxAppDataStatBytes    = 4096
	maxAppDataScriptBytes  = 4096
	// appDataSliceScript reads a bounded byte range without interpolating user
	// input into the shell. $1 is the clean relative path, $2 is offset+1 (for
	// tail -c +N) and $3 is the chunk size.
	appDataSliceScript = `if [ -L "$1" ]; then exit 3; fi; tail -c +"$2" -- "$1" | head -c "$3"`
)

// appDataListScript lists one directory as `t|size|mtime|name` rows using the
// fixed run-as authority. The directory is passed as a positional argument so
// user input is never interpolated into the script.
const appDataListScript = `cd -- "$1" || exit 1; { for f in * .*; do case "$f" in .|..|'*') continue;; esac; if [ -L "$f" ]; then continue; fi; if [ -d "$f" ]; then t=d; else t=f; fi; stat -c "$t|%s|%Y|%n" -- "$f" 2>/dev/null || true; done; } | head -n %d`

const appDataStatScript = `if [ -L "$1" ]; then exit 3; fi; stat -c '%s|%F' -- "$1"`

func (a *Adapter) boundedCommand(ctx context.Context, limit int, args ...string) ([]byte, error) {
	bounded, ok := a.runner.(boundedRunner)
	if !ok {
		return nil, fmt.Errorf("bounded Android app-data reading is unavailable")
	}
	return bounded.RunBounded(ctx, "adb", limit, a.args(args...)...)
}

// safeAppDataPath validates a clean relative path whose segments contain only
// characters safe to pass across the device shell. The platform authority is
// run-as on the package; traversal and symlinks are refused.
func safeAppDataPath(relative string) (string, error) {
	normalized, err := appdata.ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return "", err
	}
	if normalized == "" {
		return "", nil
	}
	for _, part := range strings.Split(normalized, "/") {
		if len(part) > 255 {
			return "", fmt.Errorf("app-data path segment is too long")
		}
		for _, ch := range part {
			safe := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
				ch == '.' || ch == '_' || ch == '-' || ch == '@' || ch == '+' || ch == ',' || ch == '='
			if !safe {
				return "", fmt.Errorf("app-data path segment contains unsupported character %q", ch)
			}
		}
	}
	return normalized, nil
}

type appDataStat struct {
	size uint64
	kind string
}

func (a *Adapter) statAppDataFile(ctx context.Context, packageName, relativePath string) (appDataStat, error) {
	output, err := a.boundedCommand(ctx, maxAppDataStatBytes, "shell", "run-as", packageName, "sh", "-c", shellQuote(appDataStatScript), "sh", shellQuote(relativePath))
	if err != nil {
		return appDataStat{}, err
	}
	parts := strings.SplitN(strings.TrimSpace(string(output)), "|", 2)
	if len(parts) != 2 {
		return appDataStat{}, fmt.Errorf("Android app-data metadata was malformed")
	}
	size, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil {
		return appDataStat{}, fmt.Errorf("Android app-data size was malformed")
	}
	return appDataStat{size: size, kind: strings.ToLower(strings.TrimSpace(parts[1]))}, nil
}

func (s appDataStat) regular() bool {
	kind := strings.ToLower(strings.TrimSpace(s.kind))
	return strings.Contains(kind, "regular") || kind == "file"
}

func (a *Adapter) InspectAppData(ctx context.Context, packageName, relativePath string, limit int) (strategy.AppDataListing, error) {
	if len(packageName) > 256 || !applicationIdentityPattern.MatchString(packageName) {
		return strategy.AppDataListing{}, fmt.Errorf("app-data inspection requires one exact package identity")
	}
	normalized, err := safeAppDataPath(relativePath)
	if err != nil {
		return strategy.AppDataListing{}, err
	}
	if limit <= 0 {
		limit = appdata.DefaultLimit
	}
	if limit > appdata.MaxLimit {
		return strategy.AppDataListing{}, fmt.Errorf("app-data listing limit must be at most %d", appdata.MaxLimit)
	}
	target := "."
	if normalized != "" {
		target = normalized
	}
	script := strings.Replace(appDataListScript, "%d", strconv.Itoa(limit+1), 1)
	if len(script) > maxAppDataScriptBytes {
		return strategy.AppDataListing{}, fmt.Errorf("app-data list script exceeds bound")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := a.boundedCommand(ctx, maxAppDataListingBytes, "shell", "run-as", packageName, "sh", "-c", shellQuote(script), "sh", shellQuote(target))
	if err != nil {
		return strategy.AppDataListing{}, appDataAccessError(packageName, err)
	}
	listing := strategy.AppDataListing{Package: packageName, DataDir: "/data/data/" + packageName}
	if normalized != "" {
		listing.Path = listing.DataDir + "/" + normalized
	} else {
		listing.Path = listing.DataDir
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 4)
		if len(parts) != 4 {
			continue
		}
		kind, name := parts[0], parts[3]
		if kind != "d" && kind != "f" {
			continue
		}
		if !validListedName(name) {
			continue
		}
		size, sizeErr := strconv.ParseUint(parts[1], 10, 64)
		modifiedUnix, timeErr := strconv.ParseInt(parts[2], 10, 64)
		if sizeErr != nil || timeErr != nil {
			continue
		}
		entry := strategy.AppDataEntry{
			Name:       name,
			Path:       listing.Path + "/" + name,
			Directory:  kind == "d",
			SizeBytes:  size,
			ModifiedAt: time.Unix(modifiedUnix, 0).UTC(),
		}
		listing.Entries = append(listing.Entries, entry)
	}
	sort.SliceStable(listing.Entries, func(i, j int) bool { return listing.Entries[i].Name < listing.Entries[j].Name })
	if len(listing.Entries) > limit {
		listing.Entries = listing.Entries[:limit]
		listing.Truncated = true
	}
	return listing, nil
}

func validListedName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 1024 {
		return false
	}
	return !strings.ContainsAny(name, "/\x00\n\r\t")
}

func (a *Adapter) ReadAppDataFile(ctx context.Context, packageName, relativePath string, maxBytes int) (strategy.AppDataFile, error) {
	if len(packageName) > 256 || !applicationIdentityPattern.MatchString(packageName) {
		return strategy.AppDataFile{}, fmt.Errorf("app-data read requires one exact package identity")
	}
	normalized, err := safeAppDataPath(relativePath)
	if err != nil {
		return strategy.AppDataFile{}, err
	}
	if normalized == "" {
		return strategy.AppDataFile{}, appdata.ErrInvalidPath
	}
	if maxBytes <= 0 {
		maxBytes = appdata.DefaultReadBytes
	}
	if maxBytes > appdata.MaxReadBytes {
		return strategy.AppDataFile{}, fmt.Errorf("app-data read limit must be at most %d bytes", appdata.MaxReadBytes)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stat, err := a.statAppDataFile(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataFile{}, appDataAccessError(packageName, err)
	}
	if !stat.regular() {
		return strategy.AppDataFile{}, appdata.ErrNotRegular
	}
	size := stat.size
	// Request one byte past the cap so truncation is detected from the content
	// itself, then report the exact file size from stat.
	output, err := a.boundedCommand(ctx, maxBytes+1, "shell", "run-as", packageName, "head", "-c", strconv.Itoa(maxBytes+1), "--", normalized)
	if err != nil {
		return strategy.AppDataFile{}, appDataAccessError(packageName, err)
	}
	truncated := uint64(len(output)) > uint64(maxBytes) || size > uint64(maxBytes)
	if len(output) > maxBytes {
		output = output[:maxBytes]
	}
	return strategy.AppDataFile{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path: "/data/data/" + packageName + "/" + normalized,
		Data: append([]byte(nil), output...), SizeBytes: size, Truncated: truncated,
	}, nil
}

func (a *Adapter) readAppDataSlice(ctx context.Context, packageName, relativePath string, offset uint64, count int) ([]byte, error) {
	if count <= 0 {
		return []byte{}, nil
	}
	output, err := a.boundedCommand(ctx, count+1, "shell", "run-as", packageName, "sh", "-c", shellQuote(appDataSliceScript), "sh", shellQuote(relativePath), strconv.FormatUint(offset+1, 10), strconv.Itoa(count))
	if err != nil {
		return nil, appDataAccessError(packageName, err)
	}
	if len(output) > count {
		output = output[:count]
	}
	return append([]byte(nil), output...), nil
}

// ExportAppDataChunk reads one resumable chunk of a regular file below the
// package's declared data directory. Offsets above 32 MiB are supported
// without loading the whole file, and the response reports progress, EOF and a
// per-chunk SHA-256 hash. A file whose size changes during the read fails.
func (a *Adapter) ExportAppDataChunk(ctx context.Context, packageName, relativePath string, offset uint64, maxBytes int) (strategy.AppDataExportChunk, error) {
	if len(packageName) > 256 || !applicationIdentityPattern.MatchString(packageName) {
		return strategy.AppDataExportChunk{}, fmt.Errorf("app-data export requires one exact package identity")
	}
	normalized, err := safeAppDataPath(relativePath)
	if err != nil {
		return strategy.AppDataExportChunk{}, err
	}
	if normalized == "" {
		return strategy.AppDataExportChunk{}, appdata.ErrInvalidPath
	}
	maxBytes, err = appdata.NormalizeExportBounds(maxBytes)
	if err != nil {
		return strategy.AppDataExportChunk{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	stat, err := a.statAppDataFile(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataExportChunk{}, appDataAccessError(packageName, err)
	}
	if !stat.regular() {
		return strategy.AppDataExportChunk{}, appdata.ErrNotRegular
	}
	size := stat.size
	if offset > size {
		return strategy.AppDataExportChunk{}, fmt.Errorf("%w: offset %d is past size %d", appdata.ErrInvalidOffset, offset, size)
	}
	remaining := size - offset
	want := uint64(maxBytes)
	if remaining < want {
		want = remaining
	}
	data := []byte{}
	if want > 0 {
		data, err = a.readAppDataSlice(ctx, packageName, normalized, offset, int(want))
		if err != nil {
			return strategy.AppDataExportChunk{}, err
		}
		if uint64(len(data)) != want {
			return strategy.AppDataExportChunk{}, fmt.Errorf("%w: file %q changed during export", appdata.ErrExportChanged, normalized)
		}
	}
	after, err := a.statAppDataFile(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataExportChunk{}, appDataAccessError(packageName, err)
	}
	if after.size != size {
		return strategy.AppDataExportChunk{}, fmt.Errorf("%w: file %q changed size during export", appdata.ErrExportChanged, normalized)
	}
	sum := sha256.Sum256(data)
	next := offset + want
	return strategy.AppDataExportChunk{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path:   "/data/data/" + packageName + "/" + normalized,
		Offset: offset, NextOffset: next, SizeBytes: size, BytesRead: want,
		Data: data, EOF: next >= size, SHA256: hex.EncodeToString(sum[:]),
	}, nil
}

type appDataCompanion struct {
	path string
	size uint64
}

// appDataSQLiteImage is the stat-only view of a live SQLite database plus its
// WAL/journal companions under the declared snapshot bound. It never reads file
// contents and is shared by read snapshots and on-device governed writes.
type appDataSQLiteImage struct {
	main       appDataStat
	companions []appDataCompanion
	totalBytes uint64
}

func (a *Adapter) statAppDataSQLite(ctx context.Context, packageName, normalized string, limitBytes uint64) (appDataSQLiteImage, error) {
	mainStat, err := a.statAppDataFile(ctx, packageName, normalized)
	if err != nil {
		return appDataSQLiteImage{}, appDataAccessError(packageName, err)
	}
	if !mainStat.regular() {
		return appDataSQLiteImage{}, appdata.ErrNotRegular
	}
	if mainStat.size == 0 {
		return appDataSQLiteImage{}, appdata.ErrNotSQLite
	}
	if mainStat.size > limitBytes {
		return appDataSQLiteImage{}, fmt.Errorf("%w: database is %d bytes (limit %d)", appdata.ErrSnapshotTooLarge, mainStat.size, limitBytes)
	}
	image := appDataSQLiteImage{main: mainStat, totalBytes: mainStat.size}
	for _, suffix := range []string{"-wal", "-journal"} {
		path := normalized + suffix
		stat, statErr := a.statAppDataFile(ctx, packageName, path)
		if statErr != nil {
			continue // Most databases have no companion; absence is normal.
		}
		if !stat.regular() {
			return appDataSQLiteImage{}, appdata.ErrNotRegular
		}
		if stat.size > limitBytes-image.totalBytes {
			return appDataSQLiteImage{}, fmt.Errorf("%w: database plus %s is at least %d bytes (limit %d)", appdata.ErrSnapshotTooLarge, suffix, image.totalBytes+stat.size, limitBytes)
		}
		image.totalBytes += stat.size
		image.companions = append(image.companions, appDataCompanion{path: path, size: stat.size})
	}
	return image, nil
}

// QueryAppDataSQLite answers one bounded read-only SQL query against a SQLite
// file below the package's declared data directory using the pinned on-device
// helper. The helper runs inside the app sandbox as the app UID, opens the
// database for reading (falling back to a read-write open only so SQLite can
// recover WAL when a read-only open cannot), executes the already-validated
// SELECT/WITH through a cursor and returns only the bounded rows. The live
// database is not copied to the host and no snapshot size bound applies; the
// legacy maxSnapshotBytes argument is still validated for request compatibility
// but no snapshot is created.
func (a *Adapter) QueryAppDataSQLite(ctx context.Context, packageName, relativePath, query string, maxRows, maxBytes int, maxSnapshotBytes int64) (strategy.AppDataQueryResult, error) {
	if len(packageName) > 256 || !applicationIdentityPattern.MatchString(packageName) {
		return strategy.AppDataQueryResult{}, fmt.Errorf("app-data query requires one exact package identity")
	}
	normalized, err := safeAppDataPath(relativePath)
	if err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	if normalized == "" {
		return strategy.AppDataQueryResult{}, appdata.ErrInvalidPath
	}
	if err := appdata.ValidateSQLiteQuery(query); err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	if maxRows <= 0 {
		maxRows = appdata.DefaultQueryRows
	}
	if maxRows > appdata.MaxQueryRows {
		return strategy.AppDataQueryResult{}, fmt.Errorf("app-data query row limit must be at most %d", appdata.MaxQueryRows)
	}
	if maxBytes <= 0 {
		maxBytes = appdata.DefaultQueryBytes
	}
	if maxBytes > appdata.MaxQueryBytes {
		return strategy.AppDataQueryResult{}, fmt.Errorf("app-data query byte limit must be at most %d", appdata.MaxQueryBytes)
	}
	if _, err := appdata.NormalizeSnapshotLimit(maxSnapshotBytes); err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	if err := verifyAppDataHelperPin(); err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	stat, err := a.statAppDataFile(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataQueryResult{}, appDataAccessError(packageName, err)
	}
	if !stat.regular() {
		return strategy.AppDataQueryResult{}, appdata.ErrNotRegular
	}
	if stat.size == 0 {
		return strategy.AppDataQueryResult{}, appdata.ErrNotSQLite
	}
	session, err := a.newAppDataHelperSession(ctx, packageName, normalized)
	if err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	defer session.Close()
	response, err := session.run(ctx, appDataHelperRequest{
		Mode: "query", Query: query, MaxRows: maxRows, MaxBytes: maxBytes,
	})
	if err != nil {
		return strategy.AppDataQueryResult{}, err
	}
	return strategy.AppDataQueryResult{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path:    "/data/data/" + packageName + "/" + normalized,
		Columns: response.Columns, Rows: response.Rows, Truncated: response.Truncated,
		QueryAuthority: appDataQueryAuthority,
	}, nil
}

func appDataAccessError(packageName string, err error) error {
	return fmt.Errorf("Android app data for package %q is not accessible through run-as (the package must be debuggable or owned by the shell): %w", packageName, err)
}
