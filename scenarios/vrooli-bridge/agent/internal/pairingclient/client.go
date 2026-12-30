// Package pairingclient owns the node-side, no-pre-shared-code enrollment
// flow. It sends the node's public identity once, displays the key-derived
// words, and polls the public request status until the owner decides.
package pairingclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/pairingwords"
	"vrooli-bridge/agent/internal/nodecred"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

var ErrRejected = errors.New("pairing request was rejected")
var ErrExpired = errors.New("pairing request expired. Start a new request and compare the new request ID")
var ErrControllerMismatch = errors.New("pairing: controller does not match the invitation")
var ErrIdentityChanged = errors.New("pairing: request identity or deadline changed during approval. Start a new request")
var ErrLogin = errors.New("pairing: endpoint requires a browser sign-in or returned a web page")
var ErrUnreachable = errors.New("pairing: control plane is unreachable or timed out")
var ErrRefused = errors.New("pairing: control plane refused the connection")
var ErrUntrusted = errors.New("pairing: control plane route is untrusted or redirected")

type Facts struct {
	Name         string
	OS           string
	Arch         string
	MachineArch  string
	BinaryArch   string
	Endpoint     string
	Capabilities []string
	MachineID    string
}

type Result struct {
	RequestID         string
	NodeID            string
	ControlPlaneKey   string
	KeyFingerprint    string
	ConfirmationWords []string
	ExpiresAt         time.Time
}

type Client struct {
	HTTPClient *http.Client
	BaseURL    string
	PollEvery  time.Duration
	// Existing pins constrain a repeated join. A new enrollment cannot
	// silently replace the controller or the node on disk.
	ExpectedControlPlaneKey string
	ExpectedNodeID          string
	// OnRequest receives the initial request identity, key fingerprint, and
	// confirmation words once the server accepts the request. Callers surface
	// these immediately so the owner can approve while Join keeps polling.
	OnRequest func(Result)
	// Display receives the locally derived words for this request once.
	Display func([]string)
}

func (c Client) Join(ctx context.Context, cred *nodecred.Credential, facts Facts) (Result, error) {
	if cred == nil {
		return Result{}, errors.New("pairing: node credential is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if baseURL == "" {
		return Result{}, errors.New("pairing: control-plane URL is required")
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	// A redirect cannot transfer the operator's endpoint choice or credentials.
	direct := *hc
	baseTransport := direct.Transport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}
	recorder := &failureRecorder{}
	direct.Transport = classifyingTransport{base: baseTransport, record: recorder}
	direct.CheckRedirect = func(next *http.Request, _ []*http.Request) error {
		failure := ErrUntrusted
		if isLoginRedirect(next) {
			failure = ErrLogin
		}
		recorder.set(failure)
		return failure
	}
	api := pairingconnect.NewPairingServiceClient(&direct, baseURL)
	submitted := &pairingv1.RequestPairingRequest{
		NodePublicKey: cred.PublicKeyBase64(),
		Name:          strings.TrimSpace(facts.Name), Os: facts.OS, Arch: facts.Arch, Endpoint: facts.Endpoint,
		MachineArch: facts.MachineArch, BinaryArch: facts.BinaryArch,
		Capabilities: append([]string(nil), facts.Capabilities...),
		MachineId:    facts.MachineID,
	}
	requested, err := api.RequestPairing(ctx, connect.NewRequest(submitted))
	if err != nil {
		if failure := recorder.take(); failure != nil {
			return Result{}, failure
		}
		if failure := classifyNetworkError(err); isTypedFailure(failure) {
			return Result{}, failure
		}
		return Result{}, fmt.Errorf("request pairing: %w", err)
	}
	if requested == nil || requested.Msg == nil || strings.TrimSpace(requested.Msg.GetRequestId()) == "" {
		return Result{}, errors.New("pairing: server returned no request id")
	}
	ask := requested.Msg
	controller := ask.GetControlPlanePublicKey()
	if c.ExpectedControlPlaneKey != "" && controller != c.ExpectedControlPlaneKey {
		return Result{}, ErrControllerMismatch
	}
	if ask.GetStatus() != pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING || !ask.GetExpiresAt().IsValid() {
		return Result{}, errors.New("pairing: controller must provide a pending request and its deadline. Check controller and worker versions")
	}
	words, err := pairingwords.Derive(controller, cred.PublicKeyBase64())
	if err != nil || !sameWords(words, ask.GetConfirmationWords()) || ask.GetKeyFingerprint() != pairingwords.Fingerprint(cred.PublicKeyBase64()) {
		return Result{}, ErrControllerMismatch
	}
	if !time.Now().Before(ask.GetExpiresAt().AsTime()) {
		return Result{}, ErrExpired
	}
	result := Result{
		RequestID:         requested.Msg.GetRequestId(),
		KeyFingerprint:    requested.Msg.GetKeyFingerprint(),
		ConfirmationWords: words,
		ExpiresAt:         ask.GetExpiresAt().AsTime(),
		ControlPlaneKey:   controller,
	}
	ctx, cancel := context.WithDeadlineCause(ctx, result.ExpiresAt, ErrExpired)
	defer cancel()
	if c.OnRequest != nil {
		c.OnRequest(result)
	}
	if len(result.ConfirmationWords) > 0 && c.Display != nil {
		c.Display(result.ConfirmationWords)
	}

	interval := c.PollEvery
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var challenge [pairingwords.ChallengeSize]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return Result{}, err
	}
	for {
		status, err := api.GetPairingRequest(ctx, connect.NewRequest(&pairingv1.GetPairingRequestRequest{
			RequestId: result.RequestID, ApprovalChallenge: challenge[:],
		}))
		if err != nil {
			if errors.Is(context.Cause(ctx), ErrExpired) {
				return Result{}, ErrExpired
			}
			if failure := recorder.take(); failure != nil {
				return Result{}, failure
			}
			if failure := classifyNetworkError(err); isTypedFailure(failure) {
				return Result{}, failure
			}
			return Result{}, fmt.Errorf("poll pairing request %s: %w", result.RequestID, err)
		}
		if status == nil || status.Msg == nil || status.Msg.GetRequest() == nil {
			return Result{}, errors.New("pairing: server returned no request state")
		}
		request := status.Msg.GetRequest()
		if request.GetId() != result.RequestID || status.Msg.GetControlPlanePublicKey() != controller ||
			request.GetKeyFingerprint() != result.KeyFingerprint || !sameWords(result.ConfirmationWords, request.GetConfirmationWords()) ||
			!request.GetExpiresAt().IsValid() || !request.GetExpiresAt().AsTime().Equal(result.ExpiresAt) {
			return Result{}, ErrIdentityChanged
		}
		if err := context.Cause(ctx); err != nil {
			return Result{}, err
		}
		switch request.GetStatus() {
		case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED:
			if strings.TrimSpace(request.GetNodeId()) == "" || (c.ExpectedNodeID != "" && request.GetNodeId() != c.ExpectedNodeID) {
				return Result{}, ErrIdentityChanged
			}
			proof, err := pairingwords.ApprovalProof(result.RequestID, request.GetNodeId(), submitted, result.ExpiresAt, challenge[:])
			if err != nil {
				return Result{}, err
			}
			key, err := base64.StdEncoding.DecodeString(controller)
			if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, proof, status.Msg.GetApprovalSignature()) {
				return Result{}, ErrControllerMismatch
			}
			result.NodeID = request.GetNodeId()
			result.ControlPlaneKey = controller
			return result, nil
		case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_REJECTED:
			return Result{}, ErrRejected
		case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_EXPIRED:
			return Result{}, ErrExpired
		case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING:
		default:
			return Result{}, errors.New("pairing: unknown decision status")
		}
		select {
		case <-ctx.Done():
			return Result{}, context.Cause(ctx)
		case <-ticker.C:
		}
	}
}

