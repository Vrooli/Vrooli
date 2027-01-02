package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

type labResource struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Specimen string `json:"specimenId"`
	Title    string `json:"title"`
	URL      string `json:"url"`
}
type labReview struct {
	labResource
	Verdict string `json:"verdict"`
	Note    string `json:"note"`
	Created string `json:"createdAt"`
}
type labJob struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	ResourceID  string   `json:"resourceId"`
	Revision    string   `json:"revision"`
	Specimen    string   `json:"specimenId"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Prompt      string   `json:"prompt"`
	Status      string   `json:"status"`
	Agent       string   `json:"agent"`
	Model       string   `json:"model,omitempty"`
	ExecutionID string   `json:"executionId,omitempty"`
	Note        string   `json:"note"`
	Created     string   `json:"createdAt"`
	Updated     string   `json:"updatedAt"`
	Checks      []string `json:"checks"`
}
type labSchedule struct {
	Enabled   bool          `json:"enabled"`
	Hours     int           `json:"intervalHours"`
	Batch     int           `json:"batchSize"`
	Next      string        `json:"nextRun"`
	Resources []labResource `json:"resources,omitempty"`
	Cursor    int           `json:"cursor"`
	Prompt    string        `json:"prompt"`
}

func (s *Studio) labRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/lab/jobs/{id}/artifact", s.labArtifact)
	for _, pattern := range []string{"GET /api/v1/lab", "POST /api/v1/lab/jobs", "POST /api/v1/lab/reviews", "PUT /api/v1/lab/schedule", "POST /api/v1/lab/claim", "POST /api/v1/lab/jobs/{id}/complete"} {
		m.HandleFunc(pattern, s.handleLab)
	}
}

func labJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func labRows[T any](tx *sql.Tx, q string, args ...any) ([]T, error) {
	out := []T{}
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var v T
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func currentSchedule(tx *sql.Tx) (labSchedule, error) {
	rows, err := labRows[labSchedule](tx, "SELECT payload FROM lab_schedule")
	if len(rows) > 0 {
		return rows[0], err
	}
	return labSchedule{Hours: 24, Batch: 5}, err
}

func (s *Studio) handleLab(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		mapErr(w, err)
		return
	}
	defer tx.Rollback()
	out, err := labRequest(tx, r)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}
func validLabURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (raw == "" || (u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")) || (strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && !strings.Contains(raw, "\\")))
}

func labRequest(tx *sql.Tx, r *http.Request) (any, error) {
	switch r.Pattern {
	case "POST /api/v1/lab/reviews":
		var v labReview
		if err := decodeJSON(r, &v); err != nil {
			return nil, err
		}
		switch strings.ToLower(v.Verdict) {
		case "keep":
			v.Verdict = "Keep"
		case "revise":
			v.Verdict = "Revise"
		case "reject":
			v.Verdict = "Reject"
		default:
			return nil, errors.New("expected Keep, Revise or Reject")
		}
		if v.Kind == "" || v.ID == "" || v.Specimen == "" || v.Revision == "" || !validLabURL(v.URL) {
			return nil, errors.New("identify the resource, specimen and revision with a valid optional URL")
		}
		v.Created = nowISO()
		if _, err := tx.Exec("INSERT INTO lab_reviews(kind,resource_id,revision,specimen_id,payload) VALUES(?,?,?,?,?)", v.Kind, v.ID, v.Revision, v.Specimen, labJSON(v)); err != nil {
			return nil, err
		}
	case "PUT /api/v1/lab/schedule", "POST /api/v1/lab/jobs":
		var cfg labSchedule
		if err := decodeJSON(r, &cfg); err != nil {
			return nil, err
		}
		if r.Method == "PUT" {
			if !cfg.Enabled {
				cfg.Next = ""
				if cfg.Hours == 0 {
					cfg.Hours = 24
				}
				if cfg.Batch == 0 {
					cfg.Batch = 5
				}
			}
			if cfg.Hours < 1 || cfg.Hours > 8760 || cfg.Batch < 1 || cfg.Batch > 100 {
				return nil, errors.New("choose 1–8760 hours and 1–100 jobs")
			}
			cfg.Cursor = 0
			if cfg.Enabled {
				if err := runLabBatch(tx, &cfg, true); err != nil {
					return nil, err
				}
			}
			if err := saveSchedule(tx, cfg); err != nil {
				return nil, err
			}
		} else {
			cfg.Batch = len(cfg.Resources)
			cfg.Cursor = 0
			if cfg.Batch < 1 || cfg.Batch > 5000 {
				return nil, errors.New("provide 1–5000 resources")
			}
			if err := runLabBatch(tx, &cfg, false); err != nil {
				return nil, err
			}
		}
	case "POST /api/v1/lab/claim", "POST /api/v1/lab/jobs/{id}/complete":
		var in struct{ Agent, Model, ExecutionID, Note, URL, HTML string }
		if err := decodeJSON(r, &in); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Agent) == "" {
			return nil, errors.New("agent required")
		}
		id := r.PathValue("id")
		var jobs []labJob
		var err error
		if id == "" {
			// Recover abandoned assignments after one day.
			jobs, err = labRows[labJob](tx, "SELECT payload FROM lab_jobs WHERE status='queued' OR (status='claimed' AND datetime(json_extract(payload,'$.updatedAt'))<=datetime('now','-1 day')) ORDER BY rowid LIMIT 1")
		} else {
			jobs, err = labRows[labJob](tx, "SELECT payload FROM lab_jobs WHERE id=?", id)
		}
		if err != nil {
			return nil, err
		}
		if len(jobs) == 0 {
			return nil, ErrNotFound
		}
		j := jobs[0]
		j.Updated = nowISO()
		if id == "" {
			j.Agent = in.Agent
			j.Status = "claimed"
		} else {
			if j.Status != "claimed" || j.Agent != in.Agent {
				return nil, errors.New("assignment mismatch")
			}
			if in.HTML != "" {
				if len(in.HTML) > 2<<20 || strings.TrimSpace(in.HTML) == "" || in.URL != "" {
					return nil, errors.New("provide one self-contained HTML result up to 2 MiB, or a URL")
				}
				if _, err = tx.Exec("INSERT INTO lab_artifacts(job_id,html) VALUES(?,?)", j.ID, in.HTML); err != nil {
					return nil, err
				}
				in.URL = "/api/v1/lab/jobs/" + j.ID + "/artifact"
			}
			if strings.TrimSpace(in.Note) == "" || in.URL == "" || !validLabURL(in.URL) {
				return nil, errors.New("result URL and findings required")
			}
			j.Model = strings.TrimSpace(in.Model)
			j.ExecutionID = strings.TrimSpace(in.ExecutionID)
			j.Note = in.Note
			j.URL = in.URL
			j.Status = "complete"
		}
		if _, err = tx.Exec("UPDATE lab_jobs SET status=?,payload=? WHERE id=?", j.Status, labJSON(j), j.ID); err != nil {
			return nil, err
		}
		if id == "" {
			return j, nil
		}
	}
	cfg, err := currentSchedule(tx)
	if err != nil {
		return nil, err
	}
	jobs, err := labRows[labJob](tx, "SELECT payload FROM lab_jobs ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	reviews, err := labRows[labReview](tx, "SELECT payload FROM lab_reviews ORDER BY seq DESC")
	if err != nil {
		return nil, err
	}
	return map[string]any{"agentEnabled": os.Getenv("WEB_STUDIO_LAB_AGENT") == "1", "schedule": cfg, "jobs": jobs, "reviews": reviews}, nil
}

func saveSchedule(tx *sql.Tx, cfg labSchedule) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO lab_schedule VALUES(1,?)", labJSON(cfg))
	return err
}

func (s *Studio) labTick(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cfg, err := currentSchedule(tx)
	if err != nil || !cfg.Enabled || cfg.Next > nowISO() {
		return err
	}
	if err = runLabBatch(tx, &cfg, true); err != nil {
		return err
	}
	if err = saveSchedule(tx, cfg); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// A schedule can be managed from the UI. Launching a creative worker also
	// requires an explicit deployment setting and a configured agent profile.
	if os.Getenv("WEB_STUDIO_LAB_AGENT") != "1" {
		return nil
	}
	timeout, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "web-studio", "lab", "dispatch", "--run")
	cmd.Dir = repoRootFromCwd()
	if result, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("dispatch lab worker: %w: %.500s", err, result)
	}
	return nil
}

func (s *Studio) StartLab(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for {
			if err := s.labTick(ctx); err != nil && ctx.Err() == nil {
				log.Printf("lab schedule: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
