package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// TransportSchema is the HTTP transport version.
const TransportSchema = "model-variant-worker-transport/v1"

// Server is the coordinator-side HTTP surface over the shared worker ledger.
// It does not execute jobs and does not own the job ledger; it only schedules
// and leases placements.
type Server struct {
	Root  string
	Token string
	Now   func() time.Time
}

// NewServer returns a coordinator for one absolute data root.
func NewServer(root, token string) (*Server, error) {
	if err := validateRoot(root); err != nil {
		return nil, err
	}
	token = strings.TrimSpace(token)
	if len(token) < 16 {
		return nil, errors.New("worker transport token must be at least 16 characters")
	}
	return &Server{Root: root, Token: token}, nil
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Handler returns the authenticated HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		writeHTTPJSON(w, http.StatusOK, map[string]any{"schema": TransportSchema, "ok": true})
	})
	mux.HandleFunc("/v1/workers/register", s.auth(s.handleRegister))
	mux.HandleFunc("/v1/workers/heartbeat", s.auth(s.handleHeartbeat))
	mux.HandleFunc("/v1/workers/state", s.auth(s.handleState))
	mux.HandleFunc("/v1/workers", s.auth(s.handleWorkers))
	mux.HandleFunc("/v1/assignments", s.auth(s.handleAssignments))
	mux.HandleFunc("/v1/assignments/", s.auth(s.handleAssignment))
	mux.HandleFunc("/v1/schedule", s.auth(s.handleSchedule))
	mux.HandleFunc("/v1/jobs/", s.auth(s.handleJob))
	mux.HandleFunc("/v1/blobs/", s.auth(s.handleBlob))
	mux.HandleFunc("/v1/results/", s.auth(s.handleResult))
	return mux
}

// ListenAndServe serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		presented := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if len(presented) != len(s.Token) || subtle.ConstantTimeCompare([]byte(presented), []byte(s.Token)) != 1 {
			writeHTTPError(w, http.StatusUnauthorized, "invalid worker transport token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var request Worker
	if err := decodeHTTPBody(r, &request); err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	registered, err := Register(s.Root, request, s.now())
	if err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, registered)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var request struct {
		ID         string `json:"id"`
		TTLSeconds int    `json:"ttl_seconds,omitempty"`
	}
	if err := decodeHTTPBody(r, &request); err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	worker, err := Heartbeat(s.Root, request.ID, time.Duration(request.TTLSeconds)*time.Second, s.now())
	if err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, worker)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var request struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	if err := decodeHTTPBody(r, &request); err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	worker, err := SetState(s.Root, request.ID, request.State, s.now())
	if err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, worker)
}

func (s *Server) handleWorkers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	prune := r.URL.Query().Get("prune") == "true"
	workers, err := List(s.Root, s.now(), prune)
	if err != nil {
		writeHTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, map[string]any{"workers": workers})
}

func (s *Server) handleAssignments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		assignments, err := ListAssignments(s.Root, s.now())
		if err != nil {
			writeHTTPError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, map[string]any{"assignments": assignments})
	case http.MethodPost:
		var request struct {
			JobID      string `json:"job_id"`
			WorkerID   string `json:"worker_id"`
			PlanSHA256 string `json:"plan_sha256"`
			Role       string `json:"role"`
			TTLSeconds int    `json:"ttl_seconds,omitempty"`
			Force      bool   `json:"force,omitempty"`
		}
		if err := decodeHTTPBody(r, &request); err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		assignment, err := Dispatch(s.Root, Assignment{
			JobID: request.JobID, WorkerID: request.WorkerID,
			PlanSHA256: request.PlanSHA256, Role: request.Role,
		}, time.Duration(request.TTLSeconds)*time.Second, request.Force, s.now())
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, assignment)
	default:
		writeHTTPError(w, http.StatusMethodNotAllowed, "GET or POST required")
	}
}

