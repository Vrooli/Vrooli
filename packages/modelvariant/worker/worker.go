// Package worker implements the shared-root placement primitive for model
// transformation jobs. It is deliberately not a distributed consensus system:
// workers and assignments are small files under one data root, and the caller
// must provide a coherent shared filesystem and clocks.
package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// Schema is the worker record schema.
	Schema = "model-variant-worker/v1"
	// AssignmentSchema is the job placement schema.
	AssignmentSchema = "model-variant-worker-assignment/v1"
	// DefaultTTL is the default worker/assignment liveness window.
	DefaultTTL = 120 * time.Second
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// Worker is one registered execution host.
type Worker struct {
	Schema   string   `json:"schema"`
	ID       string   `json:"id"`
	Hostname string   `json:"hostname"`
	Platform string   `json:"platform"`
	Labels   []string `json:"labels,omitempty"`
	GPUCount int      `json:"gpu_count,omitempty"`
	// Runtime is the digest of the runtime bundle this worker materialized. A
	// worker with no runtime can still run artifact/tool-only jobs.
	Runtime string `json:"runtime,omitempty"`
	// Slots is the maximum number of active assignments the scheduler may place
	// on this worker. Zero means one: a GPU worker stays exclusive unless its
	// operator explicitly raises the slot count.
	Slots         int       `json:"slots,omitempty"`
	State         string    `json:"state"`
	TTLSeconds    int       `json:"ttl_seconds"`
	RegisteredAt  time.Time `json:"registered_at"`
	LastHeartbeat time.Time `json:"last_heartbeat"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// Assignment binds one job to one worker until it is claimed or expires.
type Assignment struct {
	Schema     string     `json:"schema"`
	JobID      string     `json:"job_id"`
	WorkerID   string     `json:"worker_id"`
	PlanSHA256 string     `json:"plan_sha256"`
	Role       string     `json:"role"`
	State      string     `json:"state"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ClaimedAt  *time.Time `json:"claimed_at,omitempty"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
	Note       string     `json:"note,omitempty"`
}

// Active reports whether the worker is live at the supplied time.
func (w Worker) Active(now time.Time) bool {
	return w.State == "ready" && now.UTC().Before(w.ExpiresAt)
}

// SlotsOrDefault treats an absent slot count as one. This keeps every existing
// worker record exclusive, so adding concurrency never changes GPU behavior by
// accident.
func (w Worker) SlotsOrDefault() int {
	if w.Slots <= 0 {
		return 1
	}
	return w.Slots
}

// Register writes or refreshes a worker record.
func Register(root string, worker Worker, now time.Time) (Worker, error) {
	if err := validateRoot(root); err != nil {
		return Worker{}, err
	}
	if !idPattern.MatchString(worker.ID) {
		return Worker{}, errors.New("worker id must be a lowercase identifier")
	}
	if strings.TrimSpace(worker.Platform) == "" {
		return Worker{}, errors.New("worker platform is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ttl := worker.TTLSeconds
	if ttl <= 0 {
		ttl = int(DefaultTTL / time.Second)
	}
	if ttl < 1 || ttl > 3600 {
		return Worker{}, errors.New("worker ttl_seconds must be in 1..3600")
	}
	worker.Schema = Schema
	worker.State = "ready"
	worker.TTLSeconds = ttl
	worker.RegisteredAt = now.UTC()
	worker.LastHeartbeat = now.UTC()
	worker.ExpiresAt = now.UTC().Add(time.Duration(ttl) * time.Second)
	worker.Labels = sortedUnique(worker.Labels)
	if worker.GPUCount < 0 {
		worker.GPUCount = 0
	}
	if err := writeJSON(workerPath(root, worker.ID), worker); err != nil {
		return Worker{}, err
	}
	return worker, nil
}

// Heartbeat refreshes one worker's expiry.
func Heartbeat(root, id string, ttl time.Duration, now time.Time) (Worker, error) {
	worker, err := loadWorker(root, id)
	if err != nil {
		return Worker{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if ttl <= 0 {
		ttl = time.Duration(worker.TTLSeconds) * time.Second
	}
	if ttl < time.Second || ttl > 3600*time.Second {
		return Worker{}, errors.New("heartbeat ttl must be in 1s..1h")
	}
	worker.State = "ready"
	worker.TTLSeconds = int(ttl / time.Second)
	worker.LastHeartbeat = now.UTC()
	worker.ExpiresAt = now.UTC().Add(ttl)
	if err := writeJSON(workerPath(root, id), worker); err != nil {
		return Worker{}, err
	}
	return worker, nil
}

// SetState changes a worker's advertised state (for example draining).
func SetState(root, id, state string, now time.Time) (Worker, error) {
	switch state {
	case "ready", "draining":
	default:
		return Worker{}, errors.New("worker state must be ready or draining")
	}
	worker, err := loadWorker(root, id)
	if err != nil {
		return Worker{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	worker.State = state
	worker.LastHeartbeat = now.UTC()
	if err := writeJSON(workerPath(root, id), worker); err != nil {
		return Worker{}, err
	}
	return worker, nil
}

// Get reads one worker and reports an expired copy when its lease has lapsed.
func Get(root, id string, now time.Time) (Worker, error) {
	worker, err := loadWorker(root, id)
	if err != nil {
		return Worker{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if now.UTC().After(worker.ExpiresAt) {
		worker.State = "expired"
	}
	return worker, nil
}

// List returns workers in stable id order. Prune removes expired records.
func List(root string, now time.Time, prune bool) ([]Worker, error) {
	entries, err := os.ReadDir(workersDir(root))
	if os.IsNotExist(err) {
		return []Worker{}, nil
	}
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	out := make([]Worker, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		worker, err := loadWorker(root, id)
		if err != nil {
			return nil, err
		}
		if now.UTC().After(worker.ExpiresAt) {
			if prune {
				_ = os.Remove(filepath.Join(workersDir(root), entry.Name()))
				continue
			}
			worker.State = "expired"
		}
		out = append(out, worker)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Dispatch assigns a job to a live worker. Reassigning an active assignment
// requires force.
func Dispatch(root string, assignment Assignment, ttl time.Duration, force bool, now time.Time) (Assignment, error) {
	if err := validateRoot(root); err != nil {
		return Assignment{}, err
	}
	if !idPattern.MatchString(assignment.JobID) || !idPattern.MatchString(assignment.WorkerID) {
		return Assignment{}, errors.New("job and worker ids must be lowercase identifiers")
	}
	if strings.TrimSpace(assignment.PlanSHA256) == "" || strings.TrimSpace(assignment.Role) == "" {
		return Assignment{}, errors.New("assignment needs plan sha256 and role")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if ttl < time.Second || ttl > 24*time.Hour {
		return Assignment{}, errors.New("assignment ttl must be in 1s..24h")
	}
	active, err := Get(root, assignment.WorkerID, now)
	if err != nil {
		return Assignment{}, err
	}
	if !active.Active(now) {
		return Assignment{}, fmt.Errorf("worker %s is %s, not ready", assignment.WorkerID, active.State)
	}
	existing, found, err := LoadAssignment(root, assignment.JobID)
	if err != nil {
		return Assignment{}, err
	}
	if found && (existing.State == "assigned" || existing.State == "claimed") && existing.WorkerID != assignment.WorkerID && !force {
		return Assignment{}, fmt.Errorf("job %s is already assigned to %s; pass --force to reassign", assignment.JobID, existing.WorkerID)
	}
	assignment.Schema = AssignmentSchema
	assignment.State = "assigned"
	assignment.CreatedAt = now.UTC()
	assignment.ExpiresAt = now.UTC().Add(ttl)
	assignment.ClaimedAt = nil
	assignment.ReleasedAt = nil
	if err := writeJSON(assignmentPath(root, assignment.JobID), assignment); err != nil {
		return Assignment{}, err
	}
	return assignment, nil
}

// LoadAssignment reads one job's assignment. A missing file is not an error.
func LoadAssignment(root, jobID string) (Assignment, bool, error) {
	if !idPattern.MatchString(jobID) {
		return Assignment{}, false, errors.New("job id must be a lowercase identifier")
	}
	body, err := os.ReadFile(assignmentPath(root, jobID))
	if os.IsNotExist(err) {
		return Assignment{}, false, nil
	}
	if err != nil {
		return Assignment{}, false, err
	}
	var assignment Assignment
	if err := json.Unmarshal(body, &assignment); err != nil {
		return Assignment{}, false, fmt.Errorf("decode assignment: %w", err)
	}
	if assignment.Schema != AssignmentSchema {
		return Assignment{}, false, errors.New("assignment schema is unsupported")
	}
	return assignment, true, nil
}

// ListAssignments returns every assignment in stable job order.
func ListAssignments(root string, now time.Time) ([]Assignment, error) {
	entries, err := os.ReadDir(assignmentsDir(root))
	if os.IsNotExist(err) {
		return []Assignment{}, nil
	}
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	out := make([]Assignment, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		assignment, found, err := LoadAssignment(root, strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if assignment.State != "released" && now.UTC().After(assignment.ExpiresAt) {
			assignment.State = "expired"
		}
		out = append(out, assignment)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out, nil
}

// Claim marks an assignment claimed by the expected worker. It is the gate a
// job runner uses before touching the plan.
func Claim(root, jobID, workerID string, now time.Time) (Assignment, error) {
	assignment, found, err := LoadAssignment(root, jobID)
	if err != nil {
		return Assignment{}, err
	}
	if !found {
		return Assignment{}, fmt.Errorf("job %s has no worker assignment", jobID)
	}
	if assignment.WorkerID != workerID {
		return Assignment{}, fmt.Errorf("job %s is assigned to %s, not %s", jobID, assignment.WorkerID, workerID)
	}
	if assignment.State == "released" {
		return Assignment{}, fmt.Errorf("job %s assignment was released", jobID)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if now.UTC().After(assignment.ExpiresAt) {
		assignment.State = "expired"
		_ = writeJSON(assignmentPath(root, jobID), assignment)
		return Assignment{}, fmt.Errorf("job %s assignment expired at %s", jobID, assignment.ExpiresAt.Format(time.RFC3339))
	}
	active, err := Get(root, workerID, now)
	if err != nil {
		return Assignment{}, err
	}
	if !active.Active(now) {
		return Assignment{}, fmt.Errorf("worker %s is %s, not ready", workerID, active.State)
	}
	assignment.State = "claimed"
	assignment.ClaimedAt = &now
	if err := writeJSON(assignmentPath(root, jobID), assignment); err != nil {
		return Assignment{}, err
	}
	return assignment, nil
}

// Release closes an assignment without claiming it.
func Release(root, jobID string, now time.Time) (Assignment, error) {
	assignment, found, err := LoadAssignment(root, jobID)
	if err != nil {
		return Assignment{}, err
	}
	if !found {
		return Assignment{}, fmt.Errorf("job %s has no worker assignment", jobID)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	assignment.State = "released"
	assignment.ReleasedAt = &now
	if err := writeJSON(assignmentPath(root, jobID), assignment); err != nil {
		return Assignment{}, err
	}
	return assignment, nil
}

func loadWorker(root, id string) (Worker, error) {
	if !idPattern.MatchString(id) {
		return Worker{}, errors.New("worker id must be a lowercase identifier")
	}
	body, err := os.ReadFile(workerPath(root, id))
	if os.IsNotExist(err) {
		return Worker{}, fmt.Errorf("worker %s not found", id)
	}
	if err != nil {
		return Worker{}, err
	}
	var worker Worker
	if err := json.Unmarshal(body, &worker); err != nil {
		return Worker{}, fmt.Errorf("decode worker: %w", err)
	}
	if worker.Schema != Schema {
		return Worker{}, errors.New("worker schema is unsupported")
	}
	if worker.ID != id {
		return Worker{}, errors.New("worker id does not match its file")
	}
	return worker, nil
}

func validateRoot(root string) error {
	if strings.TrimSpace(root) == "" || !filepath.IsAbs(root) {
		return errors.New("worker root must be an absolute path")
	}
	return nil
}

func workersDir(root string) string     { return filepath.Join(root, "workers") }
func assignmentsDir(root string) string { return filepath.Join(root, "assignments") }
func workerPath(root, id string) string { return filepath.Join(workersDir(root), id+".json") }
func assignmentPath(root, jobID string) string {
	return filepath.Join(assignmentsDir(root), jobID+".json")
}

func writeJSON(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".worker-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func sortedUnique(values []string) []string {
	set := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			set[value] = true
		}
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
