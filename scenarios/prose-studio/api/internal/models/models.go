// Package models exposes Prose Studio's local-model and corpus controls.
// Durable dataset and training state remains owned by resource-model-forge.
package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxBody = 1 << 20

type commandRunner func(context.Context, ...string) ([]byte, error)

// Register mounts the model and corpus endpoints on mux. Forge mutations are
// translated to a closed set of resource-model-forge operations.
func Register(mux *http.ServeMux, stores ...*sql.DB) {
	forge := newForgeRunner()
	if len(stores) > 0 {
		s := trainingStore{stores[0], forge}
		for _, r := range ServingRoutes {
			mux.HandleFunc(r.Method+" /api/v1/models/"+r.Path, func(w http.ResponseWriter, req *http.Request) { s.binding(r.ID, w, req) })
		}
		workers := &collectionWorkers{db: stores[0], browser: browserCommand}
		for _, r := range Routes {
			mux.HandleFunc(r.Method+" /api/v1/models/"+r.Path, func(w http.ResponseWriter, req *http.Request) { s.serve(r.ID, w, req, workers) })
		}
	}
	mux.HandleFunc("GET /api/v1/models/roles", roles)
	mux.HandleFunc("GET /api/v1/models/report", func(w http.ResponseWriter, r *http.Request) {
		forgeJSON(w, r, forge, "studio", "report", "--format", "json")
	})
	mux.HandleFunc("POST /api/v1/models/datasets/build", buildCorpus(forge))
	mux.HandleFunc("POST /api/v1/models/datasets/inspect", datasetAction(forge, "inspect"))
	mux.HandleFunc("POST /api/v1/models/datasets/verify", datasetAction(forge, "verify"))
	mux.HandleFunc("POST /api/v1/models/datasets/ingest", ingestDataset(forge))
	mux.HandleFunc("POST /api/v1/models/jobs/prepare", prepareTraining(forge, stores...))
	mux.HandleFunc("POST /api/v1/models/jobs/run", runTraining(forge, stores...))
	mux.HandleFunc("GET /api/v1/models/jobs/{id}/events", jobEvents())
}

// List local manifest paths only. Inspection and verification stay with Forge.
func datasets() []string {
	root := forgeDataRoot()
	paths := []string{}
	if root == "" {
		return paths
	}
	dirs, _ := os.ReadDir(root)
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		if file, ok := safeManifestPath(filepath.Join(root, dir.Name(), "dataset", "dataset.json"), root); ok {
			paths = append(paths, file)
		}
		if file, ok := safeManifestPath(filepath.Join(root, dir.Name(), "dataset.json"), root); ok {
			paths = append(paths, file)
		}
	}
	return paths
}

// forgeCommand translates a closed Model Forge invocation into a non-shell
// argv. The executable is fixed; the command group, action and literal tokens
// are allowlisted; every value is validated as a single UTF-8 argument with no
// control characters and no leading option dash.
func forgeArgv(args ...string) ([]string, error) {
	if len(args) < 2 {
		return nil, errors.New("invalid Model Forge command")
	}
	if servingForgeGroup(args[0]) {
		return servingForgeArgv(args)
	}
	if !forgeGroup(args[0]) || !forgeAction(args[1]) {
		return nil, errors.New("unsupported Model Forge command")
	}
	argv := make([]string, 0, len(args))
	for _, arg := range args {
		if _, ok := forgeLiteralArgs[arg]; ok {
			argv = append(argv, arg)
			continue
		}
		if len(arg) == 0 || len(arg) > 4096 || strings.HasPrefix(arg, "-") || !utf8.ValidString(arg) {
			return nil, errors.New("invalid Model Forge argument")
		}
		for _, r := range arg {
			if unicode.IsControl(r) {
				return nil, errors.New("invalid Model Forge argument")
			}
		}
		argv = append(argv, arg)
	}
	return argv, nil
}

func forgeCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	argv, err := forgeArgv(args...)
	if err != nil {
		return nil, err
	}
	// #nosec G702 -- fixed executable, no shell; forgeArgv allowlists the
	// command/action/options and rejects control characters and leading dashes.
	return exec.CommandContext(ctx, "resource-model-forge", argv...), nil
}

var forgeLiteralArgs = map[string]struct{}{
	"datasets": {}, "jobs": {}, "studio": {}, "variants": {}, "adapters": {},
	"recipes": {}, "plans": {}, "evaluation": {}, "engines": {},
	"ingest": {}, "inspect": {}, "verify": {}, "scan": {}, "build": {}, "get": {},
	"watch": {}, "create": {}, "run": {}, "cancel": {}, "admit-check": {},
	"evaluate": {}, "report": {}, "promote": {}, "check": {}, "list": {},
	"estimate-capacity": {}, "pin-tools": {}, "suite": {}, "gate": {}, "qualify": {},
	"--json": {}, "--root": {}, "--file": {}, "--spec": {}, "--build": {},
	"--license-reviewed": {}, "--scrub": {}, "--dry-run": {}, "--defer": {},
	"--run-estimate": {}, "--verify-digests": {}, "--after": {}, "--by": {},
	"--start-now": {}, "--id": {}, "--plan": {}, "--out": {}, "--gpu": {},
	"--input": {}, "--dataset": {}, "--split": {}, "--input-field": {},
	"--grader": {}, "--system-prompt": {}, "--recipe": {}, "--follow": {},
	"--from-event": {}, "--from-progress": {}, "--result": {}, "--promote": {},
	"--target": {}, "--role": {}, "--format": {}, "--reason": {}, "--job": {},
	"json": {}, "reject": {}, "redact": {}, "heldout": {}, "text": {},
	"rewrite_v2": {}, "qlora-sft": {}, "ollama": {},
}

