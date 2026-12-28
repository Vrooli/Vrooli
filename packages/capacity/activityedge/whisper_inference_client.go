package activityedge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/vrooli/cli-core/cliutil"
)

const WhisperOwnerDirectoryEnv = "WHISPER_OWNER_DIR"

var ErrWhisperInferenceIdentity = errors.New("managed Whisper inference identity could not be verified")

// WhisperInferenceIdentity describes the worker and selected launch artifact
// that served one verified inference.
type WhisperInferenceIdentity struct {
	Generation            string
	SelectedModelArtifact string
	SelectedModelSHA256   string
	RuntimeSHA256         string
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
	c.mu.Lock()
	defer c.mu.Unlock()
	owner, present, err := readWhisperInferenceOwner(filepath.Join(c.dir, WhisperInferenceOwnerFile))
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

func exactHeader(h http.Header, field, value string) bool {
	values := h.Values(field)
	return len(values) == 1 && values[0] == value
}

// Do sends one ASR request and returns a verified selection only on the
// owner-private transport. Legacy HTTP headers never establish an identity.
func (c *WhisperInferenceClient) Do(request *http.Request, fallback interface {
	Do(*http.Request) (*http.Response, error)
}) (*http.Response, *WhisperInferenceIdentity, error) {
	if c == nil {
		response, err := fallback.Do(request)
		return response, nil, err
	}
	owner, err := c.readOwner()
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
	return response, &WhisperInferenceIdentity{
		Generation: owner.Generation, SelectedModelArtifact: owner.ModelArtifact,
		SelectedModelSHA256: owner.ModelSHA256, RuntimeSHA256: owner.RuntimeSHA256,
	}, nil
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
