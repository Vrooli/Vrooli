package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Each cut, cover or collection has its own revision. Independent edits can
// proceed concurrently, while stale clients cannot replace newer decisions.
type workspaceRecord struct {
	Key      string          `json:"key"`
	Revision int64           `json:"revision"`
	Value    json.RawMessage `json:"value"`
}

func (s *Server) workspace(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	db := s.store.DB()
	if r.Method == http.MethodGet {
		key := r.URL.Query().Get("key")
		prefix := r.URL.Query().Get("prefix")
		rows, err := db.QueryContext(r.Context(), "SELECT key,revision,value FROM workspace WHERE (? = '' OR key = ?) AND instr(key, ?) = 1 ORDER BY key", key, key, prefix)
		if err != nil {
			writeError(w, 500, "read_failed", "Cannot open workspace")
			return
		}
		defer rows.Close()
		records := []workspaceRecord{}
		for rows.Next() {
			var item workspaceRecord
			if rows.Scan(&item.Key, &item.Revision, &item.Value) != nil {
				writeError(w, 500, "read_failed", "Cannot read workspace entry")
				return
			}
			records = append(records, item)
		}
		if rows.Err() != nil {
			writeError(w, 500, "read_failed", "Incomplete workspace")
			return
		}
		writeJSON(w, 200, records)
		return
	}
	var item workspaceRecord
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&item); err != nil || strings.TrimSpace(item.Key) == "" || len(item.Key) > 512 || item.Revision < 0 || len(item.Value) == 0 {
		writeError(w, 400, "invalid_edit", "Expected key, revision and value within 32 MiB")
		return
	}
	query := "UPDATE workspace SET revision=revision+1,value=? WHERE key=? AND revision=?"
	args := []any{[]byte(item.Value), item.Key, item.Revision}
	if item.Revision == 0 {
		query = "INSERT INTO workspace(value,key,revision) VALUES(?,?,1) ON CONFLICT(key) DO NOTHING"
		args = args[:2]
	}
	result, err := db.ExecContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, 500, "write_failed", "Could not save edit")
		return
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		writeError(w, 409, "stale_revision", "A newer edit exists")
		return
	}
	writeJSON(w, 200, map[string]int64{"revision": item.Revision + 1})
}
