// Package models exposes Prose Studio's local-model and corpus controls.
// Durable dataset and training state remains owned by resource-model-forge.
package models

import (
	"bufio"
	"context"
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
)

const maxBody = 1 << 20

type commandRunner func(context.Context, ...string) ([]byte, error)

// Register mounts the model and corpus endpoints on mux. Forge mutations are
// translated to a closed set of resource-model-forge operations.
func Register(mux *http.ServeMux) {
	forge := newForgeRunner()
	mux.HandleFunc("GET /api/v1/models/roles", roles)
	mux.HandleFunc("GET /api/v1/models/report", func(w http.ResponseWriter, r *http.Request) {
		forgeJSON(w, r, forge, "studio", "report", "--format", "json")
	})
	mux.HandleFunc("POST /api/v1/models/datasets/build", buildCorpus(forge))
	mux.HandleFunc("POST /api/v1/models/datasets/inspect", datasetAction(forge, "inspect"))
	mux.HandleFunc("POST /api/v1/models/datasets/verify", datasetAction(forge, "verify"))
	mux.HandleFunc("POST /api/v1/models/datasets/ingest", ingestDataset(forge))
	mux.HandleFunc("POST /api/v1/models/jobs/prepare", prepareTraining(forge))
	mux.HandleFunc("POST /api/v1/models/jobs/run", runTraining(forge))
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
func newForgeRunner() commandRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_ROOT")); root != "" && (args[0] == "jobs" || args[0] == "studio") {
			args = append(args, "--root", root)
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "resource-model-forge", args...)
		out, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return nil, fmt.Errorf("model-forge: %s", strings.TrimSpace(string(exitErr.Stderr)))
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

func runTraining(run commandRunner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JobID        string `json:"jobId"`
			DryRun       bool   `json:"dryRun"`
			Confirmation string `json:"confirmation"`
			PlanSHA256   string `json:"planSha256"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if !resourceID.MatchString(body.JobID) {
			writeError(w, http.StatusBadRequest, "jobId is invalid")
			return
		}
		args := []string{"jobs", "run", "--id", body.JobID, "--json"}
		if body.DryRun {
			args = append(args, "--dry-run")
		} else {
			if body.Confirmation != "I reviewed the plan and authorize training" {
				writeError(w, http.StatusBadRequest, "explicit reviewed confirmation is required to submit training")
				return
			}
			if !planDigest.MatchString(body.PlanSHA256) {
				writeError(w, http.StatusBadRequest, "preview this job and supply its planSha256 before submission")
				return
			}
			// Forge owns the immutable plan. Check the current dry run against the
			// digest the operator actually reviewed, including for externally created jobs.
			current, err := run(r.Context(), append(args, "--dry-run")...)
			if err != nil {
				writeError(w, http.StatusBadGateway, err.Error())
				return
			}
			var receipt struct {
				Job string `json:"job_id"`
				SHA string `json:"plan_sha256"`
			}
			if json.Unmarshal(current, &receipt) != nil || receipt.Job != body.JobID || receipt.SHA != body.PlanSHA256 {
				writeError(w, http.StatusConflict, "The Forge plan no longer matches the preview. Preview it again before submitting.")
				return
			}
			args = append(args, "--defer", "--run-estimate", "45m", "--verify-digests")
		}
		out, err := run(r.Context(), args...)
		writeResult(w, out, err)
	}
}

var planDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var resourceID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

func jobEvents() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !resourceID.MatchString(id) {
			writeError(w, http.StatusBadRequest, "invalid job id")
			return
		}
		args := []string{"jobs", "watch", "--id", id, "--follow", "--json"}
		if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_ROOT")); root != "" && args[0] != "datasets" {
			args = append(args, "--root", root)
		}
		cmd := exec.CommandContext(r.Context(), "resource-model-forge", args...)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := cmd.Start(); err != nil {
			writeError(w, http.StatusBadGateway, "model-forge unavailable: "+err.Error())
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			writeError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
		for scanner.Scan() {
			if _, err := fmt.Fprintf(w, "data: %s\n\n", scanner.Text()); err != nil {
				break
			}
			flusher.Flush()
		}
		_ = cmd.Wait()
	}
}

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
	rel, err := filepath.Rel(allowedRoot, resolved)
	return resolved, err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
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
	} else if err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid trailing request data")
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
