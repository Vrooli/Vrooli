package studio

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/api-core/health"
)

func (s *Studio) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health.New("web-studio").Handler())
	mux.HandleFunc("GET /api/v1/health", health.New("web-studio").Handler())
	mux.HandleFunc("GET /api/v1/overview", s.handleOverview)
	mux.HandleFunc("GET /api/v1/reviews", s.handleReviews)
	mux.HandleFunc("GET /api/v1/projects", s.handleProjects)
	mux.HandleFunc("POST /api/v1/projects", s.handleCreateProject)
	mux.HandleFunc("GET /api/v1/works", s.handleWorks)
	mux.HandleFunc("POST /api/v1/works", s.handleCreateWork)
	mux.HandleFunc("POST /api/v1/works/open", s.handleOpenWork)
	mux.HandleFunc("GET /api/v1/works/{id}", s.handleGetWork)
	mux.HandleFunc("PATCH /api/v1/works/{id}", s.handleUpdateWork)
	mux.HandleFunc("DELETE /api/v1/works/{id}", s.handleDeleteWork)
	mux.HandleFunc("POST /api/v1/works/{id}/versions", s.handleAddVersion)
	mux.HandleFunc("PUT /api/v1/works/{id}/versions/{label}", s.handleReplaceVersion)
	mux.HandleFunc("POST /api/v1/works/{id}/versions/upload", s.handleUploadVersion)
	mux.HandleFunc("GET /api/v1/works/{id}/metrics", s.handleMetricsSeries)
	mux.HandleFunc("GET /api/v1/works/{id}/compare", s.handleCompare)
	mux.HandleFunc("GET /api/v1/versions/{id}", s.handleGetVersion)
	mux.HandleFunc("POST /api/v1/versions/{id}/capture", s.handleCapture)
	mux.HandleFunc("PUT /api/v1/versions/{id}/inputs", s.handleInputs)
	mux.HandleFunc("POST /api/v1/versions/{id}/findings", s.handleAddFinding)
	mux.HandleFunc("PATCH /api/v1/versions/{id}/findings/{fid}", s.handleUpdateFinding)
	mux.HandleFunc("PUT /api/v1/versions/{id}/feedback", s.handleSaveFeedback)
	mux.HandleFunc("POST /api/v1/versions/{id}/feedback/entries", s.handleAddFeedbackEntry)
	mux.HandleFunc("POST /api/v1/versions/{id}/feedback/attachments", s.handleUploadDraftAttachment)
	mux.HandleFunc("POST /api/v1/versions/{id}/attachments", s.handleAttach)
	mux.HandleFunc("GET /api/v1/versions/{id}/attachments/{aid}", s.handleAttachmentFile)
	mux.HandleFunc("DELETE /api/v1/versions/{id}/attachments/{aid}", s.handleDeleteAttachment)
	mux.HandleFunc("GET /api/v1/versions/{id}/thumbnail", s.handleThumbnail)
	mux.HandleFunc("GET /api/v1/versions/{id}/capture/{name}", s.handleCaptureArtifact)
	mux.HandleFunc("GET /api/v1/decisions", s.handleDecisions)
	mux.HandleFunc("POST /api/v1/decisions", s.handleCreateDecision)
	mux.HandleFunc("GET /api/v1/decisions/{id}", s.handleGetDecision)
	mux.HandleFunc("POST /api/v1/decisions/{id}/answer", s.handleAnswerDecision)
	mux.HandleFunc("POST /api/v1/decisions/{id}/send", s.handleSendDecision)
	mux.HandleFunc("POST /api/v1/decisions/{id}/sync", s.handleSyncDecision)
	mux.HandleFunc("GET /api/v1/decisions/{id}/page", s.handleDecisionPage)
	mux.HandleFunc("GET /api/v1/review-queue", s.handleQueue)
	mux.HandleFunc("GET /api/v1/quality", s.handleQuality)
	mux.HandleFunc("GET /api/v1/review-payload", s.handleReviewPayload)
	mux.HandleFunc("POST /api/v1/seed", s.handleSeed)
	mux.HandleFunc("GET /preview/{id}/{path...}", s.handlePreview)
	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func decodeJSON(r *http.Request, out any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 8*1024*1024))
	return dec.Decode(out)
}

func mapErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	default:
		writeErr(w, http.StatusBadRequest, "request_failed", err.Error())
	}
}

func (s *Studio) handleReviews(w http.ResponseWriter, r *http.Request) {
	reviews, summary, err := s.Reviews(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "reviews_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reviews":   reviews,
		"summary":   summary,
		"templates": decisionTemplates,
	})
}

