package webconsole

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	nativeInvocationProtocolHeader = "X-Vrooli-Workspace-Invocation"
	maxNativeInvocationReply       = 16 << 10
)

// ErrNativeInvocationEnded is an authoritative absence or replacement from
// Web Console. Authentication, transport and protocol failures are uncertain.
var ErrNativeInvocationEnded = errors.New("web-console native invocation ended or was replaced")

type NativeInvocationBinding struct {
	SessionID  string `json:"session_id"`
	Owner      string `json:"owner_subject"`
	ThreadID   string `json:"thread_id"`
	Generation string `json:"generation"`
}

type NativeInvocation struct {
	NativeInvocationBinding
	TurnID  string
	Process *cliutil.ProcessBinding
}

type NativeInvocationReader interface {
	// An empty expected generation lets the initial read discover it. An idle
	// owner returns an empty TurnID and no process binding.
	ReadNativeInvocation(ctx context.Context, expected NativeInvocationBinding) (NativeInvocation, error)
}

type nativeInvocationReader struct {
	http *http.Client
}

func NewNativeInvocationReader(source *servicetoken.Tokens) NativeInvocationReader {
	client := NewServicePrincipalHTTPClient(source)
	// The service transport attaches its credential on every request. Keep it
	// on the resolved owner even if a redirect is returned.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &nativeInvocationReader{http: client}
}

func (c *nativeInvocationReader) ReadNativeInvocation(ctx context.Context, expected NativeInvocationBinding) (NativeInvocation, error) {
	id, err := uuid.Parse(expected.SessionID)
	if err != nil || id == uuid.Nil || id.String() != expected.SessionID ||
		strings.TrimSpace(expected.Owner) == "" || strings.TrimSpace(expected.ThreadID) == "" {
		return NativeInvocation{}, errors.New("web-console native invocation requires the session, owner and thread")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, err := resolveNativeInvocationBaseURL(ctx)
	if err != nil {
		return NativeInvocation{}, fmt.Errorf("resolve web-console native invocation owner: %w", err)
	}
	endpoint, err := url.Parse(base)
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return NativeInvocation{}, errors.New("invalid web-console native invocation base URL")
	}
	endpoint = endpoint.JoinPath("api/v1/internal/workspace/sessions", expected.SessionID, "invocation")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return NativeInvocation{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return NativeInvocation{}, fmt.Errorf("read web-console native invocation: %w", err)
	}
	defer resp.Body.Close()
	if resp.Header.Get(nativeInvocationProtocolHeader) != "1" {
		return NativeInvocation{}, fmt.Errorf("web-console native invocation contract unavailable (HTTP %d)", resp.StatusCode)
	}
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusConflict:
		return NativeInvocation{}, ErrNativeInvocationEnded
	case http.StatusOK:
		return decodeNativeInvocation(resp, expected)
	default:
		return NativeInvocation{}, fmt.Errorf("web-console native invocation unavailable (HTTP %d)", resp.StatusCode)
	}
}

func decodeNativeInvocation(resp *http.Response, expected NativeInvocationBinding) (NativeInvocation, error) {
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if contentType != "application/json" {
		return NativeInvocation{}, errors.New("web-console native invocation response is not JSON")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxNativeInvocationReply+1))
	if err != nil || len(body) > maxNativeInvocationReply {
		return NativeInvocation{}, errors.New("web-console native invocation response could not be read")
	}
	var wire struct {
		NativeInvocationBinding
		TurnID  json.RawMessage `json:"turn_id"`
		Process *struct {
			cliutil.ProcessBinding
			UID *int `json:"uid"`
		} `json:"process"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return NativeInvocation{}, errors.New("malformed web-console native invocation response")
	}
	if wire.SessionID != expected.SessionID || wire.Owner != expected.Owner ||
		strings.TrimSpace(wire.ThreadID) == "" || strings.TrimSpace(wire.Generation) == "" {
		return NativeInvocation{}, errors.New("web-console native invocation response owner mismatch")
	}
	var turnID string
	if len(wire.TurnID) != 0 {
		if wire.TurnID[0] != '"' || json.Unmarshal(wire.TurnID, &turnID) != nil || strings.TrimSpace(turnID) != turnID {
			return NativeInvocation{}, errors.New("web-console native invocation has an invalid turn ID")
		}
	}
	var process *cliutil.ProcessBinding
	if turnID == "" {
		if wire.Process != nil {
			return NativeInvocation{}, errors.New("idle web-console native invocation included a process")
		}
	} else {
		if wire.Process == nil || wire.Process.UID == nil {
			return NativeInvocation{}, errors.New("active web-console native invocation has incomplete proof")
		}
		binding := wire.Process.ProcessBinding
		binding.UID = *wire.Process.UID
		start, err := strconv.ParseUint(binding.Start, 10, 64)
		boot, bootErr := uuid.Parse(binding.Boot)
		if binding.PID <= 1 || binding.UID < 0 || err != nil || start == 0 || bootErr != nil || boot == uuid.Nil ||
			boot.String() != binding.Boot || strings.TrimSpace(binding.Cgroup) == "" {
			return NativeInvocation{}, errors.New("active web-console native invocation has an invalid process binding")
		}
		process = &binding
	}
	if expected.Generation != "" && wire.Generation != expected.Generation {
		return NativeInvocation{}, ErrNativeInvocationEnded
	}
	if wire.ThreadID != expected.ThreadID {
		return NativeInvocation{}, errors.New("web-console native invocation response thread mismatch")
	}
	return NativeInvocation{NativeInvocationBinding: wire.NativeInvocationBinding, TurnID: turnID, Process: process}, nil
}
