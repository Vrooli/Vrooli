package studio

import (
	"encoding/json"
	"errors"
	"net/http"
	"prose-studio/internal/prose"
	"strconv"
)

func init() {
	Endpoints = append(Endpoints, editorialEndpoints...)
	Endpoints = append(Endpoints,
		endpoint("studio_content_preview", "GET", "studio/content-desk/{id}", "Preview a verified Content Desk draft revision"),
		endpoint("studio_content_open", "POST", "studio/content-desk/{id}", "Open a verified private working copy of a Content Desk draft"),
		endpoint("studio_destination", "GET", "studio/pieces/{id}/destination", "Read the bound draft or document section"),
		endpoint("studio_return", "POST", "studio/pieces/{id}/return", "Return approved text to its unchanged source without publishing"),
		endpoint("studio_intake", "GET", "studio/intake", "Resume private draft intake"),
		endpoint("studio_save_intake", "PUT", "studio/intake", "Save or clear unfinished intake"),
		endpoint("studio_projects", "GET", "studio/projects", "Browse filtered projects and piece summaries"),
		endpoint("studio_create_project", "POST", "studio/projects", "Start a project"),
		endpoint("studio_project", "GET", "studio/projects/{id}", "Open a project outline"),
		endpoint("studio_update_project", "PATCH", "studio/projects/{id}", "Edit, reorder, pin or archive a project"),
		endpoint("studio_add_piece", "POST", "studio/projects/{id}/pieces", "Add a piece to the outline"),
		endpoint("studio_piece", "GET", "studio/pieces/{id}", "Open a working copy and private notes"),
		endpoint("studio_working", "PUT", "studio/pieces/{id}/working", "Update or review a working copy"),
		endpoint("studio_versions", "GET", "studio/pieces/{id}/versions", "Read saved versions in reverse order"),
		endpoint("studio_snapshot", "POST", "studio/pieces/{id}/versions", "Name a new immutable version"),
		endpoint("studio_restore", "POST", "studio/pieces/{id}/restore", "Restore a version as a new child"),
		endpoint("studio_note", "POST", "studio/pieces/{id}/notes", "Annotate a piece or unique passage"),
		endpoint("studio_resolve", "PATCH", "studio/pieces/{id}/notes/{noteId}", "Resolve or reopen a private note"),
		endpoint("studio_search", "GET", "studio/search", "Search passages, versions and private notes"),
	)
}

var errIfMatch = errors.New("supply the current generation as a quoted If-Match header")

func deskGeneration(r *http.Request) (int, error) {
	raw := r.Header.Get("If-Match")
	if len(raw) < 3 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0, errIfMatch
	}
	n, err := strconv.Atoi(raw[1 : len(raw)-1])
	if err != nil || n < 0 {
		return 0, errIfMatch
	}
	return n, nil
}
func desk(s *prose.Studio, op string, r *http.Request, decode decoder) (any, error) {
	for _, e := range editorialEndpoints {
		if e.ID == op {
			return editorial(s, op, r, decode)
		}
	}
	m := prose.DeskMutation{ID: r.PathValue("id"), NoteID: r.PathValue("noteId"), Key: r.Header.Get("Idempotency-Key")}
	switch op {
	case "studio_destination":
		return s.Destination(r.Context(), m.ID)
	case "studio_content_preview":
		return s.PreviewContent(r.Context(), m.ID)
	case "studio_content_open":
		var target prose.DeskTarget
		if err := decode(&target); err != nil {
			return nil, err
		}
		return s.OpenContent(r.Context(), m.ID, target)
	}
	if r.Method == "GET" {
		return s.DeskRead(r.Context(), op, m.ID, r.URL.Query())
	}
	return writeDesk(s, op, r, decode, m)
}
func writeDesk(s *prose.Studio, op string, r *http.Request, decode decoder, m prose.DeskMutation) (any, error) {
	if op != "studio_create_project" {
		n, err := deskGeneration(r)
		if err != nil {
			return nil, err
		}
		m.Generation = n
	}
	if op == "studio_return" {
		var in prose.ReturnApproval
		if err := decode(&in); err != nil {
			return nil, err
		}
		result, err := s.ReturnPiece(r.Context(), m.ID, m.Generation, in)
		if errors.Is(err, prose.ErrDeskStale) {
			current, _ := s.DeskRead(r.Context(), "studio_piece", m.ID, nil)
			return current, err
		}
		return result, err
	}
	newInput := mutations[op]
	if newInput == nil {
		return nil, errors.New("unknown studio operation")
	}
	m.Input = newInput()
	if err := decode(m.Input); err != nil {
		return nil, err
	}
	return s.DeskWrite(r.Context(), m)
}

func deskETag(w http.ResponseWriter, v any) {
	var n int
	switch x := v.(type) {
	case prose.EditorialRequest:
		n = x.Generation
	case prose.Handback:
		n = x.Generation
	case prose.DeskProject:
		n = x.Generation
	case prose.DeskPiece:
		n = x.Generation
	case prose.DeskIntake:
		n = x.Generation
	case *prose.DeskIntake:
		n = x.Generation
	case json.RawMessage:
		var result struct{ Generation int }
		if json.Unmarshal(x, &result) != nil {
			return
		}
		n = result.Generation
	default:
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.Itoa(n)))
}

func newInput[T any]() any { return new(T) }

var mutations = map[string]func() any{
	"studio_save_intake":    newInput[prose.DeskIntake],
	"studio_create_project": newInput[prose.DeskNewProject],
	"studio_update_project": newInput[prose.DeskProjectChange],
	"studio_add_piece":      newInput[prose.DeskNewPiece],
	"studio_working":        newInput[prose.DeskEdit],
	"studio_snapshot":       newInput[prose.DeskSnapshot],
	"studio_restore":        newInput[prose.DeskRestore],
	"studio_note":           newInput[prose.DeskAnnotation],
	"studio_resolve":        newInput[prose.DeskResolution],
}