func (s *Studio) handleOverview(w http.ResponseWriter, r *http.Request) {
	out, err := s.Overview(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "overview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Studio) handleProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.ListProjects(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
}

func (s *Studio) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	p, err := s.CreateProject(r.Context(), in.Name, in.Description)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Studio) handleWorks(w http.ResponseWriter, r *http.Request) {
	out := []Work{}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	projectFilter := r.URL.Query().Get("project")
	formatFilter := r.URL.Query().Get("format")
	// list work ids
	rows, err := s.db.QueryContext(r.Context(), `SELECT id FROM works ORDER BY rowid`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		work, err := s.GetWork(r.Context(), id)
		if err != nil {
			continue
		}
		if projectFilter != "" && work.ProjectID != projectFilter {
			continue
		}
		if formatFilter != "" && work.FormatKey != formatFilter {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(work.Title+" "+work.Target+" "+work.Kind+" "+work.ScopeLabel), q) {
			continue
		}
		out = append(out, work)
	}
	writeJSON(w, http.StatusOK, map[string]any{"works": out, "total": len(out)})
}

func (s *Studio) handleCreateWork(w http.ResponseWriter, r *http.Request) {
	var in CreateWorkInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	work, err := s.CreateWork(r.Context(), in)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, work)
}

func inspectPath(path, entry string) (root, detectedEntry, media string, err error) {
	abs, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return "", "", "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", "", "", err
	}
	root = abs
	detectedEntry = strings.TrimSpace(entry)
	if !info.IsDir() {
		root = filepath.Dir(abs)
		if detectedEntry == "" {
			detectedEntry = filepath.Base(abs)
		}
	}
	if detectedEntry == "" {
		if _, statErr := os.Stat(filepath.Join(root, "index.html")); statErr == nil {
			detectedEntry = "index.html"
		} else if entries, rerr := os.ReadDir(root); rerr == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".html") {
					detectedEntry = e.Name()
					break
				}
			}
			if detectedEntry == "" {
				for _, e := range entries {
					if !e.IsDir() && imageExts[strings.ToLower(filepath.Ext(e.Name()))] {
						detectedEntry = e.Name()
						break
					}
				}
			}
		}
	}
	if detectedEntry == "" {
		return "", "", "", errors.New("no HTML entry or image found; pass entry explicitly")
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(detectedEntry))); err != nil {
		return "", "", "", errors.New("entry " + detectedEntry + " not found under " + root)
	}
	ext := strings.ToLower(filepath.Ext(detectedEntry))
	if imageExts[ext] {
		media = "image"
	} else {
		media = "html"
	}
	return root, filepath.ToSlash(detectedEntry), media, nil
}

