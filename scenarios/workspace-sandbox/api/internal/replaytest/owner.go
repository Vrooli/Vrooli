// Package replaytest owns bounded, resumable execution records for frozen
// bounty evaluators. It never accepts a host path or command from its caller.
package replaytest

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
	"workspace-sandbox/internal/replayseal"
)

const (
	MaxBundleFiles = 128
	MaxBundleBytes = 2 << 20
	MaxWaitSeconds = 30
	MaxRunSeconds  = 600
	MaxDetailBytes = 4096
)

var (
	ErrInvalidInput = errors.New("invalid replay test input")
	ErrNotFound     = errors.New("replay test operation not found")
	ErrConflict     = errors.New("replay test idempotency key is bound to different input")
)

type Outcome string

const (
	Running              Outcome = "RUNNING"
	Passed               Outcome = "PASSED"
	AssertionFailed      Outcome = "ASSERTION_FAILED"
	InfrastructureFailed Outcome = "INFRASTRUCTURE_FAILED"
	Interrupted          Outcome = "INTERRUPTED"
)

type File struct {
	RelativePath string `json:"relativePath"`
	Content      []byte `json:"-"`
	SHA256       string `json:"sha256"`
	Size         int    `json:"size"`
}

type Request struct {
	OperationIdempotencyKey string          `json:"operationIdempotencyKey"`
	CaseID                  string          `json:"caseId"`
	Role                    replayseal.Role `json:"role"`
	SealDigest              string          `json:"sealDigest"`
	EvaluatorBundleID       string          `json:"evaluatorBundleId"`
	EvaluatorBundleDigest   string          `json:"evaluatorBundleDigest"`
	Files                   []File          `json:"files"`
	EntryPoint              string          `json:"entryPoint"`
	TimeoutSeconds          uint32          `json:"timeoutSeconds"`
}

type Result struct {
	Outcome          Outcome `json:"outcome"`
	ResultDigest     string  `json:"resultDigest"`
	SealIntactBefore bool    `json:"sealIntactBefore"`
	SealIntactAfter  bool    `json:"sealIntactAfter"`
	Detail           string  `json:"detail"`
}