type failureRecorder struct {
	mu  sync.Mutex
	err error
}

func (r *failureRecorder) set(err error) {
	if r == nil || err == nil {
		return
	}
	r.mu.Lock()
	r.err = err
	r.mu.Unlock()
}

func (r *failureRecorder) take() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.err
	r.err = nil
	return err
}

type classifyingTransport struct {
	base   http.RoundTripper
	record *failureRecorder
}

func (t classifyingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.roundTrip(req)
	if err != nil && isTypedFailure(err) {
		t.record.set(err)
	}
	return resp, err
}

func (t classifyingTransport) roundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, classifyNetworkError(err)
	}
	if isLoginResponse(resp) {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, ErrLogin
	}
	return resp, nil
}

func isTypedFailure(err error) bool {
	return errors.Is(err, ErrLogin) || errors.Is(err, ErrUnreachable) || errors.Is(err, ErrRefused) || errors.Is(err, ErrUntrusted)
}

func isLoginResponse(resp *http.Response) bool {
	if resp == nil {
		return false
	}
	if htmlContent(resp) {
		return true
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusProxyAuthRequired:
		return strings.TrimSpace(resp.Header.Get("WWW-Authenticate")) != "" || strings.TrimSpace(resp.Header.Get("Location")) != ""
	}
	return false
}

func htmlContent(resp *http.Response) bool {
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return false
	}
	return media == "text/html" || media == "application/xhtml+xml"
}

func isLoginRedirect(next *http.Request) bool {
	if next == nil || next.URL == nil {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(next.URL.Path), "/") {
		switch part {
		case "login", "signin", "sign-in", "auth", "oauth", "authorize", "sso":
			return true
		}
	}
	return false
}

func classifyNetworkError(err error) error {
	if err == nil {
		return nil
	}
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var verify *tls.CertificateVerificationError
	if errors.As(err, &unknown) || errors.As(err, &hostname) || errors.As(err, &invalid) ||
		errors.As(err, &record) || errors.As(err, &verify) {
		return ErrUntrusted
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return ErrUnreachable
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return ErrRefused
	}
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETDOWN) {
		return ErrUnreachable
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrUnreachable
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return ErrUnreachable
	}
	return err
}

func sameWords(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(strings.TrimSpace(a[i]), strings.TrimSpace(b[i])) {
			return false
		}
	}
	return true
}