func (s *Studio) handleOpenWork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path      string `json:"path"`
		Entry     string `json:"entry"`
		Work      string `json:"work"`
		Label     string `json:"label"`
		Notes     string `json:"notes"`
		Author    string `json:"author"`
		Title     string `json:"title"`
		Target    string `json:"target"`
		ProjectID string `json:"projectId"`
		Project   string `json:"project"`
		Artifact  string `json:"artifact"`
		Scope     string `json:"scope"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		writeErr(w, http.StatusBadRequest, "path_required", "path is required")
		return
	}
	root, entry, media, err := inspectPath(in.Path, in.Entry)
	if err != nil {
		mapErr(w, err)
		return
	}
	workID := strings.TrimSpace(in.Work)
	if workID != "" {
		// A stale id (its work was since deleted) must not fail the ingest: fall back to recovering by title.
		if _, err := s.GetWork(r.Context(), workID); err != nil {
			workID = ""
		}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = filepath.Base(root)
	}
	// Reuse an existing work with the same title so a missing or stale id never spawns a duplicate.
	if workID == "" {
		var existingID string
		if err := s.db.QueryRowContext(r.Context(), `SELECT id FROM works WHERE lower(trim(title))=lower(trim(?)) LIMIT 1`, title).Scan(&existingID); err == nil {
			workID = existingID
		}
	}
	if workID == "" {
		projectID := in.ProjectID
		if projectID == "" && strings.TrimSpace(in.Project) != "" {
			name := strings.TrimSpace(in.Project)
			// Reuse an existing project by id or name instead of spawning a duplicate.
			if projects, err := s.ListProjects(r.Context()); err == nil {
				for _, p := range projects {
					if p.ID == name || strings.EqualFold(p.Name, name) {
						projectID = p.ID
						break
					}
				}
			}
			if projectID == "" {
				projectID = slugify(name)
				if err := s.EnsureProject(r.Context(), projectID, name, ""); err != nil {
					mapErr(w, err)
					return
				}
			}
		}
		if projectID == "" {
			projects, _ := s.ListProjects(r.Context())
			if len(projects) == 0 {
				_ = s.EnsureProject(r.Context(), "general", "General", "Design work that is not yet grouped.")
				projectID = "general"
			} else {
				projectID = projects[0].ID
			}
		}
		artifact := strings.TrimSpace(in.Artifact)
		formatKey, formatLabel := "html", "HTML"
		if artifact == "image" || media == "image" {
			formatKey, formatLabel = "image", "Images"
		} else if artifact == "component" || strings.Contains(strings.ToLower(root), "component") {
			formatLabel = "HTML component"
		}
		scopeKey := strings.TrimSpace(in.Scope)
		if scopeKey == "" {
			if artifact == "component" {
				scopeKey = "component"
			} else {
				scopeKey = "page"
			}
		}
		work, err := s.CreateWork(r.Context(), CreateWorkInput{
			ProjectID: projectID, Title: title, Target: strings.TrimSpace(in.Target),
			FormatKey: formatKey, FormatLabel: formatLabel, ScopeKey: scopeKey,
		})
		if err != nil {
			mapErr(w, err)
			return
		}
		workID = work.ID
	}
	v, err := s.AddVersion(r.Context(), AddVersionInput{WorkID: workID, Path: root, Entry: entry, Media: media, Label: in.Label, Notes: in.Notes, Author: in.Author})
	if err != nil {
		mapErr(w, err)
		return
	}
	work, _ := s.GetWork(r.Context(), workID)
	writeJSON(w, http.StatusCreated, map[string]any{"work": work, "version": v})
}

func (s *Studio) handleGetWork(w http.ResponseWriter, r *http.Request) {
	work, err := s.GetWork(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Studio) handleUpdateWork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Title        *string         `json:"title"`
		Target       *string         `json:"target"`
		Concept      json.RawMessage `json:"concept"`
		ProjectID    *string         `json:"projectId"`
		FormatLabel  *string         `json:"formatLabel"`
		ScopeLabel   *string         `json:"scopeLabel"`
		PrimaryLabel *string         `json:"primaryLabel"`
		Archived     *bool           `json:"archived"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if _, err := s.GetWork(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	if in.Title != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET title=? WHERE id=?`, strings.TrimSpace(*in.Title), id)
	}
	if in.Target != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET target=? WHERE id=?`, strings.TrimSpace(*in.Target), id)
	}
	if len(in.Concept) > 0 && string(in.Concept) != "null" {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET concept_json=? WHERE id=?`, string(in.Concept), id)
	}
	if in.ProjectID != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET project_id=? WHERE id=?`, *in.ProjectID, id)
	}
	if in.FormatLabel != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET format_label=? WHERE id=?`, *in.FormatLabel, id)
	}
	if in.ScopeLabel != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET scope_label=? WHERE id=?`, *in.ScopeLabel, id)
	}
	if in.PrimaryLabel != nil {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET primary_label=? WHERE id=?`, strings.TrimSpace(*in.PrimaryLabel), id)
	}
	if in.Archived != nil {
		if err := s.SetWorkArchived(r.Context(), id, *in.Archived); err != nil {
			mapErr(w, err)
			return
		}
	}
	_, _ = s.db.ExecContext(r.Context(), `UPDATE works SET updated_at=? WHERE id=?`, nowISO(), id)
	work, _ := s.GetWork(r.Context(), id)
	writeJSON(w, http.StatusOK, work)
}

func (s *Studio) handleDeleteWork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.DeleteWork(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Studio) handleAddVersion(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	var in AddVersionInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	in.WorkID = workID
	if strings.TrimSpace(in.Path) == "" {
		writeErr(w, http.StatusBadRequest, "path_required", "path is required; exact version assets are snapshotted from a folder or file")
		return
	}
	v, err := s.AddVersion(r.Context(), in)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Studio) handleReplaceVersion(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	label := r.PathValue("label")
	var in struct {
		Path  string `json:"path"`
		Entry string `json:"entry"`
		Notes string `json:"notes"`
		Media string `json:"media"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		writeErr(w, http.StatusBadRequest, "path_required", "path is required; a replacement version is snapshotted from a folder or file")
		return
	}
	v, err := s.ReplaceVersion(r.Context(), ReplaceVersionInput{WorkID: workID, Label: label, Path: in.Path, Entry: in.Entry, Notes: in.Notes, Media: in.Media})
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Studio) handleUploadVersion(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	if _, err := s.GetWork(r.Context(), workID); err != nil {
		mapErr(w, err)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_multipart", err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file_required", "file upload is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", err.Error())
		return
	}
	if len(data) > maxUploadBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "upload_too_large", "upload exceeds the 512 MiB snapshot limit")
		return
	}
	v, err := s.AddVersionFromUpload(r.Context(), workID, header.Filename, data,
		r.FormValue("entry"), r.FormValue("label"), r.FormValue("notes"), r.FormValue("author"))
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Studio) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	v, workID, err := s.GetVersionByID(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": v, "workId": workID})
}

