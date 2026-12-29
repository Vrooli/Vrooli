package activityedge

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

const WhisperOwnerDirectoryEnv = "WHISPER_OWNER_DIR"

var ErrWhisperInferenceIdentity = errors.New("managed Whisper inference identity could not be verified")

// These errors are only emitted before the private transport is invoked.
// Missing owner metadata can return. A different or invalid owner cannot
// authorize this turn. Neither condition permits the legacy HTTP route.
var (
	ErrWhisperOwnerAbsent    = fmt.Errorf("%w: owner absent before dispatch", ErrWhisperInferenceIdentity)
	ErrWhisperLaunchMismatch = fmt.Errorf("%w: launch mismatch before dispatch", ErrWhisperInferenceIdentity)
)

type whisperLaunchKey struct{}

// WithWhisperLaunch binds all ASR operations in a turn to its admitted launch.
func WithWhisperLaunch(ctx context.Context, launch WhisperInferenceIdentity) context.Context {
	return context.WithValue(ctx, whisperLaunchKey{}, launch)
}

// The managed edge asks clients to wait on temporary admission, drain and
// connection failures. This is never evidence that speech can be replayed.
var ErrWhisperRetryLater = errors.New("managed Whisper is temporarily unavailable, retry shortly")

// WhisperInferenceIdentity describes the worker and selected launch artifact
// that served one verified inference.
type WhisperInferenceIdentity struct {
	OwnerPID              int    `json:"-"`
	Sequence              uint64 `json:",omitempty"` // Zero means phase not established.
	Generation            string
	SelectedModelArtifact string
	SelectedModelSHA256   string
	RuntimeSHA256         string
}

func (i WhisperInferenceIdentity) SameLaunch(other WhisperInferenceIdentity) bool {
	i.Sequence, other.Sequence = 0, 0
	return i == other
}

// Identity is the part of a launch record that must match every inference
// in a turn. OwnerPID joins it to the control plane's placement observation.
func (o WhisperInferenceOwner) Identity() WhisperInferenceIdentity {
	return WhisperInferenceIdentity{
		OwnerPID: o.Owner.PID, Generation: o.Generation, SelectedModelArtifact: o.ModelArtifact,
		SelectedModelSHA256: o.ModelSHA256, RuntimeSHA256: o.RuntimeSHA256,
	}
}

// WhisperInferenceClient uses the private route declared by the local
// resource owner. A caller with an alternate endpoint must leave it unset.
type WhisperInferenceClient struct {
	dir string

	mu       sync.Mutex
	enrolled bool
}

func NewWhisperInferenceClient(dir string) *WhisperInferenceClient {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return nil
	}
	return &WhisperInferenceClient{dir: dir}
}

func (c *WhisperInferenceClient) readOwner() (WhisperInferenceOwner, error) {
	return c.ownerFor(nil)
}

func (c *WhisperInferenceClient) ownerFor(launch *WhisperInferenceIdentity) (WhisperInferenceOwner, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	owner, present, err := readWhisperInferenceOwner(filepath.Join(c.dir, WhisperInferenceOwnerFile))
	if launch != nil {
		if err == nil && !present {
			return WhisperInferenceOwner{}, ErrWhisperOwnerAbsent
		}
		if err != nil || owner.Pending || owner.Generation == "" || owner.Edge.PID <= 1 || !launch.SameLaunch(owner.Identity()) {
			return WhisperInferenceOwner{}, ErrWhisperLaunchMismatch
		}
	}
	if err != nil || (!present && c.enrolled) || owner.Pending {
		return WhisperInferenceOwner{}, ErrWhisperInferenceIdentity
	}
	// Explicit unpinned launches and records from before the private ASR
	// route retain the legacy HTTP contract. An enrolled route cannot go
	// back to a pre-binding record.
	if owner.Generation != "" && owner.Edge.PID <= 1 {
		if c.enrolled {
			return WhisperInferenceOwner{}, ErrWhisperInferenceIdentity
		}
		return WhisperInferenceOwner{}, nil
	}
	if owner.Generation != "" && owner.ModelArtifact == "" {
		return WhisperInferenceOwner{}, ErrWhisperInferenceIdentity
	}
	c.enrolled = c.enrolled || owner.Edge.PID > 1
	return owner, nil
}

