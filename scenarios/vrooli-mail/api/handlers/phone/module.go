// Package phone exposes the phone communications channel over Connect-RPC and
// three REST exceptions: the inbound forwarder webhook, the published
// guided-setup status contract, and the reader-status report from the macOS
// node.
package phone

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	phoneconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone/phone_v1connect"
	"vrooli-mail/internal/channels"
	"vrooli-mail/internal/module"
	internalphone "vrooli-mail/internal/phone"
)

// Deps wires the phone module's seams. Every field is required for the full
// surface; a nil field disables only the operation that needs it.
type Deps struct {
	Accounts         internalphone.Repository
	Messages         internalphone.MessageStore
	Statuses         internalphone.ReaderStatusStore
	Codes            internalphone.PhoneCodeService
	Ingest           internalphone.IngestService
	Sync             internalphone.SyncService
	Authorizer       Authorizer
	IngestConfigured bool
	// WebhookURL, when set, is published in the setup-status payload so the UX
	// can show the exact address transports post to.
	WebhookURL string
	Now        func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

// Module builds the phone module with every seam backed by the routed
// database. Ingest authorization and installation policy are injected by the
// caller (main.go) so an unconfigured channel fails closed.
func Module(db *database.RoutedDB, authorizer Authorizer, ingestAuth internalphone.IngestAuthorizer, codes internalphone.PhoneCodeService, sync internalphone.SyncService, ingestConfigured bool, webhookURL string) module.Module {
	return ModuleWithDeps(Deps{
		Accounts:         internalphone.NewSQLRepository(db),
		Messages:         internalphone.MessageStore{DB: db, Now: time.Now},
		Statuses:         internalphone.ReaderStatusStore{DB: db, Now: time.Now},
		Codes:            codes,
		Ingest:           internalphone.IngestService{Accounts: internalphone.NewSQLRepository(db), Messages: internalphone.MessageStore{DB: db, Now: time.Now}, Auth: ingestAuth, Now: time.Now},
		Sync:             sync,
		Authorizer:       authorizer,
		IngestConfigured: ingestConfigured,
		WebhookURL:       webhookURL,
		Now:              time.Now,
	})
}

// ModuleWithDeps mounts the phone surface with explicit seams (tests).
func ModuleWithDeps(deps Deps) module.Module {
	handler := Handler{
		Accounts:   deps.Accounts,
		Messages:   deps.Messages,
		Codes:      deps.Codes,
		Sync:       deps.Sync,
		Authorizer: deps.Authorizer,
		Setup:      deps.setupStatus,
	}
	path, connectHandler := phoneconnect.NewPhoneServiceHandler(handler)
	return module.Module{
		Name: "phone",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: connectHandler})
			// The UX's published inbound route, plus a documented alias.
			r.HandleFunc("/api/v1/channels/phone/inbound", deps.handleIngest).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/channels/phone/ingest", deps.handleIngest).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/channels/phone/reader-status", deps.handleReaderStatus).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/channels/setup/status", deps.handleSetupStatus).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

// setupStatus composes the published setup-status contract for one channel.
func (d Deps) setupStatus(ctx context.Context, kind, platform string) (internalphone.SetupStatus, error) {
	if k := strings.TrimSpace(kind); k != "" && channels.Kind(k) != channels.KindPhone {
		return internalphone.SetupStatus{}, errors.New("setup status is available for the phone channel only")
	}
	status := internalphone.SetupInputs{Platform: platform, IngestConfigured: d.IngestConfigured, Now: d.now()}
	if d.Accounts != nil {
		if all, err := d.Accounts.List(ctx); err == nil {
			status.AccountRegistered = len(all) > 0
		}
	}
	if d.Statuses.DB != nil {
		if reader, ok, _ := d.Statuses.Get(ctx, platform); ok {
			status.Reader = &reader
		}
	}
	if d.Messages.DB != nil {
		if last, err := d.Messages.LastReceivedUnixMS(ctx); err == nil {
			status.LastMessageAtMS = last
		}
	}
	return internalphone.BuildSetupStatus(status), nil
}

