package studio

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

type DesignBrief struct {
	ID          string                     `json:"id"`
	CreatedAt   string                     `json:"createdAt"`
	WorkID      string                     `json:"workId"`
	ParentLabel string                     `json:"parentLabel,omitempty"`
	Title       string                     `json:"title"`
	Project     string                     `json:"project"`
	Target      string                     `json:"target"`
	Brief       map[string]json.RawMessage `json:"brief"`
	Prompt      string                     `json:"prompt"`
}

func (s *Studio) handleCreateDesignBrief(w http.ResponseWriter, r *http.Request) {
	var b DesignBrief
	if err := decodeJSON(r, &b); err != nil {
		writeErr(w, 400, "invalid_json", err.Error())
		return
	}
	if err := s.saveDesignBrief(r.Context(), &b); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, 201, b)
}

func (s *Studio) saveDesignBrief(ctx context.Context, b *DesignBrief) error {
	b.Title = strings.TrimSpace(b.Title)
	b.Project = strings.TrimSpace(b.Project)
	b.ParentLabel = strings.TrimSpace(b.ParentLabel)
	if b.Title == "" || strings.TrimSpace(b.Prompt) == "" || len(b.Brief) == 0 {
		return errors.New("title, brief and prompt are required")
	}
	if b.WorkID == "" && b.ParentLabel != "" {
		return errors.New("revision requires a workId")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b.CreatedAt = nowISO()
	if b.ID == "" {
		b.ID = rand.Text()
	} else if !regexp.MustCompile("^[A-Za-z0-9_-]{1,80}$").MatchString(b.ID) {
		return errors.New("invalid brief id")
	}
	created := b.WorkID == ""
	if created {
		if b.Project == "" {
			b.Project = "General"
		}
		var pid string
		err = tx.QueryRowContext(ctx, "SELECT id,name FROM projects WHERE name=? COLLATE NOCASE ORDER BY rowid LIMIT 1", b.Project).Scan(&pid, &b.Project)
		if errors.Is(err, sql.ErrNoRows) {
			pid, err = nextID(ctx, tx, "projects", b.Project)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO projects(id,name,description,created_at) VALUES (?,?,'',?)", pid, b.Project, b.CreatedAt)
		}
		if err != nil {
			return err
		}
		in := CreateWorkInput{Title: b.Title, ProjectID: pid, Target: b.Target}
		var format, size string
		if raw := b.Brief["format"]; raw != nil {
			if err := json.Unmarshal(raw, &format); err != nil {
				return err
			}
		}
		if raw := b.Brief["size"]; raw != nil {
			if err := json.Unmarshal(raw, &size); err != nil {
				return err
			}
		}
		switch format {
		case "component":
			in.FormatLabel = "HTML component"
			in.ScopeKey = "component"
		case "image":
			in.FormatKey = "image"
		}
		switch size {
		case "page", "pageset", "full", "component", "componentset", "oneoff":
			in.ScopeKey = size
		}
		b.WorkID, err = insertWork(ctx, tx, in)
		if err != nil {
			return err
		}
	} else {
		err = tx.QueryRowContext(ctx, "SELECT p.name FROM works w JOIN projects p ON w.project_id=p.id WHERE w.id=?", b.WorkID).Scan(&b.Project)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if b.ParentLabel != "" {
			var id string
			err = tx.QueryRowContext(ctx, "SELECT id FROM versions WHERE work_id=? AND label=?", b.WorkID, b.ParentLabel).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("unknown parent version %q for work %q", b.ParentLabel, b.WorkID)
			}
			if err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE works SET updated_at=? WHERE id=?", b.CreatedAt, b.WorkID); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO design_briefs(id,work_id,payload_json) VALUES (?,?,?)", b.ID, b.WorkID, string(payload)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if created {
		s.notifyWork(ctx, b.WorkID, "Work created", true)
	} else {
		s.notifyWork(ctx, b.WorkID, "Brief updated", false)
	}
	return nil
}

func (s *Studio) handleDesignBriefs(w http.ResponseWriter, r *http.Request) {
	if id := r.PathValue("id"); id != "" {
		var payload string
		err := s.db.QueryRowContext(r.Context(), "SELECT payload_json FROM design_briefs WHERE id=?", id).Scan(&payload)
		if errors.Is(err, sql.ErrNoRows) {
			mapErr(w, ErrNotFound)
			return
		}
		if err != nil {
			mapErr(w, err)
			return
		}
		writeJSON(w, 200, json.RawMessage(payload))
		return
	}
	work := r.URL.Query().Get("workId")
	rows, err := s.db.QueryContext(r.Context(), "SELECT payload_json FROM design_briefs WHERE (?='' OR work_id=?) ORDER BY rowid DESC", work, work)
	if err != nil {
		mapErr(w, err)
		return
	}
	defer rows.Close()
	items := []json.RawMessage{}
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			mapErr(w, err)
			return
		}
		items = append(items, json.RawMessage(payload))
	}
	if err := rows.Err(); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"briefs": items})
}
