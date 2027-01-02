package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// AgentSessionBatchHookHeader carries the single-batch bearer token on a
	// remote batch step-boundary callback from a trusted node.
	AgentSessionBatchHookHeader = "X-Device-Control-Batch-Hook"

	stepHookTimeout    = 10 * time.Second
	stepHookBodyLimit  = 64 * 1024
	stepHookMessageMax = 2000
)

var (
	// ErrAgentSessionBatchHook means no active batch hook matches the presented
	// session and token; the callback fails closed without revealing which part
	// was wrong.
	ErrAgentSessionBatchHook = errors.New("agent session batch hook is not active")
	stepHookTokenPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{8,256}$`)
)

// StepHookBinding is the node-side contract for one remote batch's step
// boundary callback. The URL and token are control-plane issued and are never
// stored with flows or evidence.
type StepHookBinding struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// RemoteBatchStepRequest is one step-boundary admission call from a trusted
// node that is executing a remote session batch.
type RemoteBatchStepRequest struct {
	StepID string `json:"step_id"`
	Kind   string `json:"kind"`
}

// RemoteBatchStepDecision tells the node whether to execute the step. A halt
// carries the chapter disposition and message the session recorded.
type RemoteBatchStepDecision struct {
	Halt        bool   `json:"halt"`
	Disposition string `json:"disposition,omitempty"`
	Message     string `json:"message,omitempty"`
}

type remoteStepHookTarget struct {
	URL   string
	Token string
}

// agentSessionBatchHook holds the active remote batch admission callback and
// the mutex that gives the callback goroutine and the batch owner a common
// happens-before boundary.
type agentSessionBatchHook struct {
	token  string
	mu     sync.Mutex
	before func(Step) error
}

func newAgentSessionBatchHook(token string, before func(Step) error) *agentSessionBatchHook {
	return &agentSessionBatchHook{token: token, before: before}
}

// SetRemoteStepHookBaseURL installs the externally reachable control-plane base
// URL a trusted node can call back for remote session batch boundaries. Nil
// keeps remote batches on bounded per-action dispatch.
func (s *Service) SetRemoteStepHookBaseURL(resolver func(context.Context) (string, error)) {
	s.mu.Lock()
	s.remoteStepHookBaseURL = resolver
	s.mu.Unlock()
}

func (s *Service) remoteStepHookTargetFor(ctx context.Context, sessionID string) (*remoteStepHookTarget, bool) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, false
	}
	s.mu.Lock()
	resolver := s.remoteStepHookBaseURL
	s.mu.Unlock()
	if resolver == nil {
		return nil, false
	}
	base, err := resolver(ctx)
	if err != nil {
		return nil, false
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, false
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || len(base) > 2048 || strings.ContainsAny(base, "\r\n") {
		return nil, false
	}
	token, err := newAgentSessionBatchHookToken()
	if err != nil {
		return nil, false
	}
	return &remoteStepHookTarget{
		URL:   base + "/api/v1/agent-sessions/" + url.PathEscape(sessionID) + "/batch-hooks",
		Token: token,
	}, true
}

func newAgentSessionBatchHookToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate batch hook token: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// AgentSessionBatchStep admits or halts one remote batch step boundary. It is
// called only by the token-authenticated hook endpoint. An inactive or wrong
// token fails closed before touching session state.
func (s *Service) AgentSessionBatchStep(_ context.Context, sessionID, token string, request RemoteBatchStepRequest) (RemoteBatchStepDecision, error) {
	request.StepID = strings.TrimSpace(request.StepID)
	request.Kind = strings.TrimSpace(request.Kind)
	if request.StepID == "" || len(request.StepID) > 128 || request.Kind == "" || len(request.Kind) > 128 {
		return RemoteBatchStepDecision{}, fmt.Errorf("step hook request requires bounded step_id and kind")
	}
	record, err := s.agentSession("", strings.TrimSpace(sessionID))
	if err != nil {
		return RemoteBatchStepDecision{}, ErrAgentSessionBatchHook
	}
	record.mu.Lock()
	hook := record.batchHook
	record.mu.Unlock()
	if hook == nil || subtle.ConstantTimeCompare([]byte(hook.token), []byte(strings.TrimSpace(token))) != 1 {
		return RemoteBatchStepDecision{}, ErrAgentSessionBatchHook
	}
	hook.mu.Lock()
	err = hook.before(Step{ID: request.StepID, Kind: request.Kind})
	hook.mu.Unlock()
	if err == nil {
		return RemoteBatchStepDecision{Halt: false}, nil
	}
	var halt *flowStepHalt
	if errors.As(err, &halt) {
		disposition := strings.TrimSpace(halt.Disposition)
		if disposition == "" {
			disposition = "not_executed"
		}
		message := strings.TrimSpace(halt.Message)
		if message == "" {
			message = "halted at the session step boundary"
		}
		return RemoteBatchStepDecision{Halt: true, Disposition: disposition, Message: message}, nil
	}
	return RemoteBatchStepDecision{Halt: true, Disposition: "not_executed", Message: err.Error()}, nil
}

// runWithStepHook executes a flow on this node with one hook callback before
// every step. It is the node-side half of remote session batching; the control
// plane still owns lease, session and steering state.
func (s *Service) runWithStepHook(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, confirmed bool, hook *StepHookBinding) (RunResult, error) {
	if err := validateStepHookBinding(hook); err != nil {
		return RunResult{}, err
	}
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return RunResult{}, err
	}
	if s.remoteOperationTarget(resolved) {
		return RunResult{}, fmt.Errorf("a step hook requires a device hosted on this node")
	}
	return s.runWithOptions(ctx, flow, resolved, actor, leaseToken, flowOptions{
		confirmed: confirmed,
		beforeStep: func(step Step) error {
			return callStepHook(ctx, hook, step)
		},
	})
}

func validateStepHookBinding(hook *StepHookBinding) error {
	if hook == nil {
		return fmt.Errorf("a step hook binding is required")
	}
	rawURL := strings.TrimSpace(hook.URL)
	token := strings.TrimSpace(hook.Token)
	if rawURL == "" || len(rawURL) > 2048 || strings.ContainsAny(rawURL, "\r\n") {
		return fmt.Errorf("step hook url must be a bounded HTTP(S) URL")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("step hook url must be a bounded HTTP(S) URL without credentials, query or fragment")
	}
	if !stepHookTokenPattern.MatchString(token) {
		return fmt.Errorf("step hook token must be 8-256 URL-safe characters")
	}
	return nil
}

func callStepHook(ctx context.Context, hook *StepHookBinding, step Step) error {
	payload, err := json.Marshal(RemoteBatchStepRequest{StepID: step.ID, Kind: step.Kind})
	if err != nil {
		return fmt.Errorf("encode step hook request: %w", err)
	}
	requestCtx, cancel := context.WithTimeout(ctx, stepHookTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, strings.TrimSpace(hook.URL), bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build step hook request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(AgentSessionBatchHookHeader, strings.TrimSpace(hook.Token))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("step hook unavailable before %s: %w", step.ID, err)
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, stepHookBodyLimit+1))
	if readErr != nil {
		return fmt.Errorf("read step hook decision: %w", readErr)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("step hook refused %s: status %d", step.ID, response.StatusCode)
	}
	if len(body) > stepHookBodyLimit {
		return fmt.Errorf("step hook decision for %s exceeds its bound", step.ID)
	}
	var decision RemoteBatchStepDecision
	if err := json.Unmarshal(body, &decision); err != nil {
		return fmt.Errorf("decode step hook decision for %s: %w", step.ID, err)
	}
	if !decision.Halt {
		return nil
	}
	disposition := strings.TrimSpace(decision.Disposition)
	if disposition == "" {
		disposition = "not_executed"
	}
	if disposition != "not_executed" && disposition != "failed" {
		return fmt.Errorf("step hook returned unsupported halt disposition %q", disposition)
	}
	message := strings.TrimSpace(decision.Message)
	if len(message) > stepHookMessageMax {
		message = message[:stepHookMessageMax]
	}
	if message == "" {
		message = "halted by the session step hook"
	}
	return &flowStepHalt{Disposition: disposition, Message: message}
}