func (s *Studio) handleCapture(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	payload, err := s.capture.Capture(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, "not_found", "version not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "capture_failed", err.Error())
		return
	}
	v, _, err := s.GetVersionByID(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capture_read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"capture": payload, "version": v})
}

func (s *Studio) handleInputs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	var trace map[string]any
	if err := decodeJSON(r, &trace); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.SaveInputs(r.Context(), id, trace); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "version": id})
}

func (s *Studio) handleAddFinding(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	var f Finding
	if err := decodeJSON(r, &f); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	created, err := s.AddFinding(r.Context(), id, f)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Studio) handleUpdateFinding(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	fid := r.PathValue("fid")
	var in struct {
		State    string `json:"state"`
		Detail   string `json:"detail"`
		Fix      string `json:"fix"`
		Severity string `json:"severity"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if in.State != "" {
		f, err := s.UpdateFindingState(r.Context(), id, fid, in.State)
		if err != nil {
			mapErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, f)
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE findings SET detail=COALESCE(NULLIF(?,''),detail), fix=COALESCE(NULLIF(?,''),fix), severity=COALESCE(NULLIF(?,''),severity) WHERE version_id=? AND id=?`, in.Detail, in.Fix, in.Severity, id, fid); err != nil {
		mapErr(w, err)
		return
	}
	var f Finding
	err := s.db.QueryRowContext(r.Context(), `SELECT id,COALESCE(severity,'medium'),COALESCE(facet,''),COALESCE(state,'open'),COALESCE(skill,''),COALESCE(title,''),COALESCE(detail,''),COALESCE(evidence,''),COALESCE(fix,'') FROM findings WHERE version_id=? AND id=?`, id, fid).
		Scan(&f.ID, &f.Severity, &f.Facet, &f.State, &f.Skill, &f.Title, &f.Detail, &f.Evidence, &f.Fix)
	if err != nil {
		mapErr(w, ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Studio) handleSaveFeedback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	var in FeedbackInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	fb, err := s.SaveFeedback(r.Context(), id, in)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, fb)
}

func (s *Studio) handleAddFeedbackEntry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	var in FeedbackEntryInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	entry, err := s.AddFeedbackEntry(r.Context(), id, in)
	if err != nil {
		mapErr(w, err)
		return
	}
	v, _, err := s.GetVersionByID(r.Context(), id)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry, "version": v})
}

func (s *Studio) handleUploadDraftAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_multipart", err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file_required", err.Error())
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", err.Error())
		return
	}
	att, err := s.UploadAttachment(r.Context(), id, header.Filename, data)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, att)
}

func (s *Studio) handleDeleteAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.DeleteAttachment(r.Context(), id, r.PathValue("aid")); err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Studio) handleAttach(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.GetVersionByID(r.Context(), id); err != nil {
		mapErr(w, err)
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_multipart", err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file_required", err.Error())
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", err.Error())
		return
	}
	att, err := s.AttachFile(r.Context(), id, header.Filename, data)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, att)
}

func (s *Studio) handleAttachmentFile(w http.ResponseWriter, r *http.Request) {
	versionID := r.PathValue("id")
	full, name, err := s.AttachmentFile(r.Context(), versionID, r.PathValue("aid"))
	if err != nil {
		mapErr(w, err)
		return
	}
	if name != "" {
		safe := strings.NewReplacer("\"", "", "\r", "", "\n", "").Replace(name)
		w.Header().Set("Content-Disposition", `inline; filename="`+safe+`"`)
	}
	writeFileResponse(w, r, full)
}

