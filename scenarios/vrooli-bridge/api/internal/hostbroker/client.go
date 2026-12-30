// Package hostbroker is Bridge's unprivileged client for the setup-managed
// local privilege broker. It mirrors the versioned JSON contract instead of
// importing the root implementation across Go module boundaries.
package hostbroker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	platformgo "github.com/vrooli/platform-go"
)

const (
	protocolVersion = "v1"
	bridgePort      = 18767
	bridgeScenario  = "vrooli-bridge"

	// defaultCallTimeout bounds one broker exchange so a stalled helper cannot
	// hold a desktop admission request forever. Callers may shorten it with an
	// earlier context deadline.
	defaultCallTimeout = 30 * time.Second
	maxRequestBytes    = 16 << 10
	maxResponseBytes   = 64 << 10
)

type Request struct {
	Version   string  `json:"version"`
	RequestID string  `json:"request_id"`
	Action    string  `json:"action"`
	Subject   Subject `json:"subject"`
}
type Subject struct {
	Scenario    string `json:"scenario"`
	CandidateIP string `json:"candidate_ip"`
	Port        int    `json:"port"`
}
type Result struct {
	Version   string   `json:"version"`
	RequestID string   `json:"request_id,omitempty"`
	Action    string   `json:"action,omitempty"`
	Status    string   `json:"status"`
	Code      string   `json:"code,omitempty"`
	Changed   bool     `json:"changed,omitempty"`
	Evidence  Evidence `json:"evidence,omitempty"`
}
type Evidence struct {
	Available bool   `json:"available"`
	Active    bool   `json:"active"`
	RuleFound bool   `json:"rule_found"`
	Managed   bool   `json:"managed"`
	Detail    string `json:"detail,omitempty"`
}

type Client interface {
	Call(context.Context, Request) (Result, error)
}
type SocketClient struct {
	SocketPath string
	// Timeout bounds a single exchange. Zero uses defaultCallTimeout.
	Timeout time.Duration
}

func NewSocketClient() SocketClient { return SocketClient{SocketPath: socketPath()} }
func socketPath() string {
	if path := strings.TrimSpace(os.Getenv("VROOLI_PRIVILEGE_BROKER_SOCKET")); path != "" {
		return path
	}
	return platformgo.PrivilegeBrokerSocketPath()
}

func (c SocketClient) Call(ctx context.Context, request Request) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	path := c.SocketPath
	if path == "" {
		path = socketPath()
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	// WithTimeout keeps an earlier parent deadline rather than extending it.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	payload, err := json.Marshal(request)
	if err != nil {
		return Result{}, fmt.Errorf("encode broker request: %w", err)
	}
	if len(payload) > maxRequestBytes {
		return Result{}, fmt.Errorf("broker request exceeds %d bytes", maxRequestBytes)
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return Result{}, callError("broker unavailable", ctx, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	if _, err := conn.Write(append(payload, '\n')); err != nil {
		return Result{}, callError("write broker request", ctx, err)
	}

	// The broker closes after its one response. Reading limit+1 distinguishes a
	// complete response from a truncated or unbounded one.
	data, err := io.ReadAll(io.LimitReader(conn, maxResponseBytes+1))
	if err != nil {
		return Result{}, callError("read broker response", ctx, err)
	}
	if len(data) > maxResponseBytes {
		return Result{}, fmt.Errorf("broker response exceeds %d bytes", maxResponseBytes)
	}

	var result Result
	if err := json.Unmarshal(data, &result); err != nil {
		return Result{}, fmt.Errorf("decode broker response: %w", err)
	}
	if result.Version != protocolVersion {
		return Result{}, fmt.Errorf("broker protocol mismatch: got %q", result.Version)
	}
	if result.RequestID != request.RequestID || result.Action != request.Action {
		return Result{}, fmt.Errorf("broker response identity mismatch: got request_id=%q action=%q", result.RequestID, result.Action)
	}
	// A matching failed result is a genuine broker decision, including its
	// status and code, and is returned as a result rather than an error.
	return result, nil
}

// callError reports cancellation and timeouts as context errors, including
// when the socket deadline wins the race against the context timer.
func callError(operation string, ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", operation, ctxErr)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func AdmissionRequest(action, requestID, candidateIP string) Request {
	return Request{Version: protocolVersion, RequestID: requestID, Action: action, Subject: Subject{Scenario: bridgeScenario, CandidateIP: candidateIP, Port: bridgePort}}
}
