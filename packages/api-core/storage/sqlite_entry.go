package storage

import (
	"path"
	"strings"
)

// IsSQLiteDatabase reports whether a declared file is a SQLite main database.
// WAL, SHM, and rollback journals inherit the main file's safeguards.
func (e StorageEntry) IsSQLiteDatabase() bool {
	if e.Kind != "file" || (e.Format != "" && e.Format != "sqlite") {
		return false
	}
	locations := []string{e.Subpath, e.Path.Value}
	for _, branch := range e.Path.ByOS {
		if branch != nil {
			locations = append(locations, *branch)
		}
	}
	var hasMain, hasSidecar, knownExtension bool
	for _, location := range locations {
		location = strings.ToLower(location)
		if location == "" {
			continue
		}
		if sqliteSidecarPath(location, e.Format == "sqlite") {
			hasSidecar = true
			continue
		}
		hasMain = true
		knownExtension = knownExtension || HasSQLiteFilenameExtension(location)
	}
	if hasSidecar && !hasMain {
		return false
	}
	return e.Format == "sqlite" || knownExtension
}

func sqliteSidecarPath(location string, declaredSQLite bool) bool {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if base, ok := strings.CutSuffix(location, suffix); ok && (declaredSQLite || HasSQLiteFilenameExtension(base)) {
			return true
		}
	}
	return false
}

// HasSQLiteFilenameExtension recognizes conventional SQLite file locations.
func HasSQLiteFilenameExtension(location string) bool {
	switch strings.ToLower(path.Ext(location)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	default:
		return false
	}
}