func forgeGroup(value string) bool {
	switch value {
	case "datasets", "jobs", "studio", "variants", "adapters", "recipes", "plans", "evaluation", "engines":
		return true
	default:
		return false
	}
}

func forgeAction(value string) bool {
	switch value {
	case "ingest", "inspect", "verify", "scan", "build", "get", "watch", "create", "run", "cancel", "admit-check",
		"evaluate", "report", "promote", "check", "list", "estimate-capacity", "pin-tools", "suite", "gate", "qualify":
		return true
	default:
		return false
	}
}

func newForgeRunner() commandRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) < 2 {
			return nil, errors.New("invalid Model Forge command")
		}
		if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_ROOT")); root != "" && (args[0] == "jobs" && args[1] != "get" || args[0] == "studio" || args[0] == "variants" || args[0] == "adapters") {
			args = append(args, "--root", root)
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd, err := forgeCommand(ctx, args...)
		if err != nil {
			return nil, err
		}
		out, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return nil, errors.New("Model Forge declined this operation. Check its local job status and toolchain.")
			}
			return nil, fmt.Errorf("model-forge unavailable: %w", err)
		}
		if !json.Valid(out) {
			return nil, errors.New("model-forge returned invalid JSON")
		}
		return out, nil
	}
}

func datasetAction(run commandRunner, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			File string `json:"file"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		file, ok := safeManifestPath(body.File, forgeDataRoot())
		if !ok {
			writeError(w, http.StatusBadRequest, "file must be an absolute dataset manifest path")
			return
		}
		out, err := run(r.Context(), "datasets", action, "--file", file, "--json")
		writeResult(w, out, err)
	}
}

func ingestDataset(run commandRunner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Spec            string `json:"spec"`
			Build           bool   `json:"build"`
			LicenseReviewed bool   `json:"licenseReviewed"`
			Scrub           string `json:"scrub"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		spec, ok := safeManifestPath(body.Spec, forgeDataRoot())
		if !ok || !textSourceSpec(spec) {
			writeError(w, http.StatusBadRequest, "choose a reviewed local text ingest spec inside the Forge dataset root")
			return
		}
		args := []string{"datasets", "ingest", "--spec", spec, "--json"}
		if body.Build {
			args = append(args, "--build")
		}
		if body.LicenseReviewed {
			args = append(args, "--license-reviewed")
		}
		if body.Scrub != "" {
			if body.Scrub != "reject" && body.Scrub != "redact" {
				writeError(w, http.StatusBadRequest, "scrub must be reject or redact")
				return
			}
			args = append(args, "--scrub", body.Scrub)
		}
		out, err := run(r.Context(), args...)
		writeResult(w, out, err)
	}
}

var planDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var resourceID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

func forgeDataRoot() string {
	if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_DATA_ROOT")); root != "" {
		return root
	}
	root := forgeRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "datasets")
}

func forgeRoot() string {
	for _, key := range []string{"MODEL_FORGE_ROOT", "RESOURCE_DATA_DIR", "MODEL_FORGE_DATA_DIR"} {
		if root := strings.TrimSpace(os.Getenv(key)); filepath.IsAbs(root) {
			return root
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "vrooli", "resources", "model-forge")
}

func safeManifestPath(value, root string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || root == "" || !filepath.IsAbs(value) {
		return "", false
	}
	clean := filepath.Clean(value)
	if clean != value {
		return "", false
	}
	allowedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return insideRoot(allowedRoot, resolved)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain one JSON value")
		return false
	}
	return true
}

func forgeJSON(w http.ResponseWriter, r *http.Request, run commandRunner, args ...string) {
	out, err := run(r.Context(), args...)
	writeResult(w, out, err)
}

func writeResult(w http.ResponseWriter, out []byte, err error) {
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// More powerful adapters such as shell exporters belong to the owner CLI.
// The workspace accepts reviewed text-only specs from its corpus directory.
func textSourceSpec(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var spec struct {
		Sources []struct {
			Kind string `json:"kind"`
		} `json:"sources"`
	}
	if json.NewDecoder(io.LimitReader(f, maxBody)).Decode(&spec) != nil || len(spec.Sources) == 0 {
		return false
	}
	for _, s := range spec.Sources {
		if s.Kind != "text" {
			return false
		}
	}
	return true
}

func insideRoot(allowedRoot, resolved string) (string, bool) {
	rel, err := filepath.Rel(allowedRoot, resolved)
	return resolved, err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
