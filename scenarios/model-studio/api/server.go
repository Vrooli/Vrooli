package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/health"
)

const maxRequestBody = 1 << 20

// Server is the read-and-control surface over the transformation plane. Every
// mutation is delegated to the supported model-forge CLI.
type Server struct {
	forge  *Forge
	static fs.FS
	mux    *http.ServeMux
}

// NewServer wires the HTTP surface.
func NewServer(forge *Forge, static fs.FS) http.Handler {
	server := &Server{forge: forge, static: static, mux: http.NewServeMux()}
	server.mux.HandleFunc("GET /health", standardHealth(forge))
	server.mux.HandleFunc("GET /api/health", server.health)
	server.mux.HandleFunc("GET /api/report", server.report)
	server.mux.HandleFunc("GET /api/actions", server.actions)
	server.mux.HandleFunc("GET /api/jobs/{id}/events", server.jobEvents)
	server.mux.HandleFunc("GET /api/experiments/{id}/drilldown", server.drilldown)
	server.mux.HandleFunc("POST /api/actions/{action...}", server.runAction)
	server.mux.HandleFunc("GET /", server.index)
	return securityHeaders(logging(server.mux))
}

// standardHealth is the lifecycle envelope the control plane verifies. A
// missing forge binary degrades the dependency but does not make the API
// unreachable, so the dashboard can explain the repair.
func standardHealth(forge *Forge) http.HandlerFunc {
	check := health.Func("forge", func(context.Context) error {
		if forge == nil || !forge.Available() {
			return errors.New("resource-model-forge is not available")
		}
		return nil
	})
	return health.New("model-studio").Version("0.1.0").Check(check, health.Optional).Handler()
}

type healthResponse struct {
	Status         string `json:"status"`
	Service        string `json:"service"`
	ForgeAvailable bool   `json:"forge_available"`
	ForgeBin       string `json:"forge_bin,omitempty"`
	Root           string `json:"root,omitempty"`
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	available := s.forge != nil && s.forge.Available()
	status := "ok"
	if !available {
		status = "degraded"
	}
	response := healthResponse{Status: status, Service: "model-studio", ForgeAvailable: available}
	if s.forge != nil {
		response.ForgeBin = s.forge.Bin
		response.Root = s.forge.Root
	}
	writeJSON(w, http.StatusOK, response)
}

type actionInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Required    []string `json:"required"`
}

var actionCatalog = []actionInfo{
	{Name: "experiments/create", Description: "Start an experiment from a job", Required: []string{"job"}},
	{Name: "experiments/compare", Description: "Rank gates and write a comparison receipt", Required: []string{"id"}},
	{Name: "experiments/promote", Description: "Promote the winner or a named eligible arm", Required: []string{"id"}},
	{Name: "variants/promote", Description: "Promote a qualified job directly", Required: []string{"job"}},
	{Name: "variants/rollback", Description: "Restore the variant a role replaced", Required: []string{"role", "reason"}},
	{Name: "adapters/check", Description: "Check one serving target against an adapter", Required: []string{"id", "target"}},
	{Name: "adapters/register", Description: "Register a qualified adapter job", Required: []string{"job"}},
	{Name: "adapters/materialize", Description: "Write an Ollama/llama.cpp/vLLM adapter recipe", Required: []string{"id", "target", "base_model"}},
	{Name: "engines/qualify", Description: "Check platform, GPU, and toolchain for a recipe", Required: []string{"recipe"}},
	{Name: "datasets/verify", Description: "Re-hash a dataset's splits and rights receipt", Required: []string{"file"}},
	{Name: "serving/verify", Description: "Check a serving plan's digests, candidate, artifact, and rollback readiness", Required: []string{"plan"}},
	{Name: "plans/pin-tools", Description: "Pin tool executables by digest and write a toolchain receipt", Required: []string{"file", "out"}},
	{Name: "workers/register", Description: "Register or refresh an execution host", Required: []string{"id"}},
	{Name: "workers/dispatch", Description: "Assign a job to a worker", Required: []string{"job", "worker"}},
	{Name: "workers/release", Description: "Release a job's worker assignment", Required: []string{"job"}},
}

func (s *Server) actions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"actions": actionCatalog})
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	args := append([]string{"studio", "report", "--format", "json"}, s.forge.rootArgs(true)...)
	result, err := s.forge.Run(r.Context(), args)
	if err != nil {
		writeActionError(w, http.StatusBadGateway, "studio/report", result, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Output)
}

var resourceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// jobEvents proxies the resource's durable progress stream as server-sent
// events. The subprocess is cancelled when the browser disconnects.
func (s *Server) jobEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !resourceIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job id"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming is unavailable"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	args := append([]string{"jobs", "watch", "--id", id, "--follow", "--json"}, s.forge.rootArgs(true)...)
	lines := make(chan []byte, 32)
	errs := make(chan error, 1)
	go func() {
		errs <- s.forge.Stream(r.Context(), args, func(line []byte) error {
			select {
			case lines <- line:
				return nil
			case <-r.Context().Done():
				return r.Context().Err()
			}
		})
	}()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case line := <-lines:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", line); err != nil {
				return
			}
			flusher.Flush()
		case err := <-errs:
			if err != nil && r.Context().Err() == nil {
				payload, _ := json.Marshal(map[string]string{"error": err.Error()})
				_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", payload)
				flusher.Flush()
			}
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// drilldown proxies the per-case experiment view. It is read-only and returns
// the resource's JSON unchanged.
func (s *Server) drilldown(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !resourceIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid experiment id"})
		return
	}
	args := append([]string{"studio", "drilldown", "--id", id, "--json"}, s.forge.rootArgs(true)...)
	result, err := s.forge.Run(r.Context(), args)
	if err != nil {
		writeActionError(w, http.StatusBadGateway, "studio/drilldown", result, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Output)
}

type actionResponse struct {
	OK      bool            `json:"ok"`
	Action  string          `json:"action"`
	Command []string        `json:"command,omitempty"`
	Output  json.RawMessage `json:"output,omitempty"`
	Stdout  string          `json:"stdout,omitempty"`
	Stderr  string          `json:"stderr,omitempty"`
	Error   string          `json:"error,omitempty"`
}

