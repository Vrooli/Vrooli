package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"

	internal "prose-studio/internal/jobs"
)

type Handler struct{ *mux.Router }

func New(service *internal.Service) *Handler {
	r := mux.NewRouter()
	routes := map[string]http.HandlerFunc{
		"jobs_list_openings":       list("openings", service.Openings),
		"jobs_create_opening":      create("opening", service.CreateOpening),
		"jobs_list_facts":          list("facts", service.Facts),
		"jobs_create_fact":         create("fact", service.CreateFact),
		"jobs_list_resumes":        list("resumes", service.Resumes),
		"jobs_create_resume":       create("resume", service.CreateResume),
		"jobs_list_cover_letters":  list("cover_letters", service.Letters),
		"jobs_create_cover_letter": create("cover_letter", service.CreateLetter),
		"jobs_list_discovery_sources": func(w http.ResponseWriter, _ *http.Request) {
			write(w, http.StatusOK, map[string]any{"sources": service.Sources()})
		},
		"jobs_discover_openings": func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Query string `json:"query"`
			}
			if !readInput(w, r, &in) {
				return
			}
			out, err := service.Discover(r.Context(), in.Query)
			if err != nil {
				bad(w, err)
				return
			}
			write(w, http.StatusOK, out)
		},
		"jobs_update_opening": func(w http.ResponseWriter, r *http.Request) {
			var patch map[string]any
			if !readInput(w, r, &patch) {
				return
			}
			out, err := service.UpdateOpening(r.Context(), mux.Vars(r)["id"], patch)
			if err != nil {
				bad(w, err)
				return
			}
			write(w, http.StatusOK, map[string]any{"opening": out})
		},
		"jobs_review_resume": func(w http.ResponseWriter, r *http.Request) {
			out, err := service.ReviewResume(r.Context(), mux.Vars(r)["id"])
			if err != nil {
				bad(w, err)
				return
			}
			write(w, http.StatusOK, map[string]any{"resume": out, "review": out.ReviewFindings})
		},
		"jobs_acceptance": func(w http.ResponseWriter, r *http.Request) {
			var in internal.AcceptanceRequest
			if !readInput(w, r, &in) {
				return
			}
			out, err := service.Acceptance(r.Context(), in)
			if err != nil {
				bad(w, err)
				return
			}
			write(w, http.StatusOK, out)
		},
		"jobs_packet_acceptance": func(w http.ResponseWriter, r *http.Request) {
			var in internal.PacketRequest
			if !readInput(w, r, &in) {
				return
			}
			out, err := service.PacketAcceptance(r.Context(), in)
			if err != nil {
				bad(w, err)
				return
			}
			write(w, http.StatusOK, out)
		},
	}
	for _, e := range Endpoints {
		handle, ok := routes[e.ID]
		if !ok {
			panic("missing jobs handler: " + e.ID)
		}
		r.HandleFunc(e.Path, handle).Methods(e.Method)
	}
	r.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusNotFound, map[string]string{"error": "route not found"})
	})
	r.MethodNotAllowedHandler = r.NotFoundHandler
	return &Handler{r}
}
func list[T any](field string, load func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := load(r.Context())
		if err != nil {
			bad(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{field: result})
	}
}
func create[I, O any](field string, save func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !readInput(w, r, &in) {
			return
		}
		result, err := save(r.Context(), in)
		if err != nil {
			bad(w, err)
			return
		}
		write(w, http.StatusCreated, map[string]any{field: result})
	}
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func bad(w http.ResponseWriter, e error) {
	status := http.StatusInternalServerError
	if errors.Is(e, internal.ErrInvalid) {
		status = http.StatusBadRequest
	} else if errors.Is(e, sql.ErrNoRows) {
		status = http.StatusNotFound
	}
	write(w, status, map[string]string{"error": e.Error()})
}

func readInput(w http.ResponseWriter, r *http.Request, input any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	d.DisallowUnknownFields()
	if d.Decode(input) != nil || d.Decode(new(any)) != io.EOF {
		write(w, http.StatusBadRequest, map[string]string{"error": "expected one valid request"})
		return false
	}
	return true
}