func (s *Server) handleAssignment(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/assignments/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeHTTPError(w, http.StatusNotFound, "assignment id is required")
		return
	}
	jobID := parts[0]
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		assignment, found, err := LoadAssignment(s.Root, jobID)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !found {
			writeHTTPError(w, http.StatusNotFound, "assignment not found")
			return
		}
		writeHTTPJSON(w, http.StatusOK, assignment)
		return
	}
	switch parts[1] {
	case "claim":
		if r.Method != http.MethodPost {
			writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var request struct {
			WorkerID string `json:"worker_id"`
		}
		if err := decodeHTTPBody(r, &request); err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		assignment, err := Claim(s.Root, jobID, request.WorkerID, s.now())
		if err != nil {
			writeHTTPError(w, http.StatusConflict, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, assignment)
	case "release":
		if r.Method != http.MethodPost {
			writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		assignment, err := Release(s.Root, jobID, s.now())
		if err != nil {
			writeHTTPError(w, http.StatusConflict, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, assignment)
	default:
		writeHTTPError(w, http.StatusNotFound, "unknown assignment action")
	}
}

func (s *Server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var request struct {
		JobID        string       `json:"job_id"`
		PlanSHA256   string       `json:"plan_sha256"`
		Role         string       `json:"role"`
		TTLSeconds   int          `json:"ttl_seconds,omitempty"`
		Requirements Requirements `json:"requirements,omitempty"`
	}
	if err := decodeHTTPBody(r, &request); err != nil {
		writeHTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	assignment, err := Schedule(s.Root, Assignment{
		JobID: request.JobID, PlanSHA256: request.PlanSHA256, Role: request.Role,
	}, request.Requirements, time.Duration(request.TTLSeconds)*time.Second, s.now())
	if err != nil {
		writeHTTPError(w, http.StatusConflict, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, assignment)
}

// ResultSchema identifies a worker result report.
const ResultSchema = "model-variant-worker-result/v1"

// ArtifactUpload is one result file the worker uploaded by digest.
type ArtifactUpload struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// ResultUpload is the worker's post-run report.
type ResultUpload struct {
	WorkerID         string           `json:"worker_id"`
	State            string           `json:"state"`
	LocalPlanSHA256  string           `json:"local_plan_sha256"`
	Artifacts        []ArtifactUpload `json:"artifacts,omitempty"`
	RunReceiptSHA256 string           `json:"run_receipt_sha256,omitempty"`
	RunReceipt       []byte           `json:"run_receipt,omitempty"`
	Message          string           `json:"message,omitempty"`
	ReportedAt       time.Time        `json:"reported_at"`
}

// ResultManifest is the coordinator's durable record of one worker result.
type ResultManifest struct {
	Schema           string           `json:"schema"`
	JobID            string           `json:"job_id"`
	SourcePlanSHA256 string           `json:"source_plan_sha256"`
	WorkerID         string           `json:"worker_id"`
	State            string           `json:"state"`
	LocalPlanSHA256  string           `json:"local_plan_sha256"`
	Artifacts        []ArtifactUpload `json:"artifacts,omitempty"`
	RunReceiptSHA256 string           `json:"run_receipt_sha256,omitempty"`
	RunReceipt       []byte           `json:"run_receipt,omitempty"`
	Message          string           `json:"message,omitempty"`
	ReportedAt       time.Time        `json:"reported_at"`
	Collected        bool             `json:"collected,omitempty"`
	CollectedAt      *time.Time       `json:"collected_at,omitempty"`
}

func resultPath(root, jobID string) string {
	return filepath.Join(root, "transfer", "results", jobID+".json")
}

// ResultPath returns the durable result manifest path for one job.
func ResultPath(root, jobID string) string {
	return resultPath(root, jobID)
}

// handleJob serves the immutable plan, pinned inputs, and result report for one
// job. The coordinator never streams a path supplied by a client; it resolves
// the requested digest inside the job's own plan.
func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/jobs/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 || parts[0] == "" {
		writeHTTPError(w, http.StatusNotFound, "job action is required")
		return
	}
	jobID := parts[0]
	store, err := modelvariant.NewFileStore(filepath.Join(s.Root, "ledger"))
	if err != nil {
		writeHTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	record, err := store.Get(r.Context(), jobID)
	if err != nil {
		writeHTTPError(w, http.StatusNotFound, "job not found")
		return
	}
	switch parts[1] {
	case "plan":
		if r.Method != http.MethodGet {
			writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		writeHTTPJSON(w, http.StatusOK, record.Plan)
	case "inputs":
		if len(parts) != 3 {
			writeHTTPError(w, http.StatusNotFound, "input digest is required")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		path, bytes, err := planInputPath(record.Plan, parts[2])
		if err != nil {
			writeHTTPError(w, http.StatusNotFound, err.Error())
			return
		}
		// #nosec G304 -- path is resolved from the job's own pinned plan input.
		file, err := os.Open(path)
		if err != nil {
			writeHTTPError(w, http.StatusNotFound, "pinned input is unavailable")
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			writeHTTPError(w, http.StatusNotFound, "pinned input is not a regular file")
			return
		}
		if bytes > 0 && info.Size() != bytes {
			writeHTTPError(w, http.StatusConflict, "pinned input size does not match the plan")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, filepath.Base(path), info.ModTime(), file)
	case "result":
		if r.Method != http.MethodPost {
			writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var upload ResultUpload
		if err := decodeHTTPBody(r, &upload); err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		manifest, err := s.recordResult(record, upload)
		if err != nil {
			writeHTTPError(w, http.StatusConflict, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, manifest)
	default:
		writeHTTPError(w, http.StatusNotFound, "unknown job action")
	}
}

func planInputPath(plan modelvariant.Plan, sha string) (string, int64, error) {
	if !digestPattern.MatchString(sha) {
		return "", 0, errors.New("input digest must be 64 lowercase hex characters")
	}
	candidates := []modelvariant.FilePin{}
	candidates = append(candidates, plan.Base.Files...)
	if plan.Dataset != nil {
		candidates = append(candidates, plan.Dataset.Files...)
	}
	if plan.Adapter != nil {
		candidates = append(candidates, plan.Adapter.Files...)
	}
	if plan.Teacher != nil {
		candidates = append(candidates, plan.Teacher.Files...)
	}
	for _, pin := range candidates {
		if pin.SHA256 == sha {
			return pin.Path, pin.Bytes, nil
		}
	}
	for _, rights := range planRightsRefs(plan) {
		if rights.SHA256 == sha {
			return rights.Ref, 0, nil
		}
	}
	return "", 0, errors.New("digest is not a pinned input of this job")
}

func planRightsRefs(plan modelvariant.Plan) []modelvariant.RightsPin {
	out := []modelvariant.RightsPin{plan.Rights, plan.BaseRights}
	if plan.DatasetRights != nil {
		out = append(out, *plan.DatasetRights)
	}
	if plan.Dataset != nil && strings.TrimSpace(plan.Dataset.RightsRef) != "" {
		out = append(out, modelvariant.RightsPin{Ref: plan.Dataset.RightsRef, SHA256: plan.Dataset.RightsSHA256})
	}
	if plan.Adapter != nil {
		out = append(out, plan.Adapter.Rights)
	}
	if plan.Teacher != nil {
		out = append(out, plan.Teacher.Rights)
	}
	return out
}

func (s *Server) recordResult(record modelvariant.JobRecord, upload ResultUpload) (ResultManifest, error) {
	if strings.TrimSpace(upload.WorkerID) == "" {
		return ResultManifest{}, errors.New("result needs the reporting worker id")
	}
	if len(upload.RunReceipt) > 0 {
		if got := sha256HexBytes(upload.RunReceipt); got != upload.RunReceiptSHA256 {
			return ResultManifest{}, errors.New("run receipt digest does not match the uploaded bytes")
		}
	}
	for _, artifact := range upload.Artifacts {
		if !digestPattern.MatchString(artifact.SHA256) {
			return ResultManifest{}, fmt.Errorf("artifact %s has an invalid digest", artifact.Path)
		}
		file, size, err := OpenBlob(s.Root, artifact.SHA256)
		if err != nil {
			return ResultManifest{}, fmt.Errorf("artifact %s was not uploaded", artifact.SHA256)
		}
		_ = file.Close()
		if artifact.Bytes > 0 && size != artifact.Bytes {
			return ResultManifest{}, fmt.Errorf("artifact %s is %d bytes, expected %d", artifact.SHA256, size, artifact.Bytes)
		}
	}
	manifest := ResultManifest{
		Schema: ResultSchema, JobID: record.JobID, SourcePlanSHA256: record.PlanSHA256,
		WorkerID: upload.WorkerID, State: upload.State, LocalPlanSHA256: upload.LocalPlanSHA256,
		Artifacts: upload.Artifacts, RunReceiptSHA256: upload.RunReceiptSHA256, RunReceipt: upload.RunReceipt,
		Message: upload.Message, ReportedAt: s.now(),
	}
	if manifest.ReportedAt.IsZero() {
		manifest.ReportedAt = time.Now().UTC()
	}
	if err := writeJSON(resultPath(s.Root, record.JobID), manifest); err != nil {
		return ResultManifest{}, err
	}
	return manifest, nil
}

func (s *Server) handleResult(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/results/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeHTTPError(w, http.StatusNotFound, "result id is required")
		return
	}
	jobID := parts[0]
	if !idPattern.MatchString(jobID) {
		writeHTTPError(w, http.StatusNotFound, "result id is invalid")
		return
	}
	if len(parts) == 2 && parts[1] == "collected" {
		if r.Method != http.MethodPost {
			writeHTTPError(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		manifest, err := s.markCollected(jobID)
		if err != nil {
			writeHTTPError(w, http.StatusNotFound, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, manifest)
		return
	}
	if len(parts) != 1 {
		writeHTTPError(w, http.StatusNotFound, "unknown result action")
		return
	}
	if r.Method != http.MethodGet {
		writeHTTPError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	// #nosec G304 -- jobID is validated to a single path component above.
	body, err := os.ReadFile(resultPath(s.Root, jobID))
	if err != nil {
		writeHTTPError(w, http.StatusNotFound, "result not found")
		return
	}
	var manifest ResultManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		writeHTTPError(w, http.StatusInternalServerError, "stored result is invalid")
		return
	}
	writeHTTPJSON(w, http.StatusOK, manifest)
}

func (s *Server) markCollected(jobID string) (ResultManifest, error) {
	// #nosec G304 -- jobID is validated to a single path component by handleResult.
	body, err := os.ReadFile(resultPath(s.Root, jobID))
	if err != nil {
		return ResultManifest{}, errors.New("result not found")
	}
	var manifest ResultManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return ResultManifest{}, errors.New("stored result is invalid")
	}
	now := s.now()
	manifest.Collected = true
	manifest.CollectedAt = &now
	if err := writeJSON(resultPath(s.Root, jobID), manifest); err != nil {
		return ResultManifest{}, err
	}
	return manifest, nil
}

func (s *Server) handleBlob(w http.ResponseWriter, r *http.Request) {
	sha := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/blobs/"), "/")
	if !digestPattern.MatchString(sha) {
		writeHTTPError(w, http.StatusBadRequest, "blob digest must be 64 lowercase hex characters")
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		file, size, err := OpenBlob(s.Root, sha)
		if err != nil {
			writeHTTPError(w, http.StatusNotFound, "blob not found")
			return
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = io.Copy(w, file)
	case http.MethodPut, http.MethodPost:
		expected := r.ContentLength
		if expected < 0 {
			expected = 0
		}
		blob, err := PutBlob(s.Root, sha, expected, r.Body)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeHTTPJSON(w, http.StatusOK, blob)
	default:
		writeHTTPError(w, http.StatusMethodNotAllowed, "GET, HEAD, or PUT required")
	}
}

func sha256HexBytes(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Client talks to a coordinator.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// NewClient validates a coordinator URL and token.
func NewClient(baseURL, token string) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("coordinator URL is required")
	}
	if len(strings.TrimSpace(token)) < 16 {
		return nil, errors.New("worker transport token must be at least 16 characters")
	}
	return &Client{BaseURL: baseURL, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}}, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var problem struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(payload, &problem)
		if problem.Error == "" {
			problem.Error = strings.TrimSpace(string(payload))
		}
		return fmt.Errorf("worker coordinator %s %s: %s", method, path, problem.Error)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(payload, out)
}

// Register registers or refreshes a worker.
func (c *Client) Register(ctx context.Context, worker Worker) (Worker, error) {
	var out Worker
	return out, c.do(ctx, http.MethodPost, "/v1/workers/register", worker, &out)
}

// Heartbeat refreshes a worker lease.
func (c *Client) Heartbeat(ctx context.Context, id string, ttl time.Duration) (Worker, error) {
	var out Worker
	err := c.do(ctx, http.MethodPost, "/v1/workers/heartbeat", map[string]any{
		"id": id, "ttl_seconds": int(ttl / time.Second),
	}, &out)
	return out, err
}

// SetState changes a worker's advertised state.
func (c *Client) SetState(ctx context.Context, id, state string) (Worker, error) {
	var out Worker
	return out, c.do(ctx, http.MethodPost, "/v1/workers/state", map[string]any{"id": id, "state": state}, &out)
}

// Workers lists workers.
func (c *Client) Workers(ctx context.Context, prune bool) ([]Worker, error) {
	var out struct {
		Workers []Worker `json:"workers"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/workers?prune="+strconv.FormatBool(prune), nil, &out)
	return out.Workers, err
}

// Assignments lists assignments.
func (c *Client) Assignments(ctx context.Context) ([]Assignment, error) {
	var out struct {
		Assignments []Assignment `json:"assignments"`
	}
	return out.Assignments, c.do(ctx, http.MethodGet, "/v1/assignments", nil, &out)
}

// Dispatch assigns one job to one worker.
func (c *Client) Dispatch(ctx context.Context, assignment Assignment, ttl time.Duration, force bool) (Assignment, error) {
	var out Assignment
	err := c.do(ctx, http.MethodPost, "/v1/assignments", map[string]any{
		"job_id": assignment.JobID, "worker_id": assignment.WorkerID,
		"plan_sha256": assignment.PlanSHA256, "role": assignment.Role,
		"ttl_seconds": int(ttl / time.Second), "force": force,
	}, &out)
	return out, err
}

// Schedule asks the coordinator to pick a worker by capability.
func (c *Client) Schedule(ctx context.Context, assignment Assignment, req Requirements, ttl time.Duration) (Assignment, error) {
	var out Assignment
	err := c.do(ctx, http.MethodPost, "/v1/schedule", map[string]any{
		"job_id": assignment.JobID, "plan_sha256": assignment.PlanSHA256, "role": assignment.Role,
		"ttl_seconds": int(ttl / time.Second), "requirements": req,
	}, &out)
	return out, err
}

// Assignment returns one assignment.
func (c *Client) Assignment(ctx context.Context, jobID string) (Assignment, error) {
	var out Assignment
	return out, c.do(ctx, http.MethodGet, "/v1/assignments/"+jobID, nil, &out)
}

// Claim claims an assignment for the expected worker.
func (c *Client) Claim(ctx context.Context, jobID, workerID string) (Assignment, error) {
	var out Assignment
	return out, c.do(ctx, http.MethodPost, "/v1/assignments/"+jobID+"/claim", map[string]any{"worker_id": workerID}, &out)
}

// Release releases an assignment.
func (c *Client) Release(ctx context.Context, jobID string) (Assignment, error) {
	var out Assignment
	return out, c.do(ctx, http.MethodPost, "/v1/assignments/"+jobID+"/release", nil, &out)
}

func decodeHTTPBody(r *http.Request, out any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode request: %w", err)
	}
	return nil
}

func writeHTTPJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeHTTPError(w http.ResponseWriter, status int, message string) {
	writeHTTPJSON(w, status, map[string]any{"schema": TransportSchema, "error": message})
}

// JobPlan fetches the coordinator's immutable plan for one job.
func (c *Client) JobPlan(ctx context.Context, jobID string) (modelvariant.Plan, error) {
	var plan modelvariant.Plan
	return plan, c.do(ctx, http.MethodGet, "/v1/jobs/"+jobID+"/plan", nil, &plan)
}

// FetchInput streams one pinned plan input into dest and verifies its digest.
// It never follows a coordinator-supplied path; the request is a digest.
func (c *Client) FetchInput(ctx context.Context, jobID, sha string, bytes int64, dest string) error {
	if !digestPattern.MatchString(sha) {
		return errors.New("input digest must be 64 lowercase hex characters")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/jobs/"+jobID+"/inputs/"+sha, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	client := c.httpClient()
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("fetch input %s: HTTP %d: %s", sha, response.StatusCode, strings.TrimSpace(string(payload)))
	}
	return writeVerified(response.Body, dest, sha, bytes)
}

// PutBlob uploads one content-addressed result file.
func (c *Client) PutBlob(ctx context.Context, sha string, bytes int64, reader io.Reader) (Blob, error) {
	if !digestPattern.MatchString(sha) {
		return Blob{}, errors.New("blob digest must be 64 lowercase hex characters")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, c.BaseURL+"/v1/blobs/"+sha, reader)
	if err != nil {
		return Blob{}, err
	}
	request.ContentLength = bytes
	request.Header.Set("Content-Type", "application/octet-stream")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	client := c.httpClient()
	response, err := client.Do(request)
	if err != nil {
		return Blob{}, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return Blob{}, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Blob{}, fmt.Errorf("worker coordinator PUT blob: %s", strings.TrimSpace(string(payload)))
	}
	var blob Blob
	if err := json.Unmarshal(payload, &blob); err != nil {
		return Blob{}, err
	}
	return blob, nil
}

// FetchTool downloads a pinned executable from the coordinator blob store. The
// caller must have published it with the same digest.
func (c *Client) FetchTool(ctx context.Context, sha string, bytes int64, dest string) error {
	if err := c.GetBlob(ctx, sha, dest); err != nil {
		return err
	}
	if bytes > 0 {
		info, err := os.Stat(dest)
		if err != nil {
			return err
		}
		if info.Size() != bytes {
			return fmt.Errorf("tool is %d bytes, expected %d", info.Size(), bytes)
		}
	}
	// #nosec G302 -- the provisioned object is an executable, not a data file.
	return os.Chmod(dest, 0o700)
}

// GetBlob downloads and verifies one stored blob into dest.
func (c *Client) GetBlob(ctx context.Context, sha, dest string) error {
	if !digestPattern.MatchString(sha) {
		return errors.New("blob digest must be 64 lowercase hex characters")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/blobs/"+sha, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	client := c.httpClient()
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("get blob %s: HTTP %d: %s", sha, response.StatusCode, strings.TrimSpace(string(payload)))
	}
	return writeVerified(response.Body, dest, sha, response.ContentLength)
}

// PostResult reports a completed (or failed) run and its uploaded artifacts.
func (c *Client) PostResult(ctx context.Context, jobID string, upload ResultUpload) (ResultManifest, error) {
	var manifest ResultManifest
	return manifest, c.do(ctx, http.MethodPost, "/v1/jobs/"+jobID+"/result", upload, &manifest)
}

// Result reads the coordinator's stored result for one job.
func (c *Client) Result(ctx context.Context, jobID string) (ResultManifest, error) {
	var manifest ResultManifest
	return manifest, c.do(ctx, http.MethodGet, "/v1/results/"+jobID, nil, &manifest)
}

// MarkResultCollected records that the operator has verified and copied the
// result artifacts into the coordinator root.
func (c *Client) MarkResultCollected(ctx context.Context, jobID string) (ResultManifest, error) {
	var manifest ResultManifest
	return manifest, c.do(ctx, http.MethodPost, "/v1/results/"+jobID+"/collected", nil, &manifest)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func writeVerified(reader io.Reader, dest, sha string, expectedBytes int64) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), ".transfer-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(temp, hash), reader)
	if err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if expectedBytes > 0 && written != expectedBytes {
		return fmt.Errorf("transfer is %d bytes, expected %d", written, expectedBytes)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != sha {
		return fmt.Errorf("transfer digest mismatch (got %s)", got)
	}
	return os.Rename(tempPath, dest)
}