func (s *Server) runAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	body, err := decodeActionBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, actionResponse{Action: action, Error: err.Error()})
		return
	}
	args, err := actionArgs(action, body, s.forge)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, actionResponse{Action: action, Error: err.Error()})
		return
	}
	result, runErr := s.forge.Run(r.Context(), args)
	if runErr != nil {
		writeActionError(w, http.StatusBadGateway, action, result, runErr)
		return
	}
	writeJSON(w, http.StatusOK, actionResponse{OK: true, Action: action, Command: result.Command, Output: result.Output, Stderr: result.Stderr})
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	body, err := fs.ReadFile(s.static, "static/index.html")
	if err != nil {
		http.Error(w, "dashboard asset is unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func decodeActionBody(r *http.Request) (map[string]any, error) {
	if r.Body == nil {
		return map[string]any{}, nil
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestBody))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		if errors.Is(err, io.EOF) {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("request body must be a JSON object: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

func actionArgs(name string, body map[string]any, forge *Forge) ([]string, error) {
	stringValue := func(key string) string {
		switch value := body[key].(type) {
		case string:
			return strings.TrimSpace(value)
		case json.Number:
			return value.String()
		default:
			return ""
		}
	}
	required := func(key string) (string, error) {
		value := stringValue(key)
		if value == "" {
			return "", fmt.Errorf("%s is required", key)
		}
		return value, nil
	}
	boolValue := func(key string) bool {
		value, _ := body[key].(bool)
		return value
	}
	numberValue := func(key string) string {
		switch value := body[key].(type) {
		case json.Number:
			return value.String()
		case float64:
			return fmt.Sprint(value)
		case int:
			return fmt.Sprint(value)
		default:
			return ""
		}
	}
	stringList := func(key string) []string {
		value, _ := body[key].([]any)
		out := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
		return out
	}
	appendOptional := func(args []string, key, flag string) []string {
		if value := stringValue(key); value != "" {
			return append(args, flag, value)
		}
		return args
	}

	switch name {
	case "experiments/create":
		job, err := required("job")
		if err != nil {
			return nil, err
		}
		args := []string{"experiments", "create", "--job", job, "--json"}
		args = appendOptional(args, "id", "--id")
		args = appendOptional(args, "description", "--description")
		args = appendOptional(args, "note", "--note")
		return append(args, forge.rootArgs(true)...), nil
	case "experiments/compare":
		id, err := required("id")
		if err != nil {
			return nil, err
		}
		args := []string{"experiments", "compare", "--id", id, "--json"}
		args = appendOptional(args, "out", "--out")
		return append(args, forge.rootArgs(true)...), nil
	case "experiments/promote":
		id, err := required("id")
		if err != nil {
			return nil, err
		}
		args := []string{"experiments", "promote", "--id", id, "--json"}
		args = appendOptional(args, "job", "--job")
		args = appendOptional(args, "role", "--role")
		args = appendOptional(args, "variant", "--variant")
		return append(args, forge.rootArgs(true)...), nil
	case "variants/promote":
		job, err := required("job")
		if err != nil {
			return nil, err
		}
		args := []string{"variants", "promote", "--job", job, "--json"}
		args = appendOptional(args, "role", "--role")
		args = appendOptional(args, "id", "--id")
		return append(args, forge.rootArgs(true)...), nil
	case "variants/rollback":
		role, err := required("role")
		if err != nil {
			return nil, err
		}
		reason, err := required("reason")
		if err != nil {
			return nil, err
		}
		args := []string{"variants", "rollback", "--role", role, "--reason", reason, "--json"}
		return append(args, forge.rootArgs(true)...), nil
	case "adapters/check":
		id, err := required("id")
		if err != nil {
			return nil, err
		}
		target, err := required("target")
		if err != nil {
			return nil, err
		}
		args := []string{"adapters", "check", "--id", id, "--target", target, "--json"}
		return append(args, forge.rootArgs(true)...), nil
	case "adapters/register":
		job, err := required("job")
		if err != nil {
			return nil, err
		}
		args := []string{"adapters", "register", "--job", job, "--json"}
		args = appendOptional(args, "variant", "--variant")
		return append(args, forge.rootArgs(true)...), nil
	case "adapters/materialize":
		id, err := required("id")
		if err != nil {
			return nil, err
		}
		target, err := required("target")
		if err != nil {
			return nil, err
		}
		baseModel, err := required("base_model")
		if err != nil {
			return nil, err
		}
		args := []string{"adapters", "materialize", "--id", id, "--target", target, "--base-model", baseModel, "--json"}
		args = appendOptional(args, "model_id", "--model-id")
		args = appendOptional(args, "out", "--out")
		return append(args, forge.rootArgs(true)...), nil
	case "engines/qualify":
		if boolValue("gpu") && boolValue("no_gpu") {
			return nil, errors.New("gpu and no_gpu are mutually exclusive")
		}
		recipe, err := required("recipe")
		if err != nil {
			return nil, err
		}
		args := []string{"engines", "qualify", "--recipe", recipe, "--json"}
		args = appendOptional(args, "platform", "--platform")
		if boolValue("gpu") {
			args = append(args, "--gpu")
		}
		if boolValue("no_gpu") {
			args = append(args, "--no-gpu")
		}
		if boolValue("allow_unqualified") {
			args = append(args, "--allow-unqualified")
		}
		return args, nil
	case "datasets/verify":
		file, err := required("file")
		if err != nil {
			return nil, err
		}
		args := []string{"datasets", "verify", "--file", file, "--json"}
		if boolValue("fast") {
			args = append(args, "--fast")
		}
		return args, nil
	case "serving/verify":
		planPath, err := required("plan")
		if err != nil {
			return nil, err
		}
		return []string{"variants", "serve-verify", "--plan", planPath, "--json"}, nil
	case "plans/pin-tools":
		file, err := required("file")
		if err != nil {
			return nil, err
		}
		out, err := required("out")
		if err != nil {
			return nil, err
		}
		args := []string{"plans", "pin-tools", "--file", file, "--out", out, "--json"}
		args = appendOptional(args, "receipt", "--receipt")
		args = appendOptional(args, "platform", "--platform")
		if boolValue("gpu") {
			args = append(args, "--gpu")
		}
		if boolValue("no_gpu") {
			args = append(args, "--no-gpu")
		}
		return args, nil
	case "workers/register":
		id, err := required("id")
		if err != nil {
			return nil, err
		}
		args := []string{"workers", "register", "--id", id, "--json"}
		args = appendOptional(args, "hostname", "--hostname")
		args = appendOptional(args, "platform", "--platform")
		args = appendOptional(args, "ttl", "--ttl")
		if gpuCount := numberValue("gpu_count"); gpuCount != "" {
			args = append(args, "--gpu-count", gpuCount)
		}
		for _, label := range stringList("labels") {
			args = append(args, "--label", label)
		}
		return append(args, forge.rootArgs(true)...), nil
	case "workers/dispatch":
		job, err := required("job")
		if err != nil {
			return nil, err
		}
		workerID, err := required("worker")
		if err != nil {
			return nil, err
		}
		args := []string{"workers", "dispatch", "--job", job, "--worker", workerID, "--json"}
		args = appendOptional(args, "ttl", "--ttl")
		if boolValue("force") {
			args = append(args, "--force")
		}
		return append(args, forge.rootArgs(true)...), nil
	case "workers/release":
		job, err := required("job")
		if err != nil {
			return nil, err
		}
		args := []string{"workers", "release", "--job", job, "--json"}
		return append(args, forge.rootArgs(true)...), nil
	default:
		return nil, fmt.Errorf("unknown action %q", name)
	}
}

func writeActionError(w http.ResponseWriter, status int, action string, result RunResult, err error) {
	writeJSON(w, status, actionResponse{
		Action: action, Command: result.Command, Output: result.Output,
		Stdout: result.Stdout, Stderr: result.Stderr, Error: err.Error(),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Flush keeps the logging wrapper transparent to the SSE handler.
func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		slog.Info("http request", "method", r.Method, "path", r.URL.Path, "status", recorder.status, "duration", time.Since(start).Round(time.Millisecond))
	})
}
