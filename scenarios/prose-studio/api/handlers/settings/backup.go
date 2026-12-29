package settings

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"prose-studio/internal/prose"
)

const maxCopy = 128 << 20

func (s service) backup(w http.ResponseWriter, r *http.Request) {
	var data prose.LibraryCopy
	preview := r.URL.Path == "/api/v1/settings/restore-preview"
	var key string
	if r.Method == "POST" {
		key = r.Header.Get("Idempotency-Key")
		if !readCopy(w, r, key, preview, &data) {
			failure(w, 400, "Choose a complete Prose Studio backup up to 128 MiB.")
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		failure(w, 503, "The library is busy. Please retry.")
		return
	}
	defer tx.Rollback()
	if r.Method == "GET" {
		exportCopy(w, r, tx)
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		failure(w, 400, "Invalid backup.")
		return
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	if preview {
		previewRestore(w, r, tx, digest, data)
		return
	}
	restoreCopy(w, r, tx, key, digest, data)
}
func exportCopy(w http.ResponseWriter, r *http.Request, tx *sql.Tx) {
	data, err := prose.ExportLibrary(r.Context(), tx)
	if err != nil {
		failure(w, 500, "Could not read all library records. No copy was created.")
		return
	}
	if tx.Commit() != nil {
		failure(w, 503, "Backup interrupted. Please retry.")
		return
	}
	raw, err := json.Marshal(data)
	if err != nil || len(raw) > maxCopy {
		failure(w, 413, "Library exceeds the portable copy limit. Use an installation backup.")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="prose-library.json"`)
	_, _ = w.Write(raw)
}

func readCopy(w http.ResponseWriter, r *http.Request, key string, preview bool, data *prose.LibraryCopy) bool {
	return (preview || (key != "" && len(key) <= 128)) && decode(w, r, maxCopy, data) == nil
}

// Exercise the actual ID remapping, reference checks and sample restrictions.
// No operation receipt is written and rollback must finish before confirmation.
func previewRestore(w http.ResponseWriter, r *http.Request, tx *sql.Tx, digest string, data prose.LibraryCopy) {
	if err := prose.RestoreLibrary(r.Context(), tx, data); err != nil {
		failure(w, 400, "The copy contains invalid or incomplete records. Nothing was added.")
		return
	}
	if err := tx.Rollback(); err != nil {
		failure(w, 503, "Validation interrupted. Please retry.")
		return
	}
	summary := map[string]int{"sets": len(data.Corpora), "samples": 0}
	for name, rows := range data.Tables {
		summary[name] = len(rows)
	}
	for _, set := range data.Corpora {
		summary["samples"] += len(set.Samples)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"digest": digest, "summary": summary, "intake": data.Intake != nil})
}

func restoreCopy(w http.ResponseWriter, r *http.Request, tx *sql.Tx, key, digest string, data prose.LibraryCopy) {
	if expected := r.Header.Get("If-Match"); expected != "" && expected != strconv.Quote(digest) {
		failure(w, 412, "This backup changed. Review the file again.")
		return
	}
	result, err := tx.Exec("INSERT OR IGNORE INTO studio_restores(owner,key,digest) VALUES('local',?,?)", key, digest)
	if err == nil {
		if n, _ := result.RowsAffected(); n == 0 {
			var previous string
			if tx.QueryRow("SELECT digest FROM studio_restores WHERE owner='local' AND key=?", key).Scan(&previous) != nil || previous != digest {
				failure(w, 409, "The restore request has changed. Select the file again.")
				return
			}
		} else {
			err = prose.RestoreLibrary(r.Context(), tx, data)
		}
	}
	if err != nil {
		failure(w, 400, "The copy contains invalid or incomplete records. Nothing was added.")
		return
	}
	if tx.Commit() != nil {
		failure(w, 503, "Restore interrupted. Retry with the same file.")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"restored": true})
}
