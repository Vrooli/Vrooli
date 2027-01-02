// Package phoneadapter implements persona's channel adapter contract for the
// phone channel: POST /v1/health, /v1/code, and /v1/send. Point
// PERSONA_SMS_ADAPTER_URL (or PERSONA_DEVICE_ADAPTER_URL) at this service.
//
// The adapter forwards references only. It never accepts or persists a
// credential value: a phone account's binding is an opaque pointer resolved by
// the owning credential store. A retrieved verification code is returned once
// and is never stored, logged, or indexed.
package phoneadapter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"

	internalphone "vrooli-mail/internal/phone"
)

// ListenerPrincipal and ListenerScope identify this adapter as the trusted
// phone-code listener. Persona's seam is the caller; this service is the
// listener that owns the phone channel.
const (
	ListenerPrincipal = internalphone.PhoneCodeReaderPrincipal
	ListenerScope     = internalphone.PhoneCodeReaderScope
	AdapterName       = "vrooli-mail-phone"
	// CodeValidity bounds how long a returned code is treated as usable.
	CodeValidity = 5 * time.Minute
)

var (
	ErrAccountUnknown  = errors.New("phone account unknown")
	ErrSendUnsupported = errors.New("phone send transport is not configured")
)

// Resolver maps a channel address (a phone number) to a local phone account.
type Resolver interface {
	ResolveByAddress(ctx context.Context, address string) (internalphone.Account, error)
}

// Sender delivers an outbound message. The default is unconfigured and fails
// closed; reads (the point of the channel) never depend on it.
type Sender interface {
	Send(ctx context.Context, from, recipient, body string) (string, error)
}

// UnconfiguredSender is the honest default: sending is not implemented yet.
type UnconfiguredSender struct{}

func (UnconfiguredSender) Send(context.Context, string, string, string) (string, error) {
	return "", ErrSendUnsupported
}

// Adapter is persona's phone channel adapter.
type Adapter struct {
	Resolver Resolver
	Codes    internalphone.PhoneCodeService
	Sender   Sender
	Now      func() time.Time
	// Token, when set, is required as a bearer token on every request. Persona's
	// seam sends none, so leave it empty on a loopback/internal listener.
	Token string
}

func (a Adapter) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func (a Adapter) sender() Sender {
	if a.Sender == nil {
		return UnconfiguredSender{}
	}
	return a.Sender
}

// resolver returns the configured resolver, or one that never resolves.
func (a Adapter) resolver() Resolver {
	if a.Resolver == nil {
		return unresolvable{}
	}
	return a.Resolver
}

type unresolvable struct{}

func (unresolvable) ResolveByAddress(context.Context, string) (internalphone.Account, error) {
	return internalphone.Account{}, ErrAccountUnknown
}

// Handler mounts the three adapter endpoints.
func (a Adapter) Handler() http.Handler {
	r := mux.NewRouter()
	r.HandleFunc("/v1/health", a.handleHealth).Methods(http.MethodPost)
	r.HandleFunc("/v1/code", a.handleCode).Methods(http.MethodPost)
	r.HandleFunc("/v1/send", a.handleSend).Methods(http.MethodPost)
	return r
}

type adapterRequest struct {
	PersonaID     string `json:"persona_id"`
	ChannelID     string `json:"channel_id"`
	Address       string `json:"address"`
	CredentialRef string `json:"credential_ref"`
	Purpose       string `json:"purpose"`
	FromAddress   string `json:"from_address"`
	Recipient     string `json:"recipient"`
	Subject       string `json:"subject"`
	Body          string `json:"body"`
}

func (a Adapter) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	req, ok := decode(w, r)
	if !ok {
		return
	}
	if _, err := a.resolver().ResolveByAddress(r.Context(), req.Address); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "phone channel unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adapter": AdapterName})
}

func (a Adapter) handleCode(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	req, ok := decode(w, r)
	if !ok {
		return
	}
	account, err := a.resolver().ResolveByAddress(r.Context(), req.Address)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "phone account unknown"})
		return
	}
	ctx := listenerContext(r.Context())
	result, err := a.Codes.Wait(ctx, account.ID, "", req.Purpose, 0, 0, "")
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "phone verification code unavailable"})
		return
	}
	if !result.Found || strings.TrimSpace(result.Code) == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no phone verification code found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":       result.Code,
		"expires_at": a.now().Add(CodeValidity).UTC().Format(time.RFC3339),
		"adapter":    AdapterName,
	})
}

func (a Adapter) handleSend(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	req, ok := decode(w, r)
	if !ok {
		return
	}
	if _, err := a.resolver().ResolveByAddress(r.Context(), req.FromAddress); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "phone account unknown"})
		return
	}
	messageID, err := a.sender().Send(r.Context(), req.FromAddress, req.Recipient, req.Body)
	if errors.Is(err, ErrSendUnsupported) {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "phone send transport is not configured"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "phone send failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message_id": messageID})
}

func (a Adapter) authorized(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(a.Token) == "" {
		return true
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") && strings.TrimSpace(header[7:]) == a.Token {
		return true
	}
	writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
	return false
}

func decode(w http.ResponseWriter, r *http.Request) (adapterRequest, bool) {
	var req adapterRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request"})
		return adapterRequest{}, false
	}
	return req, true
}

// listenerContext installs the trusted listener principal so the phone code
// service authorizes the read. The adapter is the listener; the principal is
// constructed here, never taken from a request header.
func listenerContext(ctx context.Context) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{
		Kind:     identity.ActorService,
		Source:   identity.SourceScenarioAuthenticator,
		Subject:  ListenerPrincipal,
		Scopes:   []string{ListenerScope},
		Verified: true,
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// SQLResolver resolves an account by address from the phone account store.
type SQLResolver struct {
	Repo internalphone.Repository
}

func (s SQLResolver) ResolveByAddress(ctx context.Context, address string) (internalphone.Account, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return internalphone.Account{}, ErrAccountUnknown
	}
	all, err := s.Repo.List(ctx)
	if err != nil {
		return internalphone.Account{}, err
	}
	for _, a := range all {
		if strings.EqualFold(strings.TrimSpace(a.Address), address) {
			return a, nil
		}
	}
	return internalphone.Account{}, ErrAccountUnknown
}
