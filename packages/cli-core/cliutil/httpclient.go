package cliutil

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

var installIdentityForwardingTransport sync.Once

// APIError represents a structured error from the API with rich recovery information.
type APIError struct {
	StatusCode   int
	Message      string
	Code         string
	Category     string
	Details      map[string]interface{}
	Recovery     string
	RecoveryHint string
	AutoFix      *AutoFixInfo
	ManualSteps  []string
	// RequestAuthority is the exact command a refused agent runs to ask the
	// operator for the grant that was missing (`request_authority` in the body).
	RequestAuthority string
	RawResponse      []byte
}

// AutoFixInfo describes an automatic fix command if available.
type AutoFixInfo struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	Safe        bool   `json:"safe"`
}

// Error implements the error interface.
func (e *APIError) Error() string {
	text := fmt.Sprintf("api error (%d): %s", e.StatusCode, e.Message)
	// A refusal's request command must reach the terminal even when a server put
	// it only in `request_authority` and not in the message.
	if e.RequestAuthority != "" && !strings.Contains(e.Message, e.RequestAuthority) {
		text += "; to request approval run: " + e.RequestAuthority
	}
	return text
}

// IsStructured returns true if the error has rich recovery information.
func (e *APIError) IsStructured() bool {
	return e.Code != "" || e.RecoveryHint != "" || e.AutoFix != nil || len(e.ManualSteps) > 0 || e.RequestAuthority != ""
}

// FormatConcise returns a human-readable error with recovery information.
func (e *APIError) FormatConcise() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Error: %s\n", e.Message))
	if e.Code != "" {
		b.WriteString(fmt.Sprintf("Code: %s\n", e.Code))
	}
	if e.RecoveryHint != "" {
		b.WriteString(fmt.Sprintf("\nRecovery: %s\n", e.RecoveryHint))
	}
	if e.RequestAuthority != "" {
		b.WriteString(fmt.Sprintf("\nTo request approval from the operator, run:\n  %s\n", e.RequestAuthority))
	}
	if e.AutoFix != nil && e.AutoFix.Command != "" {
		safe := ""
		if e.AutoFix.Safe {
			safe = " (safe)"
		}
		b.WriteString(fmt.Sprintf("\nAuto-fix%s:\n  %s\n", safe, e.AutoFix.Command))
	}
	if len(e.ManualSteps) > 0 {
		b.WriteString("\nManual steps:\n")
		for i, step := range e.ManualSteps {
			b.WriteString(fmt.Sprintf("  %d. %s\n", i+1, step))
		}
	}
	return b.String()
}

// ParseAPIError parses a structured API error response.
func ParseAPIError(statusCode int, data []byte) *APIError {
	apiErr := &APIError{StatusCode: statusCode, RawResponse: data}

	var parsed struct {
		Error        string                 `json:"error"`
		Message      string                 `json:"message"`
		Code         string                 `json:"code"`
		Category     string                 `json:"category"`
		Details      map[string]interface{} `json:"details"`
		Recovery     string                 `json:"recovery"`
		RecoveryHint string                 `json:"recovery_hint"`
		AutoFix      *AutoFixInfo           `json:"auto_fix"`
		ManualSteps  []string               `json:"manual_steps"`
		// request_authority is a command; ignore any other JSON type.
		RequestAuthority json.RawMessage `json:"request_authority"`
	}

	if err := json.Unmarshal(data, &parsed); err == nil {
		apiErr.Message = parsed.Error
		if apiErr.Message == "" {
			apiErr.Message = parsed.Message
		}
		apiErr.Code = parsed.Code
		apiErr.Category = parsed.Category
		apiErr.Details = parsed.Details
		apiErr.Recovery = parsed.Recovery
		apiErr.RecoveryHint = parsed.RecoveryHint
		apiErr.AutoFix = parsed.AutoFix
		apiErr.ManualSteps = parsed.ManualSteps
		var request string
		if json.Unmarshal(parsed.RequestAuthority, &request) == nil {
			apiErr.RequestAuthority = strings.TrimSpace(request)
		}
	} else {
		apiErr.Message = strings.TrimSpace(string(data))
	}

	if apiErr.Message == "" {
		apiErr.Message = fmt.Sprintf("HTTP %d", statusCode)
	}
	return apiErr
}

