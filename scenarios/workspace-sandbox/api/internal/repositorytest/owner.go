// Package repositorytest owns network-denied objective repository-suite
// execution against immutable Workspace Sandbox source seals.
package repositorytest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	SuiteGoTestAll = "go-test-all-v1"
	SuiteGoTestAllDigest = "c86cb2d45e3d8bac40e85baa1e689f199939b663fdea1e3a2bec0f72bf995ad6"
	MaxRunSeconds  = 600
)

var (
	ErrInvalidInput = errors.New("invalid repository test input")
	ErrNotFound     = errors.New("repository test operation not found")
	ErrConflict     = errors.New("repository test idempotency key is bound to different input")
)

type Outcome string

const (
	Running              Outcome = "RUNNING"
	Passed               Outcome = "PASSED"
	Failed               Outcome = "FAILED"
	InfrastructureFailed Outcome = "INFRASTRUCTURE_FAILED"
	Interrupted          Outcome = "INTERRUPTED"
)

// Descriptor is deliberately a closed allowlist. Requests select a name and
// digest; they cannot submit executables, shell text, or arguments.
type Descriptor struct {
	ID      string   `json:"id"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []string `json:"env"`
}

func PinnedSuite() Descriptor {
	return Descriptor{ID: SuiteGoTestAll, Command: "go", Args: []string{"test", "-json", "./..."}, Env: []string{"GOFLAGS=-mod=readonly", "GOCACHE=/workspace/.vrooli-test-cache", "GOPROXY=off", "GOSUMDB=off", "GOTMPDIR=/workspace/.vrooli-test-tmp", "GOTOOLCHAIN=local", "GOWORK=off"}}
}

func SuiteDigest() string {
	body, _ := json.Marshal(PinnedSuite())
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

type Request struct {
	OperationIdempotencyKey string `json:"operationIdempotencyKey"`
	CaseID                  string `json:"caseId"`
	SealDigest              string `json:"sealDigest"`
	BaseTreeDigest          string `json:"baseTreeDigest"`
	SuiteID                 string `json:"suiteId"`
	SuiteDigest             string `json:"suiteDigest"`
	TimeoutSeconds          uint32 `json:"timeoutSeconds"`
}

type Result struct {
	Outcome            Outcome `json:"outcome"`
	ResultDigest       string  `json:"resultDigest"`
	SourceIntactBefore bool    `json:"sourceIntactBefore"`
	SourceIntactAfter  bool    `json:"sourceIntactAfter"`
	CleanupComplete    bool    `json:"cleanupComplete"`
	CleanupDigest      string  `json:"cleanupDigest"`
	Detail             string  `json:"detail"`
}

type Operation struct {
	ID            string    `json:"id"`
	RequestDigest string    `json:"requestDigest"`
	Request       Request   `json:"request"`
	Outcome       Outcome   `json:"outcome"`
	Result        Result    `json:"result"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type Executor func(context.Context, string, Request, Descriptor) (Result, error)
type SealVerifier func(context.Context, Request) error

type Owner struct {
	root       string
	exec       Executor
	verifySeal SealVerifier
	startMu    sync.Mutex
	mu         sync.Mutex
	byID       map[string]*Operation
	byKey      map[string]string
	done       map[string]chan struct{}
}

func NewOwner(root string, exec Executor, verify SealVerifier) (*Owner, error) {
	if strings.TrimSpace(root) == "" || exec == nil || verify == nil {
		return nil, fmt.Errorf("%w: root, executor, and seal verifier are required", ErrInvalidInput)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	o := &Owner{root: root, exec: exec, verifySeal: verify, byID: map[string]*Operation{}, byKey: map[string]string{}, done: map[string]chan struct{}{}}
	if err := o.load(); err != nil {
		return nil, err
	}
	return o, nil
}

func Validate(req Request) error {
	if !safeID(req.OperationIdempotencyKey) || !safeID(req.CaseID) || !strings.HasPrefix(req.CaseID, "lm22-") || len(req.CaseID) == len("lm22-") || !sha256Hex(req.SealDigest) || req.BaseTreeDigest != req.SealDigest || req.SuiteID != SuiteGoTestAll || req.SuiteDigest != SuiteDigest() {
		return fmt.Errorf("%w: source seal, tree identity, or allowlisted suite pin is invalid", ErrInvalidInput)
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 120
	}
	if req.TimeoutSeconds > MaxRunSeconds {
		return fmt.Errorf("%w: timeout exceeds %d seconds", ErrInvalidInput, MaxRunSeconds)
	}
	return nil
}

func (o *Owner) Start(ctx context.Context, req Request) (Operation, bool, error) {
	o.startMu.Lock()
	defer o.startMu.Unlock()
	if err := Validate(req); err != nil {
		return Operation{}, false, err
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 120
	}
	if err := o.verifySeal(ctx, req); err != nil {
		return Operation{}, false, fmt.Errorf("verify source seal before run: %w", err)
	}
	digest, err := requestDigest(req)
	if err != nil {
		return Operation{}, false, err
	}
	o.mu.Lock()
	if id := o.byKey[req.OperationIdempotencyKey]; id != "" {
		prior := clone(*o.byID[id])
		o.mu.Unlock()
		if prior.RequestDigest != digest {
			return Operation{}, false, ErrConflict
		}
		return prior, true, nil
	}
	id := uuid.NewString()
	op := &Operation{ID: id, RequestDigest: digest, Request: req, Outcome: Running, UpdatedAt: time.Now().UTC()}
	o.byID[id], o.byKey[req.OperationIdempotencyKey], o.done[id] = op, id, make(chan struct{})
	if err := o.persistLocked(); err != nil {
		delete(o.byID, id)
		delete(o.byKey, req.OperationIdempotencyKey)
		delete(o.done, id)
		o.mu.Unlock()
		return Operation{}, false, err
	}
	started := clone(*op)
	o.mu.Unlock()
	go o.run(id, req)
	return started, false, nil
}

func (o *Owner) Wait(ctx context.Context, id, caseID, treeDigest, suiteDigest string, wait time.Duration) (Operation, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Operation{}, ErrNotFound
	}
	if wait < 0 {
		wait = 0
	}
	if wait > 30*time.Second {
		wait = 30 * time.Second
	}
	o.mu.Lock()
	op := o.byID[id]
	if op == nil || op.Request.CaseID != caseID || op.Request.BaseTreeDigest != treeDigest || op.Request.SuiteDigest != suiteDigest {
		o.mu.Unlock()
		return Operation{}, ErrNotFound
	}
	current, done := clone(*op), o.done[id]
	o.mu.Unlock()
	if current.Outcome != Running || wait == 0 {
		return current, nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return Operation{}, ctx.Err()
	case <-timer.C:
	case <-done:
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	op = o.byID[id]
	if op == nil {
		return Operation{}, ErrNotFound
	}
	return clone(*op), nil
}

// MarkInterruptedCleanupComplete binds the owner-confirmed removal of an
// operation's stale sandbox to the retained interrupted result.
func (o *Owner) MarkInterruptedCleanupComplete(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	op := o.byID[id]
	if op == nil {
		return ErrNotFound
	}
	if op.Outcome != Interrupted {
		return fmt.Errorf("operation %s is not interrupted", id)
	}
	op.Result.CleanupComplete = true
	op.Result.CleanupDigest = digest("stale-sandbox-deleted\x00" + id + "\x00" + op.Request.BaseTreeDigest + "\x00" + op.Request.SuiteDigest)
	op.UpdatedAt = time.Now().UTC()
	return o.persistLocked()
}

func (o *Owner) InterruptedOperationIDs() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	ids := make([]string, 0)
	for id, op := range o.byID {
		if op.Outcome == Interrupted && !op.Result.CleanupComplete {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (o *Owner) run(id string, req Request) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	result, err := o.exec(ctx, id, req, PinnedSuite())
	if err != nil {
		result.Outcome = InfrastructureFailed
		result.Detail = err.Error()
	}
	if result.Outcome != Passed && result.Outcome != Failed && result.Outcome != InfrastructureFailed && result.Outcome != Interrupted {
		result.Outcome = InfrastructureFailed
		result.Detail = "runner returned an invalid terminal state"
	}
	result.Detail = bounded(result.Detail, 4096)
	o.mu.Lock()
	defer o.mu.Unlock()
	op := o.byID[id]
	if op == nil || op.Outcome != Running {
		return
	}
	op.Outcome, op.Result, op.UpdatedAt = result.Outcome, result, time.Now().UTC()
	_ = o.persistLocked()
	close(o.done[id])
}

func (o *Owner) load() error {
	body, err := os.ReadFile(filepath.Join(o.root, "operations.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var operations []Operation
	if err := json.Unmarshal(body, &operations); err != nil {
		return err
	}
	for _, op := range operations {
		if op.ID == "" || Validate(op.Request) != nil {
			return errors.New("persisted repository test operation is invalid")
		}
		digest, err := requestDigest(op.Request)
		if err != nil || digest != op.RequestDigest {
			return errors.New("persisted repository test request digest is invalid")
		}
		if op.Outcome == Running {
			op.Outcome = Interrupted
			op.Result = Result{Outcome: Interrupted, Detail: "workspace-sandbox restarted while objective suite was running; cleanup requires reconciliation"}
			op.UpdatedAt = time.Now().UTC()
		}
		copy := clone(op)
		o.byID[op.ID], o.byKey[op.Request.OperationIdempotencyKey], o.done[op.ID] = &copy, op.ID, make(chan struct{})
		close(o.done[op.ID])
	}
	return o.persistLocked()
}

func (o *Owner) persistLocked() error {
	operations := make([]Operation, 0, len(o.byID))
	for _, op := range o.byID {
		operations = append(operations, clone(*op))
	}
	sort.Slice(operations, func(i, j int) bool { return operations[i].ID < operations[j].ID })
	body, err := json.Marshal(operations)
	if err != nil {
		return err
	}
	tmp := filepath.Join(o.root, "operations.json.tmp")
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(o.root, "operations.json")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func requestDigest(req Request) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func clone(op Operation) Operation {
	body, _ := json.Marshal(op)
	var out Operation
	_ = json.Unmarshal(body, &out)
	return out
}
func safeID(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func sha256Hex(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
func bounded(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	return value[:maximum] + "…"
}