func (s *Studio) handleDecisions(w http.ResponseWriter, r *http.Request) {
	decisions, order, err := s.listDecisions(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decisions": decisions, "order": order, "templates": decisionTemplates})
}

func (s *Studio) handleCreateDecision(w http.ResponseWriter, r *http.Request) {
	var in DecisionInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	d, err := s.CreateDecision(r.Context(), in)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Studio) handleGetDecision(w http.ResponseWriter, r *http.Request) {
	d, err := s.GetDecision(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Studio) handleAnswerDecision(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answer      string           `json:"answer"`
		Body        string           `json:"body"`
		Ratings     map[string]int   `json:"ratings"`
		Markups     []map[string]any `json:"markups"`
		Attachments []map[string]any `json:"attachments"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	d, err := s.answerDecision(r.Context(), r.PathValue("id"), in.Answer, answerMeta{
		Body: in.Body, Summary: in.Body, Ratings: in.Ratings, Markups: in.Markups, Attachments: in.Attachments,
	})
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Studio) handleSendDecision(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DryRun bool `json:"dryRun"`
	}
	_ = decodeJSON(r, &in)
	out, err := s.SendStoredDecision(r.Context(), r.PathValue("id"), in.DryRun)
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Studio) handleSyncDecision(w http.ResponseWriter, r *http.Request) {
	out, err := s.SyncDecisionFromHub(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Studio) handleDecisionPage(w http.ResponseWriter, r *http.Request) {
	d, err := s.GetDecision(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	page := filepath.Join(s.dataDir, "decisions", d.ID, "decision.html")
	if _, err := os.Stat(page); err != nil {
		// Build a fresh explainer for inspection when not yet sent.
		w2, err := s.GetWork(r.Context(), d.WorkID)
		if err != nil {
			mapErr(w, err)
			return
		}
		v, _, err := s.GetVersionByID(r.Context(), d.WorkID+"--"+d.VersionLabel)
		if err != nil {
			mapErr(w, err)
			return
		}
		html, berr := s.buildExplainer(r.Context(), d, w2, v, nil)
		if berr != nil {
			mapErr(w, berr)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
		return
	}
	writeFileResponse(w, r, page)
}

func (s *Studio) handleQueue(w http.ResponseWriter, r *http.Request) {
	overview, err := s.Overview(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "queue_failed", err.Error())
		return
	}
	works, _ := overview["works"].(map[string]Work)
	type item struct {
		WorkID       string  `json:"workId"`
		Title        string  `json:"title"`
		Version      Version `json:"version"`
		OpenFindings int     `json:"openFindings"`
	}
	var items []item
	for _, w := range works {
		for _, v := range w.Versions {
			if v.Status == "in_review" {
				open := 0
				for _, f := range v.Findings {
					if f.State != "resolved" && f.State != "dismissed" {
						open++
					}
				}
				items = append(items, item{WorkID: w.ID, Title: w.Title, Version: v, OpenFindings: open})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].OpenFindings > items[j].OpenFindings })
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Studio) handleQuality(w http.ResponseWriter, r *http.Request) {
	q, err := s.qualityLedger(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "quality_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Studio) handleMetricsSeries(w http.ResponseWriter, r *http.Request) {
	work, err := s.GetWork(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	series := make([]map[string]any, 0, len(work.Versions))
	for _, v := range work.Versions {
		series = append(series, map[string]any{
			"versionId": v.ID, "label": v.Label, "date": v.Date, "media": v.Media,
			"metrics": v.Metrics, "capture": v.Capture, "imageDims": v.ImageDims,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workId": work.ID, "title": work.Title, "series": series})
}

func (s *Studio) handleCompare(w http.ResponseWriter, r *http.Request) {
	work, err := s.GetWork(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	baseLabel := r.URL.Query().Get("base")
	compareLabel := r.URL.Query().Get("compare")
	if compareLabel == "" && len(work.Versions) > 0 {
		compareLabel = work.Versions[0].Label
	}
	if baseLabel == "" {
		for _, v := range work.Versions {
			if v.Label != compareLabel && versionNum(v.Label) < versionNum(compareLabel) {
				baseLabel = v.Label
			}
		}
	}
	find := func(label string) *Version {
		for i := range work.Versions {
			if work.Versions[i].Label == label {
				return &work.Versions[i]
			}
		}
		return nil
	}
	base, compare := find(baseLabel), find(compareLabel)
	if base == nil || compare == nil {
		writeErr(w, http.StatusNotFound, "version_not_found", "base and compare versions are required")
		return
	}
	delta := func(a, b *Metrics) map[string]any {
		if a == nil || b == nil {
			return nil
		}
		return map[string]any{
			"lcpDesktop": round2(b.Desktop.LCP - a.Desktop.LCP),
			"lcpMobile":  round2(b.Mobile.LCP - a.Mobile.LCP),
			"jsKb":       round2(b.JSKb - a.JSKb),
			"weightKb":   round2(b.WeightKb - a.WeightKb),
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workId": work.ID, "base": base, "compare": compare,
		"deltas": delta(base.Metrics, compare.Metrics),
	})
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

func (s *Studio) handleSeed(w http.ResponseWriter, r *http.Request) {
	out, err := s.Seed(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "seed_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