// HTTPClient wraps an http.Client with base URL resolution, token injection,
// and JSON request helpers.
type agentCredentialPin struct {
	token          string
	operationToken string
	resolve        func(context.Context) (string, error)
	resolvePair    func(context.Context) (AgentCredentials, error)
}
type (
	agentCredentialPinKey          struct{}
	identityInjectionBypassKey     struct{}
	resolvedAgentCredentialPairKey struct{}
	resolvedAgentCredentialPair    struct {
		baselineToken  string
		operationToken string
	}
	HTTPClient struct {
		// Enabled only on an explicitly protected request-local copy.
		rejectRedirectResponses bool
		identityPin             *agentCredentialPin
		client                  *http.Client
		baseOptions             APIBaseOptions
		token                   string
		// ownerToken is the in-memory owner credential a successful password
		// step-up produced for this process. It is never persisted or logged,
		// and it is attached only when no configured token is set.
		ownerToken string
		// ownerStepUp asks the person at the terminal for their password and
		// returns the owner credential, when the server refused an owner-gated
		// operation with OwnerStepUpHeader. Nil disables the step-up.
		ownerStepUp  func(ctx context.Context) (string, error)
		dryRun       bool
		headerSource func() map[string]string
		// invocationHeaderSource is owned by cliapp's per-command preflight. It
		// must remain distinct from an application header source: scenarios may
		// require their own transport contract (for example, runtime attribution)
		// in addition to common invocation provenance.
		invocationHeaderSource func() map[string]string
	}
)

type HTTPClientOptions struct {
	Client      *http.Client
	BaseOptions APIBaseOptions
	Token       string
	Timeout     time.Duration
}

func NewHTTPClient(opts HTTPClientOptions) *HTTPClient {
	installIdentityForwardingTransport.Do(func() {
		http.DefaultTransport = identityForwardingTransport{next: http.DefaultTransport}
	})
	client := opts.Client
	if client == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	} else if opts.Timeout > 0 {
		client.Timeout = opts.Timeout
	}
	return &HTTPClient{
		client:      client,
		baseOptions: opts.BaseOptions,
		token:       opts.Token,
	}
}

// identityForwardingTransport keeps verified Agent Manager identity attached to
// raw HTTP and Connect clients that use http.DefaultTransport. Scenario CLIs
// normally use HTTPClient.ApplyRequestHeaders, but durable streaming clients
// intentionally create their own no-timeout http.Client. Reading the token at
// request time makes both paths carry the same provenance without each
// scenario needing a special case.
type identityForwardingTransport struct{ next http.RoundTripper }

