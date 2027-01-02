package main

import (
	"bytes"
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	"web-console/internal/filepreview"
)

func (s *Server) serveSQLiteSnapshot(w http.ResponseWriter, r *http.Request, entry *filepreview.Entry) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if entry.Kind != filepreview.KindDatabase {
		writeRequestCatalogError(w, r, "file_preview.sqlite_snapshot", "invalid_argument", "Preview is not a SQLite database")
		return
	}
	var data []byte
	var err error
	if entry.RootID != "" {
		err = s.filePreviews.Fresh(entry)
		data = entry.Data
		if int64(len(data)) > filepreview.MaxSQLiteBytes {
			err = filepreview.ErrSQLiteLimit
		}
	} else {
		data, err = filepreview.SQLiteSnapshot(r.Context(), entry.ResolvedPath, entry.SizeBytes, entry.ModTimeUnixNano)
	}
	if err != nil {
		code := "file_reference_unresolvable"
		message := "SQLite snapshot is unavailable"
		var fe *filepreview.Error
		switch {
		case errors.Is(err, filepreview.ErrSQLiteLimit):
			code = "file_reference_too_large"
			message = "SQLite database is too large to snapshot"
		case errors.Is(err, filepreview.ErrSQLiteBusy):
			code = "dependency_unavailable"
			h.Set("Retry-After", "2")
		case errors.Is(err, context.DeadlineExceeded):
			code = "dependency_timeout"
		case errors.As(err, &fe) && fe.Code == filepreview.CodeStale:
			code = "conflict"
			message = "SQLite file changed since preview was opened; reopen to refresh"
		}
		writeRequestCatalogFailure(w, r, "file_preview.sqlite_snapshot", code, message, err)
		return
	}
	h.Set("Content-Type", "application/vnd.sqlite3")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": sanitizeContentDispositionFilename(entry.Basename)}))
	h.Set("X-Preview-Snapshot-Time", time.Now().UTC().Format(time.RFC3339))
	servePreviewContent(w, r, entry.Basename, time.Time{}, bytes.NewReader(data))
}
