package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"prose-studio/internal/formats"
	"prose-studio/internal/prose"
)

func handler(s *prose.Studio, op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		result, err := execute(s, op, r, decodeBody(r))
		status := http.StatusOK
		if op == "studio_write" || op == "studio_recover" {
			status = http.StatusAccepted
		}
		deskETag(w, result)
		if errors.Is(err, prose.ErrDeskStale) {
			status = http.StatusPreconditionFailed
			result = map[string]any{"message": err.Error(), "error": err.Error(), "code": "stale", "current": result, "compare": comparePath(r, result)}
		} else if err != nil {
			status = errorStatus(err)
			if status == http.StatusNotFound {
				err = errors.New("record not found")
			}
			result = map[string]string{"code": "studio_request", "message": err.Error(), "error": err.Error()}
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
func comparePath(r *http.Request, current any) string {
	switch x := current.(type) {
	case prose.DeskPiece:
		return "/api/v1/studio/pieces/" + x.ID + "/versions"
	case prose.DeskProject:
		return "/api/v1/studio/projects/" + x.ID
	default:
		return r.URL.Path
	}
}
func errorStatus(err error) int {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound
	case errors.Is(err, errIfMatch):
		return http.StatusPreconditionRequired
	case errors.Is(err, prose.ErrDeskKey), errors.Is(err, prose.ErrReturnChanged):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

type decoder func(any) error

func decodeBody(r *http.Request) decoder {
	return func(v any) error {
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			return err
		}
		if d.Decode(new(any)) != io.EOF {
			return errors.New("expected a single request")
		}
		return nil
	}
}
func withInput[T any](decode decoder, call func(T) (any, error)) (any, error) {
	var input T
	if err := decode(&input); err != nil {
		return nil, err
	}
	return call(input)
}

func execute(s *prose.Studio, op string, r *http.Request, decode decoder) (any, error) {
	ctx := r.Context()
	switch op {
	case "studio_voices":
		if key := r.URL.Query().Get("key"); key != "" {
			return s.Voice(ctx, key)
		}
		return s.Voices(ctx)
	case "studio_situations":
		return s.Situations(ctx)
	case "studio_upsert":
		return withInput(decode, func(input prose.Situation) (any, error) { return s.PutSituation(ctx, input) })
	case "studio_showcase":
		return s.Showcase(ctx)
	case "studio_manuscript_audit":
		return withInput(decode, func(input prose.ManuscriptAuditRequest) (any, error) {
			return s.AuditManuscriptContinuity(ctx, input)
		})
	case "studio_rate":
		return withInput(decode, func(input prose.Rating) (any, error) { return input, s.Rate(ctx, input) })
	case "studio_history":
		return history(s, r)
	case "studio_recover":
		return withInput(decode, func(input prose.RecoveryRequest) (any, error) {
			next, err := s.Recover(ctx, r.PathValue("id"), input)
			return map[string]string{"id": next.ID, "status": next.Status, "recoveredFrom": next.RecoveredFrom}, err
		})
	default:
		return writing(s, op, r, decode)
	}
}
func history(s *prose.Studio, r *http.Request) (any, error) {
	switch r.URL.Query().Get("view") {
	case "summary":
		return s.History(r.Context())
	case "":
		return s.Runs(r.Context())
	default:
		return nil, errors.New("unknown writing history view")
	}
}
func writing(s *prose.Studio, op string, r *http.Request, decode decoder) (any, error) {
	switch op {
	case "studio_sources":
		return withInput(decode, func(input prose.PublicLookup) (any, error) { return s.PreviewSources(r.Context(), input) })
	case "studio_write", "studio_save":
		return withInput(decode, func(b prose.Brief) (any, error) { return s.Submit(r.Context(), b, op == "studio_save") })
	case "studio_handoff", "studio_run":
		run, err := s.Run(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if op == "studio_handoff" {
			return run.Handoff()
		}
		return runView(r, run)
	default:
		return desk(s, op, r, decode)
	}
}
func runView(r *http.Request, run prose.Run) (any, error) {
	switch r.URL.Query().Get("view") {
	case "sample":
		// Only the selected text may cross into a sample. Exclude private prompts and sources.
		n, err := strconv.Atoi(r.URL.Query().Get("version"))
		if err != nil || run.Status != "done" || run.Request.Preview || n < 1 || n > len(run.Drafts) {
			return nil, errors.New("select a completed draft version")
		}
		return map[string]any{"text": formats.ReaderText(run.Drafts[n-1]), "generated": len(run.Steps) > 0}, nil
	case "receipt":
		return run.Receipt(), nil
	case "":
		return run, nil
	default:
		return nil, errors.New("unknown writing run view")
	}
}