func (t identityForwardingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil {
		return t.roundTripper().RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	clone.Header = req.Header.Clone()
	resolvedPair, err := applyAgentIdentity(clone)
	if err != nil {
		return nil, err
	}
	if resolvedPair {
		clone = clone.WithContext(context.WithValue(clone.Context(), resolvedAgentCredentialPairKey{}, resolvedAgentCredentialPair{
			baselineToken:  clone.Header.Get(HeaderAgentIdentityToken),
			operationToken: clone.Header.Get(HeaderAgentOperationToken),
		}))
	}
	return t.roundTripper().RoundTrip(clone)
}

// ApplyAgentIdentity resolves current authority for a direct transport, such
// as a WebSocket upgrade. It also strips inherited identity on remote hops.
func ApplyAgentIdentity(req *http.Request) error {
	_, err := applyAgentIdentity(req)
	return err
}

// HasResolvedAgentCredentialPair reports whether this exact trusted-local
// request carries the pair resolved by the CLI forwarding transport. Header
// bytes are checked against the private request-local record so forged or
// subsequently mutated identity cannot use the marker.
func HasResolvedAgentCredentialPair(req *http.Request) bool {
	if req == nil || !TrustedIdentityDestination(req) || req.Header == nil {
		return false
	}
	pair, ok := req.Context().Value(resolvedAgentCredentialPairKey{}).(resolvedAgentCredentialPair)
	if !ok || pair.baselineToken == "" || pair.operationToken == "" {
		return false
	}
	baselineValues := req.Header.Values(HeaderAgentIdentityToken)
	operationValues := req.Header.Values(HeaderAgentOperationToken)
	return len(baselineValues) == 1 && baselineValues[0] == pair.baselineToken &&
		len(operationValues) == 1 && operationValues[0] == pair.operationToken
}

// applyAgentIdentity returns true only when it successfully resolved and
// applied the current baseline+operation pair, including an exact pinned pair.
func applyAgentIdentity(req *http.Request) (bool, error) {
	if req != nil && len(req.Header.Values(HeaderWorkspaceTargetCredential)) != 0 {
		return false, ValidateWorkspaceTargetRequest(req)
	}
	if req != nil {
		if bypass, _ := req.Context().Value(identityInjectionBypassKey{}).(bool); bypass {
			req.Header.Del(HeaderAgentIdentityToken)
			req.Header.Del(HeaderAgentOperationToken)
			return false, nil
		}
	}
	if req != nil {
		if pin, ok := req.Context().Value(agentCredentialPinKey{}).(*agentCredentialPin); ok {
			if !TrustedIdentityDestination(req) {
				return false, errors.New("pinned native credential requires trusted destination")
			}
			current, err := pin.resolveCredentials(req.Context())
			if err != nil {
				return false, err
			}
			if current.BaselineToken != pin.token || current.OperationToken != pin.operationToken || req.Header.Get(HeaderAgentIdentityToken) != pin.token || req.Header.Get(HeaderAgentOperationToken) != pin.operationToken {
				return false, errors.New("native credential changed during exact request")
			}
			return pin.token != "" && pin.operationToken != "", nil
		}
	}
	if !TrustedIdentityDestination(req) {
		if req != nil {
			req.Header.Del(HeaderAgentIdentityToken)
			req.Header.Del(HeaderAgentOperationToken)
		}
		return false, nil
	}
	if supplied := strings.TrimSpace(req.Header.Get(HeaderAgentIdentityToken)); supplied != "" && supplied != strings.TrimSpace(os.Getenv(EnvIdentityToken)) {
		req.Header.Del(HeaderAgentOperationToken)
		return false, nil
	}
	credentials, err := ResolveAgentCredentials(req.Context())
	if err != nil {
		return false, err
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	token := credentials.BaselineToken
	if token == "" {
		token = credentials.LegacyToken
	}
	if token == "" {
		req.Header.Del(HeaderAgentIdentityToken)
	} else {
		req.Header.Set(HeaderAgentIdentityToken, token)
	}
	if credentials.OperationToken == "" {
		req.Header.Del(HeaderAgentOperationToken)
	} else {
		req.Header.Set(HeaderAgentOperationToken, credentials.OperationToken)
	}
	return credentials.BaselineToken != "" && credentials.OperationToken != "", nil
}

func (pin *agentCredentialPin) resolveCredentials(ctx context.Context) (AgentCredentials, error) {
	if pin.resolvePair != nil {
		return pin.resolvePair(ctx)
	}
	if pin.resolve == nil {
		return AgentCredentials{}, errors.New("pinned native credential resolver unavailable")
	}
	token, err := pin.resolve(ctx)
	return AgentCredentials{BaselineToken: token}, err
}

func (t identityForwardingTransport) roundTripper() http.RoundTripper {
	if t.next == nil {
		return http.DefaultTransport
	}
	return t.next
}

func (h *HTTPClient) SetToken(token string) {
	h.token = token
}

// SetOwnerStepUp installs the operator password step-up. When a request to an
// owner-gated operation is refused because the server could not verify an
// operator (status 401 carrying OwnerStepUpHeader), the hook is asked once for
// the operator's password-derived owner credential and the request is retried —
// even when the request carried a credential the server refused. Passing nil
// disables the step-up.
func (h *HTTPClient) SetOwnerStepUp(fn func(ctx context.Context) (string, error)) {
	if h == nil {
		return
	}
	h.ownerStepUp = fn
}

// StepUp obtains the owner credential for this process. It reuses the credential
// a previous step-up already produced, so a command that makes several API calls
// asks for the password once. It never prints or persists the credential.
func (h *HTTPClient) StepUp(ctx context.Context) (string, error) {
	if h == nil {
		return "", errors.New("owner step-up is not configured")
	}
	if token := strings.TrimSpace(h.ownerToken); token != "" {
		return token, nil
	}
	if h.ownerStepUp == nil {
		return "", errors.New("owner step-up is not configured")
	}
	token, err := h.ownerStepUp(ctx)
	if err != nil {
		return "", err
	}
	if token = strings.TrimSpace(token); token == "" {
		return "", errors.New("owner step-up returned no credential")
	}
	h.ownerToken = token
	return token, nil
}

// SetDryRun enables or disables dry-run mode. When enabled, requests include
// the X-Dry-Run header so APIs can skip mutations after validation.
func (h *HTTPClient) SetDryRun(enabled bool) {
	h.dryRun = enabled
}

// SetHeaderSource installs a callback invoked once per request to produce
// extra HTTP headers added to every outgoing call. Use this for headers
// whose value is computed lazily (e.g. read from environment variables
// that may be set after client construction). Returning nil or an empty
// map skips extra-header injection. Empty values in the returned map are
// dropped at request time so callers can express "skip this header" via
// an empty string without conditional wrapping.
//
// Repeated calls replace the previous source. Pass nil to clear.
func (h *HTTPClient) SetHeaderSource(fn func() map[string]string) {
	h.headerSource = fn
}

// SetInvocationHeaderSource installs the per-command provenance source used by
// cliapp. It composes with SetHeaderSource instead of replacing application
// headers that are required by a scenario API contract. Repeated calls replace
// only the prior invocation source.
func (h *HTTPClient) SetInvocationHeaderSource(fn func() map[string]string) {
	h.invocationHeaderSource = fn
}

func (h *HTTPClient) SetBaseOptions(opts APIBaseOptions) {
	h.baseOptions = opts
}

func (h *HTTPClient) BaseURL() string {
	return DetermineAPIBase(h.baseOptions)
}

// Timeout returns the configured HTTP timeout, or zero when no client exists.
func (h *HTTPClient) Timeout() time.Duration {
	if h == nil || h.client == nil {
		return 0
	}
	return h.client.Timeout
}

// Transport returns the configured transport for companion HTTP clients.
// Nil uses the process default, as in net/http.
func (h *HTTPClient) Transport() http.RoundTripper {
	if h == nil || h.client == nil {
		return nil
	}
	return h.client.Transport
}

// CloneWithTimeout returns a copy of the client that uses timeout instead of the
// default. Every other field is carried over — base options, token, dry-run, and
// both header sources — so a long-running maintenance call keeps the same
// transport contract and provenance headers as ordinary commands. The
// underlying *http.Client is replaced rather than mutated, because it is shared
// with any other client built from the same options.
func (h *HTTPClient) CloneWithTimeout(timeout time.Duration) *HTTPClient {
	if h == nil || timeout <= 0 {
		return h
	}
	return h.cloneWithTimeout(timeout)
}

// CloneWithoutTimeout explicitly delegates the response deadline to the
// server (or request context), as required for durable blocking waits.
// Ordinary CloneWithTimeout callers retain their existing default behavior.
func (h *HTTPClient) CloneWithoutTimeout() *HTTPClient {
	if h == nil {
		return nil
	}
	return h.cloneWithTimeout(0)
}

func (h *HTTPClient) cloneWithTimeout(timeout time.Duration) *HTTPClient {
	clone := *h
	clone.client = &http.Client{Timeout: timeout}
	if h.client != nil {
		transport := *h.client
		transport.Timeout = timeout
		clone.client = &transport
	}
	return &clone
}

// Do performs an HTTP request with JSON encoding and standard error handling.
func (h *HTTPClient) Do(method, path string, query url.Values, body interface{}) ([]byte, error) {
	return h.DoWithContext(context.Background(), method, path, query, body)
}

// DoWithContext performs an HTTP request with a provided context.
//
// When the server refuses an owner-gated operation because it could not verify
// an operator — a 401 carrying OwnerStepUpHeader — the configured owner step-up
// is asked once for the operator's password-derived owner credential and the
// same request is retried. The marker is the server's own statement that it
// could not verify an operator, so it is honored even when the request carried a
// credential the server refused: the operator can always prove identity with a
// password instead of dead-ending. A genuinely verified caller never receives
// the marker, and an unattended run has no terminal, so the step-up refuses it
// plainly. If the step-up fails — no terminal, a wrong password, a refusal — its
// own error is returned, because it names the real problem.
func (h *HTTPClient) DoWithContext(ctx context.Context, method, path string, query url.Values, body interface{}) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	base := strings.TrimSpace(h.BaseURL())
	if base == "" {
		return nil, fmt.Errorf("api base URL is empty; configure an API base or set an API port")
	}
	if parsed, err := url.Parse(base); err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid api base URL %q", base)
	}
	endpoint := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	payload, hasBody, err := encodeRequestBody(body)
	if err != nil {
		return nil, err
	}

	resp, data, err := h.sendOnce(ctx, method, endpoint, payload, hasBody)
	if err != nil {
		return nil, err
	}
	// Honor the server's step-up marker whenever this process does not already
	// hold a proven owner credential. The marker means "I could not verify an
	// operator"; refusing to prompt because some unverifiable credential was
	// presented is exactly the dead end an operator can prove identity out of.
	if resp.StatusCode == http.StatusUnauthorized && h.ownerToken == "" &&
		resp.Header.Get(OwnerStepUpHeader) == OwnerStepUpRequired && h.ownerStepUp != nil {
		if _, stepErr := h.StepUp(ctx); stepErr != nil {
			// The operator was asked and could not prove identity (a wrong
			// password, or no terminal to ask at). Report that plainly instead
			// of the bare refusal, so the next step is obvious.
			return nil, stepErr
		}
		resp, data, err = h.sendOnce(ctx, method, endpoint, payload, hasBody)
		if err != nil {
			return nil, err
		}
	}
	if resp.StatusCode >= 400 {
		return nil, ParseAPIError(resp.StatusCode, data)
	}
	return data, nil
}