type Operation struct {
	ID               string    `json:"id"`
	RequestDigest    string    `json:"requestDigest"`
	Request          Request   `json:"request"`
	Outcome          Outcome   `json:"outcome"`
	ResultDigest     string    `json:"resultDigest,omitempty"`
	SealIntactBefore bool      `json:"sealIntactBefore"`
	SealIntactAfter  bool      `json:"sealIntactAfter"`
	Detail           string    `json:"detail,omitempty"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type Executor func(context.Context, string, Request) (Result, error)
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

func NewOwner(root string, exec Executor, verifiers ...SealVerifier) (*Owner, error) {
	if strings.TrimSpace(root) == "" || exec == nil {
		return nil, fmt.Errorf("%w: root and executor are required", ErrInvalidInput)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	var verifier SealVerifier
	if len(verifiers) > 0 {
		verifier = verifiers[0]
	}
	o := &Owner{root: root, exec: exec, verifySeal: verifier, byID: map[string]*Operation{}, byKey: map[string]string{}, done: map[string]chan struct{}{}}
	if err := o.load(); err != nil {
		return nil, err
	}
	return o, nil
}

func Validate(req Request) error {
	if !safeID(req.OperationIdempotencyKey) || !safeID(req.CaseID) || (req.Role != replayseal.RoleSource && req.Role != replayseal.RoleCandidate && req.Role != replayseal.RoleReference) || !sha256Hex(req.SealDigest) || !safeOpaqueID(req.EvaluatorBundleID) || !sha256Hex(req.EvaluatorBundleDigest) {
		return fmt.Errorf("%w: missing or malformed identity; only registered source, candidate, or reference seals may be evaluated", ErrInvalidInput)
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 120
	}
	if req.TimeoutSeconds > MaxRunSeconds {
		return fmt.Errorf("%w: timeout exceeds %d seconds", ErrInvalidInput, MaxRunSeconds)
	}
	if len(req.Files) == 0 || len(req.Files) > MaxBundleFiles {
		return fmt.Errorf("%w: evaluator must contain 1-%d files", ErrInvalidInput, MaxBundleFiles)
	}
	seen := make(map[string]bool, len(req.Files))
	records := make([]digestRecord, 0, len(req.Files))
	total := 0
	entryFound := false
	for i := range req.Files {
		file := &req.Files[i]
		if !safeRelative(file.RelativePath) || seen[file.RelativePath] {
			return fmt.Errorf("%w: evaluator paths must be unique clean relative paths", ErrInvalidInput)
		}
		seen[file.RelativePath] = true
		if len(file.Content) > MaxBundleBytes-total {
			return fmt.Errorf("%w: evaluator exceeds %d bytes", ErrInvalidInput, MaxBundleBytes)
		}
		if file.Size != 0 && file.Size != len(file.Content) {
			return fmt.Errorf("%w: evaluator file size mismatch for %s", ErrInvalidInput, file.RelativePath)
		}
		file.Size = len(file.Content)
		total += len(file.Content)
		h := sha256.Sum256(file.Content)
		digest := hex.EncodeToString(h[:])
		if !strings.EqualFold(file.SHA256, digest) {
			return fmt.Errorf("%w: evaluator file digest mismatch for %s", ErrInvalidInput, file.RelativePath)
		}
		records = append(records, digestRecord{RelativePath: file.RelativePath, SHA256: digest, Size: len(file.Content)})
		if file.RelativePath == req.EntryPoint {
			entryFound = true
		}
	}
	if !safeRelative(req.EntryPoint) || !entryFound {
		return fmt.Errorf("%w: entry point must name a supplied evaluator file", ErrInvalidInput)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].RelativePath < records[j].RelativePath })
	body, err := json.Marshal(records)
	if err != nil {
		return err
	}
	h := sha256.Sum256(body)
	if !strings.EqualFold(req.EvaluatorBundleDigest, hex.EncodeToString(h[:])) {
		return fmt.Errorf("%w: aggregate evaluator bundle digest mismatch", ErrInvalidInput)
	}
	return nil
}

func validateStoredRequest(req Request) error {
	if !safeID(req.OperationIdempotencyKey) || !safeID(req.CaseID) || (req.Role != replayseal.RoleSource && req.Role != replayseal.RoleCandidate && req.Role != replayseal.RoleReference) || !sha256Hex(req.SealDigest) || !safeOpaqueID(req.EvaluatorBundleID) || !sha256Hex(req.EvaluatorBundleDigest) {
		return ErrInvalidInput
	}
	if req.TimeoutSeconds == 0 || req.TimeoutSeconds > MaxRunSeconds || len(req.Files) == 0 || len(req.Files) > MaxBundleFiles {
		return ErrInvalidInput
	}
	seen := map[string]bool{}
	records := make([]digestRecord, 0, len(req.Files))
	total := 0
	entryFound := false
	for _, file := range req.Files {
		if !safeRelative(file.RelativePath) || seen[file.RelativePath] || !sha256Hex(file.SHA256) || file.Size < 0 || file.Size > MaxBundleBytes-total {
			return ErrInvalidInput
		}
		seen[file.RelativePath] = true
		total += file.Size
		records = append(records, digestRecord{RelativePath: file.RelativePath, SHA256: file.SHA256, Size: file.Size})
		if file.RelativePath == req.EntryPoint {
			entryFound = true
		}
	}
	if !safeRelative(req.EntryPoint) || !entryFound {
		return ErrInvalidInput
	}
	sort.Slice(records, func(i, j int) bool { return records[i].RelativePath < records[j].RelativePath })
	body, err := json.Marshal(records)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != req.EvaluatorBundleDigest {
		return ErrInvalidInput
	}
	return nil
}

type digestRecord struct {
	RelativePath string `json:"relativePath"`
	SHA256       string `json:"sha256"`
	Size         int    `json:"size"`
}

func (o *Owner) Start(ctx context.Context, req Request) (Operation, bool, error) {
	o.startMu.Lock()
	defer o.startMu.Unlock()
	req = cloneRequest(req)
	if err := Validate(req); err != nil {
		return Operation{}, false, err
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 120
	}
	sort.Slice(req.Files, func(i, j int) bool { return req.Files[i].RelativePath < req.Files[j].RelativePath })
	requestDigest, err := digestRequest(req)
	if err != nil {
		return Operation{}, false, err
	}
	o.mu.Lock()
	if id := o.byKey[req.OperationIdempotencyKey]; id != "" {
		old := o.byID[id]
		if old.RequestDigest != requestDigest {
			o.mu.Unlock()
			return Operation{}, false, ErrConflict
		}
		copy := clone(*old)
		o.mu.Unlock()
		return copy, true, nil
	}
	o.mu.Unlock()
	sealIntactBefore := false
	if o.verifySeal != nil {
		if err := o.verifySeal(ctx, req); err != nil {
			return Operation{}, false, fmt.Errorf("verify replay seal before run: %w", err)
		}
		sealIntactBefore = true
	}
	o.mu.Lock()
	id := uuid.NewString()
	op := &Operation{ID: id, RequestDigest: requestDigest, Request: req, Outcome: Running, SealIntactBefore: sealIntactBefore, UpdatedAt: time.Now().UTC()}
	o.byID[id] = op
	o.byKey[req.OperationIdempotencyKey] = id
	o.done[id] = make(chan struct{})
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

func (o *Owner) Wait(ctx context.Context, id, caseID, sealDigest string, wait time.Duration) (Operation, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Operation{}, ErrNotFound
	}
	if wait < 0 {
		wait = 0
	}
	if wait > MaxWaitSeconds*time.Second {
		wait = MaxWaitSeconds * time.Second
	}
	o.mu.Lock()
	op := o.byID[id]
	if op == nil || op.Request.CaseID != caseID || op.Request.SealDigest != sealDigest {
		o.mu.Unlock()
		return Operation{}, ErrNotFound
	}
	ch := o.done[id]
	current := clone(*op)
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
	case <-ch:
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	op = o.byID[id]
	if op == nil {
		return Operation{}, ErrNotFound
	}
	return clone(*op), nil
}

func (o *Owner) run(id string, req Request) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSeconds)*time.Second)
	defer cancel()
	result, err := o.exec(ctx, id, req)
	if err != nil {
		result.Outcome = InfrastructureFailed
		result.Detail = err.Error()
	}
	if result.Outcome != Passed && result.Outcome != AssertionFailed && result.Outcome != InfrastructureFailed && result.Outcome != Interrupted {
		result.Outcome = InfrastructureFailed
		result.Detail = "runner returned an invalid terminal state"
	}
	result.Detail = bounded(result.Detail, MaxDetailBytes)
	o.mu.Lock()
	defer o.mu.Unlock()
	op := o.byID[id]
	if op == nil || op.Outcome != Running {
		return
	}
	op.Outcome = result.Outcome
	op.ResultDigest = result.ResultDigest
	op.SealIntactBefore = result.SealIntactBefore
	op.SealIntactAfter = result.SealIntactAfter
	op.Detail = result.Detail
	op.UpdatedAt = time.Now().UTC()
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
	var ops []Operation
	if err := json.Unmarshal(body, &ops); err != nil {
		return fmt.Errorf("decode replay test operations: %w", err)
	}
	for i := range ops {
		op := ops[i]
		if op.ID == "" || op.Request.OperationIdempotencyKey == "" {
			return fmt.Errorf("invalid persisted replay operation")
		}
		if err := validateStoredRequest(op.Request); err != nil {
			return fmt.Errorf("persisted replay operation %s has invalid request: %w", op.ID, err)
		}
		requestDigest, err := digestRequest(op.Request)
		if err != nil || requestDigest != op.RequestDigest {
			return fmt.Errorf("persisted replay operation %s failed request integrity verification", op.ID)
		}
		if op.Outcome == Running {
			op.Outcome = Interrupted
			op.Detail = "workspace-sandbox restarted while evaluator execution was running"
			op.UpdatedAt = time.Now().UTC()
			if o.verifySeal != nil && o.verifySeal(context.Background(), op.Request) == nil {
				op.SealIntactAfter = true
			}
			interruptedHash := sha256.Sum256([]byte("interrupted\x00" + op.ID + "\x00" + op.RequestDigest))
			op.ResultDigest = hex.EncodeToString(interruptedHash[:])
		}
		c := op
		o.byID[op.ID] = &c
		o.byKey[op.Request.OperationIdempotencyKey] = op.ID
		o.done[op.ID] = make(chan struct{})
		close(o.done[op.ID])
	}
	return o.persistLocked()
}

func (o *Owner) persistLocked() error {
	ops := make([]Operation, 0, len(o.byID))
	for _, op := range o.byID {
		ops = append(ops, clone(*op))
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].ID < ops[j].ID })
	body, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	tmp := filepath.Join(o.root, "operations.json.tmp")
	if err = os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err = os.Rename(tmp, filepath.Join(o.root, "operations.json")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func clone(op Operation) Operation {
	b, _ := json.Marshal(op)
	var out Operation
	_ = json.Unmarshal(b, &out)
	return out
}

func cloneRequest(req Request) Request {
	cloned := req
	cloned.Files = make([]File, len(req.Files))
	for i, file := range req.Files {
		cloned.Files[i] = file
		cloned.Files[i].Content = append([]byte(nil), file.Content...)
	}
	return cloned
}

func digestRequest(req Request) (string, error) {
	req = cloneRequest(req)
	sort.Slice(req.Files, func(i, j int) bool { return req.Files[i].RelativePath < req.Files[j].RelativePath })
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:]), nil
}
func safeID(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	first := s[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9')) {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func safeOpaqueID(s string) bool {
	if len(s) < 1 || len(s) > 256 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-@:", r)) {
			return false
		}
	}
	return true
}
func safeRelative(s string) bool {
	if s == "" || strings.Contains(s, "\\") || strings.HasPrefix(s, "/") {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(s)))
	return clean == s && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}
func sha256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil && s == strings.ToLower(s)
}
func bounded(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
