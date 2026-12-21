package studio

import (
	"database/sql"
	"errors"
	"net/http"
)

// Lab results stay outside the commissioned works ledger. Each completed job
// can have one immutable, self-contained study for later inspection.
func (s *Studio) labArtifact(w http.ResponseWriter, r *http.Request) {
	var html string
	err := s.db.QueryRowContext(r.Context(), "SELECT html FROM lab_artifacts WHERE job_id=?", r.PathValue("id")).Scan(&html)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		mapErr(w, err)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(html))
}