// encodeRequestBody normalizes the supported request bodies to bytes so a
// request can be replayed once after a successful owner step-up. hasBody is
// false only for a nil body.
func encodeRequestBody(body interface{}) (payload []byte, hasBody bool, err error) {
	if body == nil {
		return nil, false, nil
	}
	switch typed := body.(type) {
	case json.RawMessage:
		return typed, true, nil
	case []byte:
		return typed, true, nil
	case string:
		return []byte(typed), true, nil
	default:
		encoded, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			return nil, true, fmt.Errorf("encode payload: %w", marshalErr)
		}
		return encoded, true, nil
	}
}

// sendOnce performs a single attempt. The response body is closed before
// return; the response's status and headers stay valid.
func (h *HTTPClient) sendOnce(ctx context.Context, method, endpoint string, payload []byte, hasBody bool) (*http.Response, []byte, error) {
	var reader io.Reader
	if hasBody {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, nil, fmt.Errorf("create request: %w", err)
	}
	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	req, err = h.prepareRequest(req)
	if err != nil {
		return nil, nil, err
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if h.rejectRedirectResponses && resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		return nil, nil, &APIError{StatusCode: resp.StatusCode, Message: "protected request redirect response refused"}
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read response: %w", err)
	}
	return resp, data, nil
}