// handleSetupStatus serves GET /api/v1/channels/setup/status — the published
// guided-setup contract the UX consumes. Field names are stable.
func (d Deps) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind == "" {
		kind = string(channels.KindPhone)
	}
	if channels.Kind(kind) != channels.KindPhone {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "setup status is available for the phone channel only"})
		return
	}
	platform := internalphone.NormalizePlatform(r.URL.Query().Get("platform"))
	if platform == internalphone.PlatformUnknown {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "platform must be ios or android"})
		return
	}
	status, err := d.setupStatus(r.Context(), kind, platform)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, toSetupStatusJSON(kind, status, d.WebhookURL))
}

// setupStatusJSON is the exact wire shape of the published contract. Field
// names are stable: the guided-setup UX consumes them.
type setupStatusJSON struct {
	Kind              string          `json:"kind"`
	Platform          string          `json:"platform"`
	Steps             []setupStepJSON `json:"steps"`
	MessagesSignedIn  bool            `json:"messages_signed_in"`
	ForwardingEnabled bool            `json:"forwarding_enabled"`
	FDAGranted        bool            `json:"fda_granted"`
	// RFC3339 timestamp of the newest inbound message, or null when unknown.
	LastMessageAt *string `json:"last_message_at"`
	Ready         bool    `json:"ready"`
	// Optional: the exact address transports should post inbound messages to.
	WebhookURL string `json:"webhook_url,omitempty"`
}

type setupStepJSON struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func toSetupStatusJSON(kind string, s internalphone.SetupStatus, webhookURL string) setupStatusJSON {
	out := setupStatusJSON{
		Kind:              kind,
		Platform:          s.Platform,
		MessagesSignedIn:  s.MessagesSignedIn,
		ForwardingEnabled: s.ForwardingEnabled,
		FDAGranted:        s.FDAGranted,
		Ready:             s.Ready,
		WebhookURL:        webhookURL,
	}
	if s.LastMessageAt > 0 {
		formatted := time.Unix(s.LastMessageAt, 0).UTC().Format(time.RFC3339)
		out.LastMessageAt = &formatted
	}
	out.Steps = make([]setupStepJSON, 0, len(s.Steps))
	for _, step := range s.Steps {
		out.Steps = append(out.Steps, setupStepJSON{ID: step.ID, Status: step.Status, Detail: step.Detail})
	}
	return out
}

// handleIngest serves POST /api/v1/channels/phone/ingest — the inbound
// forwarder webhook. iOS Shortcuts and Android forwarders post here.
func (d Deps) handleIngest(w http.ResponseWriter, r *http.Request) {
	if d.Ingest.Auth == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "phone ingest is not configured"})
		return
	}
	var req internalphone.IngestRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid ingest payload"})
		return
	}
	msg, err := d.Ingest.Ingest(r.Context(), bearerToken(r), req)
	if errors.Is(err, internalphone.ErrIngestUnauthorized) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "ingest rejected"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"message_id": msg.MessageID, "account_id": msg.AccountID})
}

// handleReaderStatus serves POST /api/v1/channels/phone/reader-status — the
// macOS reader reports host readiness (no message content) so the setup-status
// endpoint can describe the Mac's state.
func (d Deps) handleReaderStatus(w http.ResponseWriter, r *http.Request) {
	if d.Statuses.DB == nil || d.Ingest.Auth == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "reader status is not configured"})
		return
	}
	if err := d.Ingest.Auth.Authorize(r.Context(), bearerToken(r)); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	var body readerStatusReport
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid reader status"})
		return
	}
	status := internalphone.ReaderStatus{
		Platform:          body.Platform,
		NodeID:            body.NodeID,
		ReportedUnixMS:    d.now().UnixMilli(),
		ReaderAvailable:   body.ReaderAvailable,
		MessagesSignedIn:  body.MessagesSignedIn,
		ForwardingEnabled: body.ForwardingEnabled,
		FDAGranted:        body.FDAGranted,
		LastMessageUnixMS: body.LastMessageUnixMS,
		Detail:            body.Detail,
	}
	if err := d.Statuses.Save(r.Context(), status); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not store reader status"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stored": true})
}

type readerStatusReport struct {
	Platform          string `json:"platform"`
	NodeID            string `json:"node_id"`
	ReaderAvailable   bool   `json:"reader_available"`
	MessagesSignedIn  bool   `json:"messages_signed_in"`
	ForwardingEnabled bool   `json:"forwarding_enabled"`
	FDAGranted        bool   `json:"fda_granted"`
	LastMessageUnixMS int64  `json:"last_message_unix_ms"`
	Detail            string `json:"detail"`
}

func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
