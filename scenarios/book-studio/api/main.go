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

// review.py reserves this exit status for publisher artifact binding failures.
const publisherPacketBindingExitCode = 3

var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)

var noteID = regexp.MustCompile(`^[0-9a-f]{32}$`)

const revisionBuildBudget = 100 * time.Second

var revisionVersion = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,12}\.[0-9]{1,12}$`)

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

type rendererConfig struct {
	Directory string `json:"directory"`
	EPUBCheck string `json:"epubcheck_jar"`
	Python    string `json:"python"`
}

func rendererFromEnv() rendererConfig {
	return rendererConfig{
		Directory: os.Getenv("BOOK_STUDIO_RENDERER_DIR"),
		EPUBCheck: os.Getenv("BOOK_STUDIO_EPUBCHECK_JAR"),
		Python:    os.Getenv("BOOK_STUDIO_RENDERER_PYTHON"),
	}
}

func (renderer rendererConfig) ready() bool {
	info, err := os.Stat(renderer.Directory)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, path := range []string{renderer.EPUBCheck, filepath.Join(renderer.Directory, "export_revision.py"), filepath.Join(renderer.Directory, "renderer_adapter.py")} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func reviewHandler(auth authn.Config, worker reviewWorker, renderer rendererConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.Handle("POST /api/session", sessionHandler(managedLogin))
	mux.HandleFunc("GET /api/revision-renderer", requireReview(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"available": renderer.ready()})
	}))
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
		if !editionID.MatchString(id) || (format != "pdf" && format != "epub" && format != "publisher-epub" && format != "publisher-listing" && format != "publisher-packet" && format != "reader-sample") {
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
		switch format {
		case "publisher-epub":
			filename = id + "-publisher.epub"
		case "publisher-listing":
			filename = id + "-listing.md"
		case "publisher-packet":
			filename = id + "-publisher-packet.zip"
		case "reader-sample":
			filename = id + "-reader-sample.pdf"
		}
		destination := filepath.Join(folder, filename)
		if _, err := worker(r.Context(), nil, "download", id, format, destination); err != nil {
			var exitError *exec.ExitError
			if errors.As(err, &exitError) && exitError.ExitCode() == publisherPacketBindingExitCode {
				switch format {
				case "publisher-packet":
					http.Error(w, "Publisher packet has an incomplete or mismatched cover or reader sample receipt", http.StatusConflict)
					return
				case "reader-sample":
					http.Error(w, "Reader sample has an incomplete or mismatched receipt", http.StatusConflict)
					return
				}
			}
			http.Error(w, "Verified proof unavailable", http.StatusNotFound)
			return
		}
		proof, err := os.Open(destination)
		if err != nil {
			http.Error(w, "Proof unavailable", http.StatusInternalServerError)
			return
		}
		defer proof.Close()
		contentType := "application/epub+zip"
		switch format {
		case "pdf", "reader-sample":
			contentType = "application/pdf"
		case "publisher-listing":
			contentType = "text/markdown; charset=utf-8"
		case "publisher-packet":
			contentType = "application/zip"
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
	mux.HandleFunc("GET /api/editions/{edition}/revision-pages", requireReview(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("edition")
		if !editionID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		data, err := worker(r.Context(), nil, "revision-pages", id)
		if err != nil || !json.Valid(data) {
			http.Error(w, "Revision comparison unavailable", http.StatusNotFound)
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
	mux.HandleFunc("POST /api/editions/{edition}/promote", requireReview(func(w http.ResponseWriter, r *http.Request) {
		candidate := r.PathValue("edition")
		if !editionID.MatchString(candidate) {
			http.NotFound(w, r)
			return
		}
		principal, err := authn.RequireOperation(r.Context(), "book-studio:write", "book-studio.editions.promote", candidate)
		if err != nil {
			http.Error(w, "Edition promotion access required", http.StatusForbidden)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var body struct {
			Base string `json:"base_edition_id"`
		}
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&body); err != nil || !editionID.MatchString(body.Base) || body.Base == candidate {
			http.Error(w, "Expected a distinct base edition", http.StatusBadRequest)
			return
		}
		if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
			http.Error(w, "Expected one promotion", http.StatusBadRequest)
			return
		}
		data, err := worker(r.Context(), nil, "promote", body.Base, candidate)
		var result struct {
			Selected string `json:"selected_edition_id"`
		}
		success := err == nil && json.Unmarshal(data, &result) == nil && result.Selected == candidate
		log.Printf("book-studio.editions.promote source=%q actor=%q base=%s candidate=%s success=%t",
			principal.Source, principal.Subject, body.Base, candidate, success)
		if !success {
			http.Error(w, "Could not promote this revision against the supplied base", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	draftHandler := func(build bool) http.HandlerFunc {
		return requireReview(func(w http.ResponseWriter, r *http.Request) {
			id, note := r.PathValue("edition"), r.PathValue("note")
			if !editionID.MatchString(id) || !noteID.MatchString(note) {
				http.NotFound(w, r)
				return
			}
			operation := "book-studio.editions.draft"
			if build {
				operation = "book-studio.editions.build"
			}
			if _, err := authn.RequireOperation(r.Context(), "book-studio:write", operation, id); err != nil {
				http.Error(w, "Edition draft access required", http.StatusForbidden)
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" {
				http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
				return
			}
			var body struct {
				Replacement string `json:"replacement"`
				Version     string `json:"version"`
			}
			reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
			reader.DisallowUnknownFields()
			if err := reader.Decode(&body); err != nil || strings.TrimSpace(body.Replacement) == "" ||
				utf8.RuneCountInString(body.Replacement) > 4000 {
				http.Error(w, "Expected replacement text of 1–4000 characters", http.StatusBadRequest)
				return
			}
			if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
				http.Error(w, "Expected one draft", http.StatusBadRequest)
				return
			}
			args := []string{"draft", id, note}
			if build {
				if !revisionVersion.MatchString(body.Version) {
					http.Error(w, "Expected a three-part revision version", http.StatusBadRequest)
					return
				}
				if !renderer.ready() {
					http.Error(w, "Revision renderer unavailable", http.StatusServiceUnavailable)
					return
				}
				args = append(args, "--build-version", body.Version)
			} else if body.Version != "" {
				http.Error(w, "Version is only accepted for proof builds", http.StatusBadRequest)
				return
			}
			data, err := worker(r.Context(), strings.NewReader(body.Replacement), args...)
			if err != nil || !json.Valid(data) {
				http.Error(w, "Could not draft replacement for this note", http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if build {
				w.WriteHeader(http.StatusCreated)
			} else {
				w.Header().Set("Content-Disposition", "attachment; filename=chapter-draft.json")
			}
			_, _ = w.Write(data)
		})
	}
	mux.HandleFunc("POST /api/editions/{edition}/notes/{note}/draft", draftHandler(false))
	buildHandler, err := server.WithOperationBudget(draftHandler(true), revisionBuildBudget)
	if err != nil {
		panic(err)
	}
	mux.Handle("POST /api/editions/{edition}/notes/{note}/build", buildHandler)
	return authn.Middleware(auth)(mux)
}

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "book-studio"}) {
		return
	}
	auth, err := authn.FromEnvironment(func(key string) string {
		if key == "VROOLI_AUTH_SCENARIO_COOKIE" {
			return sessionCookie
		}
		return os.Getenv(key)
	})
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
	renderer := rendererFromEnv()
	if renderer == (rendererConfig{}) {
		raw, err := os.ReadFile(filepath.Join(paths.DataDir, "renderer.json"))
		if err == nil {
			if err := json.Unmarshal(raw, &renderer); err != nil {
				log.Printf("Book Studio renderer configuration is invalid: %v", err)
				renderer = rendererConfig{}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Printf("Book Studio renderer configuration unavailable: %v", err)
		}
	}
	log.Printf("Book Studio revision renderer available=%t", renderer.ready())
	if err := server.Run(server.Config{Handler: reviewHandler(auth, pythonReviewWorker(store, renderer), renderer)}); err != nil {
		log.Fatal(err)
	}
}

func pythonReviewWorker(store string, renderer rendererConfig) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		timeout := 15 * time.Second
		executable := "uv"
		base := []string{"run", "--no-project", "python", "-m", "book_studio.review", "--store-dir", store}
		if len(args) == 5 && args[0] == "draft" && args[3] == "--build-version" {
			timeout = revisionBuildBudget
			executable = renderer.Python
			if executable == "" {
				executable = "python3"
			}
			base = []string{"-m", "book_studio.review", "--store-dir", store}
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src",
			"BOOK_STUDIO_RENDERER_DIR="+renderer.Directory,
			"BOOK_STUDIO_EPUBCHECK_JAR="+renderer.EPUBCheck)
		return command.Output()
	}
}