// DoWithHeaders performs one request with additional request-local headers.
// The values are layered onto a cloned HTTPClient so they do not persist to
// later commands or unrelated requests.
func (h *HTTPClient) DoWithHeaders(ctx context.Context, method, path string, query url.Values, body interface{}, headers map[string]string) ([]byte, error) {
	if h == nil {
		return nil, errors.New("http client is nil")
	}
	clone := h.cloneWithTimeout(h.Timeout())
	for name := range headers {
		if strings.EqualFold(name, HeaderWorkspaceTargetCredential) {
			transport := *clone.client
			transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			transport.Jar = nil
			clone.client = &transport
			clone.rejectRedirectResponses = true
			break
		}
	}
	prior := clone.headerSource
	clone.headerSource = func() map[string]string {
		merged := make(map[string]string)
		if prior != nil {
			for key, value := range prior() {
				merged[key] = value
			}
		}
		for key, value := range headers {
			merged[key] = value
		}
		return merged
	}
	return clone.DoWithContext(ctx, method, path, query, body)
}

// DoToWithContext streams a successful response body to dst instead of
// buffering it in memory. Error bodies remain bounded and use the same typed
// API error parser as DoWithContext.
func (h *HTTPClient) DoToWithContext(ctx context.Context, method, path string, query url.Values, dst io.Writer) (int64, error) {
	if dst == nil {
		return 0, errors.New("response destination is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	base := strings.TrimSpace(h.BaseURL())
	if base == "" {
		return 0, fmt.Errorf("api base URL is empty; configure an API base or set an API port")
	}
	if parsed, err := url.Parse(base); err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return 0, fmt.Errorf("invalid api base URL %q", base)
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return 0, fmt.Errorf("API download path must be origin-relative")
	}
	endpoint := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("create request: %w", err)
	}
	req, err = h.prepareRequest(req)
	if err != nil {
		return 0, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if h.rejectRedirectResponses && resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		return 0, &APIError{StatusCode: resp.StatusCode, Message: "protected request redirect response refused"}
	}
	if resp.StatusCode >= http.StatusBadRequest {
		const maxErrorBodyBytes = 64 << 10
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes+1))
		if readErr != nil {
			return 0, fmt.Errorf("read error response: %w", readErr)
		}
		if len(body) > maxErrorBodyBytes {
			body = append(body[:maxErrorBodyBytes], []byte("\n[error response truncated]")...)
		}
		return 0, ParseAPIError(resp.StatusCode, body)
	}
	n, err := io.Copy(dst, resp.Body)
	if err != nil {
		return n, fmt.Errorf("stream response: %w", err)
	}
	return n, nil
}

