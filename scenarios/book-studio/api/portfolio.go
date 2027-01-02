package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// portfolioSupport serves concepts and books (docs/reference/concepts-and-books-api.md)
// through the Python portfolio worker.
type portfolioSupport struct {
	worker reviewWorker
}

var portfolioKey = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

var portfolioItemID = regexp.MustCompile(`^[0-9a-f]{32}$`)

const portfolioBodyLimit = 64 << 10

// portfolioWorkerError carries the HTTP status and operator-readable message the
// worker reported through its exit code (2 invalid, 3 not found, 4 rejected).
type portfolioWorkerError struct {
	status  int
	message string
}

func (e *portfolioWorkerError) Error() string { return e.message }

var portfolioExitStatus = map[int]int{
	2: http.StatusBadRequest,
	3: http.StatusNotFound,
	4: http.StatusUnprocessableEntity,
}

func registerPortfolioRoutes(mux *http.ServeMux, portfolio *portfolioSupport) {
	relay := func(w http.ResponseWriter, r *http.Request, input []byte, args ...string) {
		if portfolio == nil {
			http.Error(w, "Portfolio unavailable", http.StatusServiceUnavailable)
			return
		}
		var reader io.Reader
		if input != nil {
			reader = bytes.NewReader(input)
		}
		data, err := portfolio.worker(r.Context(), reader, args...)
		var workerError *portfolioWorkerError
		switch {
		case errors.As(err, &workerError):
			http.Error(w, workerError.message, workerError.status)
			return
		case err != nil || !json.Valid(data):
			http.Error(w, "Portfolio unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
	// write validates the path and JSON object body, then runs one mutating worker command.
	write := func(command string, optionalBody bool, ids ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			key := r.PathValue("key")
			if !portfolioKey.MatchString(key) {
				http.NotFound(w, r)
				return
			}
			args := []string{"--actor", localActor, command, key}
			for _, name := range ids {
				id := r.PathValue(name)
				if !portfolioItemID.MatchString(id) {
					http.NotFound(w, r)
					return
				}
				args = append(args, id)
			}
			var body []byte
			if command != "remove-listing" && command != "remove-source" {
				raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, portfolioBodyLimit))
				if err != nil {
					http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
					return
				}
				if len(bytes.TrimSpace(raw)) == 0 && optionalBody {
					raw = []byte("{}")
				} else {
					media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil || media != "application/json" {
						http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
						return
					}
				}
				var object map[string]json.RawMessage
				if json.Unmarshal(raw, &object) != nil || object == nil {
					http.Error(w, "Expected a JSON object", http.StatusBadRequest)
					return
				}
				body = raw
			}
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			relay(recorder, r, body, args...)
			log.Printf("book-studio.portfolio.%s source=%q actor=%q key=%s status=%d",
				strings.ReplaceAll(command, "-", "_"), localActor, localActor, key, recorder.status)
		}
	}
	read := func(args ...string) http.HandlerFunc {
		return noStore(func(w http.ResponseWriter, r *http.Request) {
			full := append([]string(nil), args...)
			if key := r.PathValue("key"); len(args) == 1 && (args[0] == "concept" || args[0] == "book") {
				if !portfolioKey.MatchString(key) {
					http.NotFound(w, r)
					return
				}
				full = append(full, key)
			}
			relay(w, r, nil, full...)
		})
	}
	mux.HandleFunc("GET /api/portfolio/config", read("config"))
	mux.HandleFunc("GET /api/concepts", read("concepts"))
	mux.HandleFunc("GET /api/concepts/{key}", read("concept"))
	mux.HandleFunc("PUT /api/concepts/{key}/preferred-cover", write("prefer-cover", false))
	mux.HandleFunc("POST /api/concepts/{key}/complete", write("complete", false))
	mux.HandleFunc("POST /api/concepts/{key}/reopen", write("reopen", true))
	mux.HandleFunc("GET /api/books", read("books"))
	mux.HandleFunc("GET /api/books/{key}", read("book"))
	mux.HandleFunc("PATCH /api/books/{key}", write("update-book", false))
	mux.HandleFunc("POST /api/books/{key}/listings", write("add-listing", false))
	mux.HandleFunc("DELETE /api/books/{key}/listings/{id}", write("remove-listing", false, "id"))
	mux.HandleFunc("POST /api/books/{key}/analytics-sources", write("add-source", false))
	mux.HandleFunc("DELETE /api/books/{key}/analytics-sources/{id}", write("remove-source", false, "id"))
	mux.HandleFunc("POST /api/books/{key}/events", write("record-event", false))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func pythonPortfolioWorker(portfolioDir, store, qualityDir, proofsDir string, renderer rendererConfig) reviewWorker {
	return func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		executable := "uv"
		base := []string{"run", "--no-project", "python", "-m", "book_studio.portfolio"}
		if renderer.Python != "" {
			executable = renderer.Python
			base = []string{"-m", "book_studio.portfolio"}
		}
		base = append(base, "--portfolio-dir", portfolioDir, "--store-dir", store,
			"--quality-dir", qualityDir, "--proofs-dir", proofsDir)
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append(base, args...)...)
		command.Stdin = input
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		data, err := command.Output()
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			if status, ok := portfolioExitStatus[exitError.ExitCode()]; ok {
				message := strings.TrimSpace(string(exitError.Stderr))
				if lines := strings.Split(message, "\n"); len(lines) > 0 {
					message = strings.TrimSpace(lines[len(lines)-1])
				}
				if len(message) > 500 {
					message = message[:500]
				}
				if message == "" {
					message = http.StatusText(status)
				}
				return nil, &portfolioWorkerError{status: status, message: message}
			}
		}
		return data, err
	}
}
