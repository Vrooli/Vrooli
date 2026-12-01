package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
)

type reviewWorker func(context.Context, io.Reader, ...string) ([]byte, error)

var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func requireReview(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); !ok {
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), "book-studio:read"); err != nil {
			http.Error(w, "Edition review access required", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func reviewHandler(auth authn.Config, worker reviewWorker) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /api/editions", requireReview(func(w http.ResponseWriter, r *http.Request) {
		data, err := worker(r.Context(), nil, "editions")
		if err != nil || !json.Valid(data) {
			http.Error(w, "Edition catalog unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/proof/{format}", requireReview(func(w http.ResponseWriter, r *http.Request) {
		id, format := r.PathValue("edition"), r.PathValue("format")
		if !editionID.MatchString(id) || (format != "pdf" && format != "epub") {
			http.NotFound(w, r)
			return
		}
		folder, err := os.MkdirTemp("", "book-studio-proof-")
		if err != nil {
			http.Error(w, "Proof unavailable", http.StatusInternalServerError)
			return
		}
		defer os.RemoveAll(folder)
		filename := id + "." + format
		destination := filepath.Join(folder, filename)
		if _, err := worker(r.Context(), nil, "download", id, format, destination); err != nil {
			http.Error(w, "Verified proof unavailable", http.StatusNotFound)
			return
		}
		proof, err := os.Open(destination)
		if err != nil {
			http.Error(w, "Proof unavailable", http.StatusInternalServerError)
			return
		}
		defer proof.Close()
		contentType := "application/pdf"
		if format == "epub" {
			contentType = "application/epub+zip"
		}
		w.Header().Set("Content-Type", contentType)
		disposition := "attachment"
		if format == "pdf" && r.URL.Query().Get("view") == "inline" {
			disposition = "inline"
		}
		w.Header().Set("Content-Disposition", disposition+"; filename="+filename)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, filename, time.Time{}, proof)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/anchors", requireReview(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "anchors", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Review anchors unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("GET /api/editions/{edition}/notes", requireReview(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "list", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Review history unavailable", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("POST /api/editions/{edition}/notes", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); !ok {
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		principal, err := authn.RequireOperation(r.Context(), "book-studio:write", "book-studio.notes.add", id)
		if err != nil {
			http.Error(w, "Edition note access required", http.StatusForbidden)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var note struct {
			Page    int    `json:"page"`
			BlockID string `json:"block_id"`
			Text    string `json:"text"`
		}
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&note); err != nil || note.Page < 1 ||
			strings.TrimSpace(note.Text) == "" || utf8.RuneCountInString(note.Text) > 2000 {
			http.Error(w, "Invalid note", http.StatusBadRequest)
			return
		}
		if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
			http.Error(w, "Expected one note", http.StatusBadRequest)
			return
		}
		args := []string{"add", id, "--page", strconv.Itoa(note.Page), "--stdin"}
		if note.BlockID != "" {
			args = append(args, "--block-id="+note.BlockID)
		}
		data, err := worker(r.Context(), strings.NewReader(note.Text), args...)
		log.Printf("book-studio.notes.add source=%q actor=%q edition=%s success=%t", principal.Source, principal.Subject, id, err == nil && json.Valid(data))
		if err != nil || !json.Valid(data) {
			http.Error(w, "Could not save note for this edition and anchor", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	})
	return authn.Middleware(auth)(mux)
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "book-studio"}) {
		return
	}
	auth, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	namespace, err := storage.ScenarioNamespace("book-studio")
	if err != nil {
		log.Fatal(err)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		log.Fatal(err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: namespace})
	if err != nil {
		log.Fatal(err)
	}
	store := filepath.Join(paths.DataDir, "editions")
	if err := server.Run(server.Config{Handler: reviewHandler(auth, pythonReviewWorker(store))}); err != nil {
		log.Fatal(err)
	}
}

func pythonReviewWorker(store string) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		base := []string{"run", "--no-project", "python", "-m", "book_studio.review", "--store-dir", store}
		command := exec.CommandContext(ctx, "uv", append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		return command.Output()
	}
}