func (h *HTTPClient) prepareRequest(req *http.Request) (*http.Request, error) {
	h.ApplyRequestHeaders(req)
	if len(req.Header.Values(HeaderWorkspaceTargetCredential)) != 0 {
		return req, ValidateWorkspaceTargetRequest(req)
	}
	if h.identityPin == nil {
		return req, nil
	}
	// Pin after all application/invocation headers and retain the marker through
	// the ordinary identity-forwarding transport. Recheck live authority; a
	// responding refusal never falls back to the retained leaf.
	req = req.WithContext(context.WithValue(req.Context(), agentCredentialPinKey{}, h.identityPin))
	req.Header.Del("Authorization")
	req.Header.Set(HeaderAgentIdentityToken, h.identityPin.token)
	if h.identityPin.operationToken == "" {
		req.Header.Del(HeaderAgentOperationToken)
	} else {
		req.Header.Set(HeaderAgentOperationToken, h.identityPin.operationToken)
	}
	if err := ApplyAgentIdentity(req); err != nil {
		return nil, err
	}
	return req, nil
}

// ApplyRequestHeaders applies the configured authentication, dry-run, and
// custom headers to req. It lets non-JSON transports reuse the same request
// decoration as DoWithContext without inheriting JSON body handling.
func (h *HTTPClient) ApplyRequestHeaders(req *http.Request) {
	if h == nil || req == nil {
		return
	}
	if h.ownerToken != "" {
		// The owner credential a password step-up proved in this process is the
		// operator's own proof of identity, so it takes precedence over any
		// ambient or configured credential. Otherwise the retry would replay the
		// very credential the server just refused, and the step-up would be
		// pointless. An explicitly per-request credential (set by the caller
		// after this call) still wins over both.
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", h.ownerToken))
	} else if h.token != "" {
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", h.token))
	}
	if h.dryRun {
		req.Header.Set("X-Dry-Run", "true")
	}
	applyHeaderSource(req, h.headerSource)
	applyHeaderSource(req, h.invocationHeaderSource)
	if h.ownerToken != "" {
		// This process is acting as the operator with a freshly typed password.
		// The human proof is that credential, not the shell it was typed in, so
		// do not let ambient agent-run provenance travel with it — otherwise
		// RequireIndependentHuman would (correctly) refuse a human credential
		// carried behind agent attribution. The server still verifies the owner
		// credential and still refuses every service/agent principal.
		*req = *req.WithContext(context.WithValue(req.Context(), identityInjectionBypassKey{}, true))
		req.Header.Del(HeaderAgentIdentityToken)
		req.Header.Del(HeaderAgentOperationToken)
	}
}

func applyHeaderSource(req *http.Request, source func() map[string]string) {
	if source == nil {
		return
	}
	for k, v := range source() {
		if k == HeaderAgentIdentityToken && !TrustedIdentityDestination(req) {
			continue
		}
		if v == "" {
			continue
		}
		req.Header.Set(k, v)
	}
}

// ExtractErrorMessage pulls a human-readable error string from a JSON error
// response; falls back to the raw body when parsing fails.
func ExtractErrorMessage(data []byte) string {
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err == nil {
		if errObj, ok := parsed["error"].(map[string]interface{}); ok {
			if msg, ok := errObj["message"].(string); ok {
				return msg
			}
		}
	}
	return strings.TrimSpace(string(data))
}

// TrustedIdentityDestination bounds ambient identity forwarding to the local
// scenario transport. Remote hops require an explicit owner-configured client.
func TrustedIdentityDestination(req *http.Request) bool {
	if req == nil || req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https" && req.URL.Scheme != "ws" && req.URL.Scheme != "wss") {
		return false
	}
	host := req.URL.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}