// Wait at most 150 ms for a missing record, before touching the request
// body or opening any socket. A pending or changed generation fails at once.
func (c *WhisperInferenceClient) dispatchOwner(ctx context.Context, launch WhisperInferenceIdentity) (WhisperInferenceOwner, error) {
	if c == nil {
		return WhisperInferenceOwner{}, ErrWhisperLaunchMismatch
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return WhisperInferenceOwner{}, err
		}
		owner, err := c.ownerFor(&launch)
		if err != ErrWhisperOwnerAbsent || attempt == 3 {
			return owner, err
		}
		select {
		case <-ctx.Done():
			return WhisperInferenceOwner{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func exactHeader(h http.Header, field, value string) bool {
	values := h.Values(field)
	return len(values) == 1 && values[0] == value
}

// Do sends one ASR request and returns a verified selection only on the
// owner-private transport. Legacy HTTP headers never establish an identity.
func (c *WhisperInferenceClient) Do(request *http.Request, fallback interface {
	Do(*http.Request) (*http.Response, error)
}) (*http.Response, *WhisperInferenceIdentity, error) {
	launch, pinned := request.Context().Value(whisperLaunchKey{}).(WhisperInferenceIdentity)
	var owner WhisperInferenceOwner
	var err error
	switch {
	case pinned:
		owner, err = c.dispatchOwner(request.Context(), launch)
	case c == nil:
		response, err := fallback.Do(request)
		return response, nil, err
	default:
		owner, err = c.readOwner()
	}
	if err != nil {
		return nil, nil, err
	}
	if owner.Generation == "" {
		response, err := fallback.Do(request)
		if err != nil {
			return response, nil, err
		}
		current, err := c.readOwner()
		if err != nil || current != owner {
			_ = response.Body.Close()
			return nil, nil, ErrWhisperInferenceIdentity
		}
		return response, nil, nil
	}
	if request.Method != http.MethodPost || request.URL.Path != "/asr" {
		return nil, nil, ErrWhisperInferenceIdentity
	}

	edge, err := cliutil.ObserveProcessBinding(owner.Edge.PID)
	if err != nil || edge != owner.Edge {
		return nil, nil, ErrWhisperInferenceIdentity
	}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(c.dir, "activity-edge.control.sock"))
			if err != nil {
				return nil, err
			}
			if err := authorizeUnixPeer(conn, owner.Edge.PID, owner.Edge.UID); err != nil {
				_ = conn.Close()
				return nil, ErrWhisperInferenceIdentity
			}
			return conn, nil
		},
	}
	req := request.Clone(request.Context())
	req.URL.Scheme = "http"
	req.URL.Host = "activity-edge"
	req.Host = ""
	// The edge may still be accepting audio while its worker is replaced.
	// Fence the selected owner again immediately before private forwarding.
	if pinned {
		req.Header.Set(WhisperExpectedOwnerHeader, owner.dispatchToken())
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if fallback, ok := fallback.(*http.Client); ok {
		client.Timeout = fallback.Timeout
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	if response.StatusCode == http.StatusServiceUnavailable {
		_ = response.Body.Close()
		if exactHeader(response.Header, "Retry-After", residentRetryHeader) {
			if current, err := c.readOwner(); err == nil && current == owner {
				return nil, nil, ErrWhisperRetryLater
			}
		}
		return nil, nil, ErrWhisperInferenceIdentity
	}
	if response.StatusCode != http.StatusOK {
		return response, nil, nil
	}
	current, err := c.readOwner()
	if err != nil || current != owner ||
		!exactHeader(response.Header, WhisperGenerationHeader, owner.Generation) ||
		!exactHeader(response.Header, WhisperModelDigestHeader, owner.ModelSHA256) ||
		!exactHeader(response.Header, WhisperRuntimeDigestHeader, owner.RuntimeSHA256) {
		_ = response.Body.Close()
		return nil, nil, ErrWhisperInferenceIdentity
	}
	identity := owner.Identity()
	if values := response.Header.Values(WhisperSequenceHeader); len(values) == 1 {
		if n, err := strconv.ParseUint(values[0], 10, 64); err == nil {
			identity.Sequence = n
		}
	}
	return response, &identity, nil
}

// LiveOwner identifies a managed worker for reusing a previous readiness
// check. The listener alone proves neither recognition nor model quality.
func (c *WhisperInferenceClient) LiveOwner() (WhisperInferenceOwner, bool) {
	if c == nil {
		return WhisperInferenceOwner{}, false
	}
	owner, err := c.readOwner()
	if err != nil || owner.Generation == "" {
		return WhisperInferenceOwner{}, false
	}
	edge, err := cliutil.ObserveProcessBinding(owner.Edge.PID)
	if err != nil || edge != owner.Edge || owner.VerifyListener() != nil {
		return WhisperInferenceOwner{}, false
	}
	return owner, true
}
