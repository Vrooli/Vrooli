package agentaccess

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

const bridgeSubprotocol = "vrooli-browser-bridge-v1"
const bridgeEvidenceWarning = "Agent Manager run evidence could not be recorded"
const selectedTabMaxMessageBytes = 2 << 20
const selectedTabMaxScreenshotBytes = 1 << 20

// SelectedTabBridge is the owner seam for the user's explicitly selected tab.
// The returned session wraps only the bridge socket; it must not expose CDP.
type SelectedTabBridge interface {
	Attach(context.Context, PairRequest, *websocket.Conn) (AttachedTab, error)
}

// TabConsentIssuer adapts the existing human-consent owner. Implementations
// must bind the receipt to every field below and must not persist a second
// broker-local consent record.
type TabConsentIssuer interface {
	IssueBrowserTabConsent(context.Context, TabConsentRequest) (string, error)
}

// TabConsentRevoker removes an issued receipt from its existing consent owner
// when the selected-tab lease ends or the user revokes the extension share.
type TabConsentRevoker interface {
	RevokeBrowserTabConsent(context.Context, string, string, string) error
}

type TabConsentRequest struct {
	DedicatedAgentTab                                                  bool
	CallerID, GrantReceipt, SessionID, LeaseID, OwnerID, PermissionRef string
	TabID, URL, PairingNonce                                           string
	ExpiresAt                                                          time.Time
}

// AttachedTab is a narrow typed adapter over the selected-tab socket. It has
// no API for arbitrary script evaluation, cookies, history, or CDP.
type AttachedTab interface {
	CurrentURL(context.Context) (string, error)
	Observe(context.Context) (TabObservation, error)
	Act(context.Context, TabAction) error
	ExtensionInventory(context.Context) (AttachedExtensionInventory, error)
	Handoff(context.Context) error
	Close() error
	Done() <-chan struct{}
	Revoked() bool
}

// AttachedExtensionInventory is one fresh response from the selected-tab
// browser owner, bound by the enclosing broker receipt to the tab session,
// permission profile, lease and caller.
type AttachedExtensionInventory struct {
	ObservedAt time.Time
	Extensions []sessionpermission.ExtensionInventoryEntry
}

// WebSocketSelectedTabBridge implements the versioned typed protocol used by
// the consent-first extension. It never exposes arbitrary script or CDP calls.
type WebSocketSelectedTabBridge struct{}

func (WebSocketSelectedTabBridge) Attach(_ context.Context, req PairRequest, conn *websocket.Conn) (AttachedTab, error) {
	conn.SetReadLimit(selectedTabMaxMessageBytes)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, payload, err := conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	var lease struct {
		Type       string `json:"type"`
		Semantics  int    `json:"semantic_controls,omitempty"`
		Receipt    string `json:"lease_receipt"`
		TabID      string `json:"tab_id"`
		DocumentID string `json:"document_id"`
		Origin     string `json:"origin"`
	}
	if err := json.Unmarshal(payload, &lease); err != nil || lease.Type != "lease" || lease.Receipt == "" || subtleToken(lease.Receipt, req.LeaseReceipt) == false {
		return nil, errors.New("selected-tab lease handshake did not match the issued receipt")
	}
	if req.confirmDocument != nil {
		if err := req.confirmDocument(lease.TabID, lease.DocumentID, lease.Origin); err != nil {
			return nil, err
		}
	}
	_ = conn.SetReadDeadline(time.Time{})
	tab := &webSocketTab{semanticControls: lease.Semantics == 1, conn: conn, pending: make(map[string]chan bridgeMessage), streams: make(map[string]*tabObservationStream), done: make(chan struct{})}
	go tab.readLoop()
	return tab, nil
}

func subtleToken(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type bridgeMessage struct {
	History     *driver.NavigationHistory `json:"history,omitempty"`
	Activity    json.RawMessage           `json:"activity,omitempty"`
	Controls    *tabControls              `json:"controls,omitempty"`
	Type        string                    `json:"type"`
	RequestID   string                    `json:"request_id"`
	Error       string                    `json:"error,omitempty"`
	Reason      string                    `json:"reason,omitempty"`
	SelectedTab TabObservation            `json:"selected_tab,omitempty"`
	URL         string                    `json:"url,omitempty"`
	ObservedAt  time.Time                 `json:"observed_at,omitempty"`
	Modality    string                    `json:"modality,omitempty"`
	Kind        string                    `json:"kind,omitempty"`
	Data        json.RawMessage           `json:"data,omitempty"`
	Extensions  []struct {
		ID                 string                                        `json:"id"`
		Name               string                                        `json:"name"`
		Version            string                                        `json:"version"`
		Enabled            bool                                          `json:"enabled"`
		Permissions        []string                                      `json:"permissions"`
		HostPermissions    []string                                      `json:"hostPermissions"`
		PermissionEvidence sessionpermission.ExtensionPermissionEvidence `json:"permission_evidence"`
	} `json:"extensions,omitempty"`
}

type webSocketTab struct {
	semanticControls bool
	refs             map[string]struct{}
	refsExpire       time.Time
	conn             *websocket.Conn
	writeMu          sync.Mutex
	mu               sync.Mutex
	pending          map[string]chan bridgeMessage
	streams          map[string]*tabObservationStream
	done             chan struct{}
	once             sync.Once
	revoked          atomic.Bool
}

// The broker accepts the lease only after publishing the verified attachment.
func (t *webSocketTab) acceptLease() error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	_ = t.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	defer t.conn.SetWriteDeadline(time.Time{})
	return t.conn.WriteJSON(map[string]string{"type": "lease_accepted"})
}

func (t *webSocketTab) readLoop() {
	defer t.once.Do(func() { close(t.done); _ = t.conn.Close() })
	for {
		_, raw, err := t.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg bridgeMessage
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		if msg.Type == "revoke" || msg.Type == "scope_violation" {
			t.revoked.Store(true)
			return
		}
		if msg.RequestID != "" {
			t.mu.Lock()
			ch := t.pending[msg.RequestID]
			stream := t.streams[msg.RequestID]
			t.mu.Unlock()
			if ch != nil {
				select {
				case ch <- msg:
				default:
				}
			} else if stream != nil {
				stream.deliver(msg)
			}
		}
	}
}

func (t *webSocketTab) request(ctx context.Context, command map[string]any, expected string) (bridgeMessage, error) {
	if t.revoked.Load() {
		return bridgeMessage{}, errors.New("selected-tab lease is revoked")
	}
	id := uuid.NewString()
	command["request_id"] = id
	ch := make(chan bridgeMessage, 1)
	t.mu.Lock()
	t.pending[id] = ch
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.pending, id); t.mu.Unlock() }()
	t.writeMu.Lock()
	if t.revoked.Load() || ctx.Err() != nil {
		t.writeMu.Unlock()
		if err := ctx.Err(); err != nil {
			return bridgeMessage{}, err
		}
		return bridgeMessage{}, errors.New("selected-tab lease is revoked")
	}
	err := t.conn.WriteJSON(command)
	t.writeMu.Unlock()
	if err != nil {
		return bridgeMessage{}, err
	}
	select {
	case msg := <-ch:
		if msg.Type == expected {
			return msg, nil
		}
		// Peer text can contain page data. Expose only known recovery
		// instructions to the agent, even when the peer reports an error.
		if msg.Type == "denied" {
			switch msg.Reason {
			case "navigation_unavailable":
				return msg, driver.ErrNavigationUnavailable
			case "private_content":
				return msg, errPrivateInputRequired
			case "reference_stale":
				return msg, errReferenceStale
			default:
				return msg, sessionpermission.ErrDenied
			}
		}
		return msg, ErrBrowserActionFailed
	case <-t.done:
		return bridgeMessage{}, errors.New("selected-tab bridge disconnected")
	case <-ctx.Done():
		return bridgeMessage{}, ctx.Err()
	}
}

func (t *webSocketTab) Observe(ctx context.Context) (TabObservation, error) {
	msg, err := t.request(ctx, map[string]any{"type": "observe"}, "observed")
	if err != nil {
		return TabObservation{}, err
	}
	if err := validateSelectedTabScreenshot(msg.SelectedTab.Screenshot); err != nil {
		return TabObservation{}, err
	}
	return msg.SelectedTab, nil
}
func (t *webSocketTab) CurrentURL(ctx context.Context) (string, error) {
	msg, err := t.request(ctx, map[string]any{"type": "scope_check"}, "scope_checked")
	return msg.URL, err
}
func (t *webSocketTab) Act(ctx context.Context, action TabAction) error {
	_, err := t.performAction(ctx, action, false)
	return err
}

func (t *webSocketTab) performAction(ctx context.Context, action TabAction, present bool) (bridgeMessage, error) {
	if action.Ref != "" && (action.Selector != "" || !t.hasReference(action.Ref)) {
		return bridgeMessage{}, sessionpermission.ErrDenied
	}
	if action.Type == "navigate" || action.Type == "history" {
		t.clearReferences()
	}
	message := map[string]any{"type": "act", "action": action}
	if present {
		message["present"] = true
	}
	return t.request(ctx, message, "action_complete")
}
func (t *webSocketTab) Handoff(ctx context.Context) error {
	t.clearReferences()
	_, err := t.request(ctx, map[string]any{"type": "handoff"}, "handoff_complete")
	return err
}
func (t *webSocketTab) ExtensionInventory(ctx context.Context) (AttachedExtensionInventory, error) {
	msg, err := t.request(ctx, map[string]any{"type": "extension_inventory"}, "extension_inventory")
	if err != nil {
		return AttachedExtensionInventory{}, err
	}
	if msg.ObservedAt.IsZero() {
		return AttachedExtensionInventory{}, errors.New("selected-tab extension inventory omitted its observation time")
	}
	entries := make([]sessionpermission.ExtensionInventoryEntry, 0, len(msg.Extensions))
	for _, item := range msg.Extensions {
		entries = append(entries, sessionpermission.ExtensionInventoryEntry{ID: item.ID, Name: item.Name, Version: item.Version, Enabled: item.Enabled, Permissions: item.Permissions, HostPermissions: item.HostPermissions, PermissionEvidence: item.PermissionEvidence})
	}
	return AttachedExtensionInventory{ObservedAt: msg.ObservedAt, Extensions: entries}, nil
}
func (t *webSocketTab) Close() error {
	return t.closeWithTab(false)
}

// CloseTab asks the extension to close the exact dedicated agent tab after
// ending the lease. Only an explicit owner close uses this; expiry and normal
// revocations leave the tab in the extension's retained pool.
func (t *webSocketTab) CloseTab() error {
	return t.closeWithTab(true)
}

func (t *webSocketTab) closeWithTab(closeTab bool) error {
	t.writeMu.Lock()
	t.revoked.Store(true)
	message := map[string]any{"type": "revoke"}
	if closeTab {
		message["close_tab"] = true
	}
	_ = t.conn.WriteJSON(message)
	t.writeMu.Unlock()
	return t.conn.Close()
}
func (t *webSocketTab) Done() <-chan struct{} { return t.done }
func (t *webSocketTab) Revoked() bool         { return t.revoked.Load() }

// ArticleObservation contains visible, attributed text only. No surrounding
// page, form data, hidden markup, session credentials or image is needed.
type ArticleObservation struct {
	Author    string `json:"author,omitempty"`
	Published string `json:"published_at,omitempty"`
	Body      string `json:"body,omitempty"`
	Omitted   int    `json:"omitted,omitempty"`
	Issue     string `json:"issue,omitempty"`
}

func (t *webSocketTab) ObserveArticle(ctx context.Context, expected string) (TabObservation, error) {
	msg, err := t.request(ctx, map[string]any{"type": "observe_article", "article_url": expected}, "observed")
	if err != nil {
		return TabObservation{}, err
	}
	return msg.SelectedTab, nil
}

type TabObservation struct {
	Article       *ArticleObservation               `json:"article,omitempty"`
	PreviewSource string                            `json:"preview_source,omitempty"`
	URL           string                            `json:"url"`
	Title         string                            `json:"title"`
	Text          string                            `json:"text,omitempty"`
	Screenshot    *driver.CaptureScreenshotResponse `json:"screenshot,omitempty"`
}

func validateSelectedTabScreenshot(screenshot *driver.CaptureScreenshotResponse) error {
	if screenshot == nil {
		return nil
	}
	_, err := decodeSelectedTabScreenshot(screenshot)
	return err
}

func decodeSelectedTabScreenshot(screenshot *driver.CaptureScreenshotResponse) ([]byte, error) {
	if screenshot == nil {
		return nil, errors.New("missing screenshot")
	}
	if screenshot.MediaType != "image/jpeg" || screenshot.Width < 1 || screenshot.Height < 1 ||
		screenshot.Width > 1600 || screenshot.Height > 1600 || screenshot.CapturedAt == "" {
		return nil, errors.New("selected-tab screenshot metadata is invalid")
	}
	if _, err := time.Parse(time.RFC3339Nano, screenshot.CapturedAt); err != nil {
		return nil, errors.New("selected-tab screenshot timestamp is invalid")
	}
	data, err := base64.StdEncoding.DecodeString(screenshot.Data)
	if err != nil || len(data) < 4 || len(data) > selectedTabMaxScreenshotBytes ||
		data[0] != 0xff || data[1] != 0xd8 || data[len(data)-2] != 0xff || data[len(data)-1] != 0xd9 {
		return nil, errors.New("selected-tab screenshot data is invalid or exceeds the size limit")
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != screenshot.Width || config.Height != screenshot.Height {
		return nil, errors.New("selected-tab screenshot dimensions differ from the image")
	}
	return data, nil
}

type TabAction struct {
	EntryID        string `json:"entryId,omitempty"`
	ClearFirst     *bool  `json:"clear_first,omitempty"`
	Ref            string `json:"ref,omitempty"`
	ViewportWidth  int    `json:"viewport_width,omitempty"`
	ViewportHeight int    `json:"viewport_height,omitempty"`
	X              int32  `json:"x"`
	Y              int32  `json:"y"`
	X2             *int32 `json:"x2,omitempty"`
	Y2             *int32 `json:"y2,omitempty"`
	ClickCount     int    `json:"click_count,omitempty"`
	DeltaX         int32  `json:"delta_x,omitempty"`
	DeltaY         int32  `json:"delta_y,omitempty"`
	Type           string `json:"type"`
	URL            string `json:"url,omitempty"`
	Selector       string `json:"selector,omitempty"`
	Value          string `json:"value,omitempty"`
}

type PairRequest struct {
	confirmDocument                                                func(string, string, string) error
	SessionID, LeaseID, OwnerID, CallerID                          string
	PermissionRef, PairingNonce, TabID, URL, Title, ConsentReceipt string
	Profile                                                        sessionpermission.Profile
	LeaseReceipt                                                   string
}

type PairTabRequest struct {
	PairingCode string `json:"pairing_code"`
	Tab         struct {
		ID    int64  `json:"id"`
		URL   string `json:"url"`
		Title string `json:"title,omitempty"`
	} `json:"tab"`
}

type PairGrant struct {
	SessionID         string        `json:"session_id"`
	WebSocketURL      string        `json:"websocket_url"`
	LeaseReceipt      string        `json:"lease_receipt"`
	PermissionProfile BridgeProfile `json:"permission_profile"`
	ExpiresAt         time.Time     `json:"expires_at"`
	EvidenceWarning   string        `json:"evidence_warning,omitempty"`
}

// BridgeProfile exposes only client-side selected-tab checks. Sensitive
// credential IDs, grant material, budgets, and internal profile IDs stay in Device Control.
type BridgeProfile struct {
	Effect          string   `json:"effect"`
	URLAllow        []string `json:"url_allow,omitempty"`
	URLDeny         []string `json:"url_deny,omitempty"`
	ExtensionIDs    []string `json:"extension_ids,omitempty"`
	View            bool     `json:"view"`
	Control         bool     `json:"control"`
	ExtensionAccess bool     `json:"extension_access"`
}

func randomBridgeToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func bridgeDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (b *Broker) SetSelectedTabBridge(bridge SelectedTabBridge) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bridge = bridge
}

func (b *Broker) SetTabConsentIssuer(issuer TabConsentIssuer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tabConsentIssuer = issuer
}

func tabShareExpiry(e *entry, now time.Time) time.Time {
	// Existing-tab shares and dedicated agent tabs share the same eight-hour
	// ceiling. The run's browser budget and credential lifetime can still
	// shorten the lease; an expired run credential must never leave a live
	// preview loop behind.
	expiry := now.Add(8 * time.Hour)
	if e.profile.MaxDuration > 0 {
		if deadline := e.openedAt.Add(e.profile.MaxDuration); deadline.Before(expiry) {
			expiry = deadline
		}
	}
	if !e.tokenExpiresAt.IsZero() && e.tokenExpiresAt.Before(expiry) {
		expiry = e.tokenExpiresAt
	}
	return expiry
}

// PairSelectedTab consumes a one-time code and binds the verified tab to the run.
func (b *Broker) PairSelectedTab(ctx context.Context, req PairTabRequest, socketURL string) (PairGrant, error) {
	if req.PairingCode == "" || req.Tab.ID <= 0 || req.Tab.URL == "" {
		return PairGrant{}, errors.New("pairing code and selected tab URL are required")
	}
	if len(req.PairingCode) > 128 || len(req.Tab.URL) > 8192 || len(req.Tab.Title) > 2048 {
		return PairGrant{}, errors.New("selected-tab pairing fields exceed their size limits")
	}
	parsed, err := url.ParseRequestURI(req.Tab.URL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
		return PairGrant{}, errors.New("selected tab URL must be an HTTP or HTTPS URL without credentials")
	}
	callerID, _ := b.caller.BrowserCallerID(ctx)
	codeHash := bridgeDigest(req.PairingCode)
	b.mu.Lock()
	var e *entry
	for _, candidate := range b.entries {
		if candidate.pairingCodeHash == codeHash && candidate.pairingExpires.After(time.Now()) && !candidate.pairingConsumed && !candidate.revoking.Load() {
			e = candidate
			break
		}
	}
	if e == nil {
		b.mu.Unlock()
		return PairGrant{}, errors.New("pairing code is invalid, expired, or already used")
	}
	// The one-time code is the extension's authentication material. If an
	// authenticated Device Control client context is also present, require it to match.
	if callerID != "" && callerID != e.callerID {
		b.mu.Unlock()
		return PairGrant{}, errors.New("pairing code belongs to a different trusted caller")
	}
	callerID = e.callerID
	e.pairingConsumed = true
	bridge := b.bridge
	consentIssuer := b.tabConsentIssuer
	b.mu.Unlock()
	if err := b.lockEntry(ctx, e); err != nil {
		return PairGrant{}, err
	}
	defer e.opMu.Unlock()
	ctx = WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt)
	ctx = context.WithValue(ctx, selectedTabRequest{}, true)
	if bridge == nil {
		return PairGrant{}, errors.New("selected-tab bridge owner unavailable")
	}
	if consentIssuer == nil {
		return PairGrant{}, errors.New("selected-tab consent owner unavailable; pairing fails closed")
	}
	if _, ok := consentIssuer.(TabConsentRevoker); !ok {
		return PairGrant{}, errors.New("selected-tab consent revoker unavailable; pairing fails closed")
	}
	if strings.TrimSpace(e.runID) == "" {
		return PairGrant{}, errors.New("trusted Agent Manager run id unavailable for consent revocation")
	}
	if e.profile.ProfileMode != "user_attached" || e.backend != string(sessionpermission.BackendUserAttached) {
		return PairGrant{}, sessionpermission.ErrDenied
	}
	if !e.profile.AllowsURL(req.Tab.URL) {
		return PairGrant{}, sessionpermission.ErrDenied
	}
	expiry := tabShareExpiry(e, time.Now())
	if !expiry.After(time.Now()) {
		return PairGrant{}, sessionpermission.ErrDenied
	}
	consentReceipt, err := consentIssuer.IssueBrowserTabConsent(ctx, TabConsentRequest{DedicatedAgentTab: e.dedicatedAgentTab, CallerID: callerID, GrantReceipt: e.grantReceipt, SessionID: e.sessionID, LeaseID: e.leaseID, OwnerID: e.ownerID, PermissionRef: e.permissionRef, TabID: fmt.Sprint(req.Tab.ID), URL: req.Tab.URL, PairingNonce: e.pairingNonce, ExpiresAt: expiry})
	if err != nil || consentReceipt == "" {
		if err == nil {
			err = errors.New("consent owner returned an empty receipt")
		}
		return PairGrant{}, fmt.Errorf("issue selected-tab consent: %w", err)
	}
	// Consent issuance is an external owner call. Its response must not revive
	// a grant whose bounded tab/session lifetime elapsed while that call ran.
	if e.revoking.Load() {
		return PairGrant{}, errors.New("selected-tab consent was revoked before pairing completed")
	}
	if !time.Now().Before(expiry) {
		return PairGrant{}, errors.New("selected-tab consent expired before pairing completed")
	}
	openReq := sessionpermission.OpenRequest{OwnerID: e.ownerID, CallerID: e.callerID, Backend: sessionpermission.BackendUserAttached, ProfileID: e.permissionRef, InitialURL: req.Tab.URL, GrantReceipt: e.grantReceipt, TabID: fmt.Sprint(req.Tab.ID), ConsentReceipt: consentReceipt}
	if err := openReq.Validate(e.profile); err != nil {
		return PairGrant{}, err
	}
	if err := b.openAuthorizer.AuthorizeOpen(ctx, openReq); err != nil {
		return PairGrant{}, fmt.Errorf("authorize selected-tab attachment: %w", err)
	}
	action := sessionpermission.ActionRequest{SessionID: e.sessionID, LeaseID: e.leaseID, OwnerID: e.ownerID, CallerID: callerID, Kind: "attach", CurrentURL: req.Tab.URL, TabID: fmt.Sprint(req.Tab.ID), ConsentReceipt: consentReceipt}
	if err := b.authorize(ctx, e, action); err != nil {
		return PairGrant{}, err
	}
	// Open admission and live policy verification can also cross the consent
	// deadline. Recheck immediately before minting socket authority.
	if e.revoking.Load() {
		return PairGrant{}, errors.New("selected-tab consent was revoked before pairing completed")
	}
	if !time.Now().Before(expiry) {
		return PairGrant{}, errors.New("selected-tab consent expired before pairing completed")
	}
	ticket, err := randomBridgeToken()
	if err != nil {
		return PairGrant{}, err
	}
	b.mu.Lock()
	if b.entries[e.sessionID] != e || e.closed || e.revoking.Load() {
		b.mu.Unlock()
		return PairGrant{}, ErrSessionNotOwned
	}
	e.tabID, e.tabURL, e.tabTitle, e.consentReceipt = fmt.Sprint(req.Tab.ID), req.Tab.URL, req.Tab.Title, consentReceipt
	e.socketTicketHash, e.socketTicketExpiry = bridgeDigest(ticket), expiry
	e.leaseReceipt, e.leaseCaller = randomLeaseReceipt(), callerID
	b.mu.Unlock()
	b.scheduleSocketExpiry(e, expiry)
	log.Printf("selected_tab_paired dedicated=%t lifetime_seconds=%d", e.dedicatedAgentTab, time.Until(expiry).Round(time.Second)/time.Second)
	wsURL, err := makeWebSocketURL(socketURL, ticket)
	if err != nil {
		return PairGrant{}, err
	}
	evidenceWarning := ""
	if err := b.recordSessionEvidence(ctx, e, "opened"); err != nil {
		evidenceWarning = bridgeEvidenceWarning
	}
	if err := b.recordActionEvidence(ctx, e, "attach", "allowed"); err != nil {
		evidenceWarning = bridgeEvidenceWarning
	}
	extensionIDs := make([]string, 0, len(e.profile.ExtensionPermissions))
	for id := range e.profile.ExtensionPermissions {
		extensionIDs = append(extensionIDs, id)
	}
	sort.Strings(extensionIDs)
	bridgeProfile := BridgeProfile{Effect: string(e.profile.Effect), URLAllow: append([]string(nil), e.profile.URLAllow...), URLDeny: append([]string(nil), e.profile.URLDeny...), ExtensionIDs: extensionIDs, View: e.profile.View, Control: e.profile.Control, ExtensionAccess: e.profile.ExtensionAccess}
	return PairGrant{SessionID: e.sessionID, WebSocketURL: wsURL, LeaseReceipt: e.leaseReceipt, PermissionProfile: bridgeProfile, ExpiresAt: expiry, EvidenceWarning: evidenceWarning}, nil
}

func randomLeaseReceipt() string {
	value, err := randomBridgeToken()
	if err != nil {
		return uuid.NewString()
	}
	return value
}

func makeWebSocketURL(raw, ticket string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid bridge service origin")
	}
	if u.Scheme == "http" {
		u.Scheme = "ws"
	} else {
		u.Scheme = "wss"
	}
	// The extension pairs at /api/v1/browser/bridge/pair on a bare origin.
	// Preserve existing deployments that already configure an API base path.
	base := strings.TrimRight(u.Path, "/")
	if base == "" {
		base = "/api/v1"
	}
	u.Path = base + "/browser/bridge/socket"
	q := u.Query()
	q.Set("ticket", ticket)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Both the operator and delegated sessions use the same extension protocol.
// A successful upgrade is not authority to send input. Each owner rechecks
// its grant before accepting a connection, including on reconnect.
func attachSelectedTab(w http.ResponseWriter, r *http.Request, extensionOrigin string, bridge SelectedTabBridge, request PairRequest) (*websocket.Conn, AttachedTab, error) {
	upgrader := websocket.Upgrader{Subprotocols: []string{bridgeSubprotocol}, CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return false
		}
		parsed, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if extensionOrigin != "" {
			return origin == extensionOrigin
		}
		return parsed.Host == r.Host && (parsed.Scheme == "https" || parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1")
	}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil, nil, err
	}
	if conn.Subprotocol() != bridgeSubprotocol {
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseProtocolError, "protocol required"))
		_ = conn.Close()
		return nil, nil, errors.New("protocol required")
	}
	attached, err := bridge.Attach(r.Context(), request, conn)
	if errors.Is(err, errReconnect) {
		_ = conn.WriteJSON(map[string]string{"type": "reconnect_required"})
		_ = conn.Close()
		return nil, nil, err
	}
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, mustJSON(map[string]string{"type": "lease_denied"}))
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, attached, nil
}

func (b *Broker) ConnectSelectedTab(w http.ResponseWriter, r *http.Request, extensionOrigin string) {
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		http.Error(w, "ticket required", http.StatusUnauthorized)
		return
	}
	hash := bridgeDigest(ticket)
	b.mu.Lock()
	var e *entry
	for _, candidate := range b.entries {
		if candidate.socketTicketHash == hash && candidate.socketTicketExpiry.After(time.Now()) && !candidate.socketConnected && !candidate.closed && !candidate.revoking.Load() {
			e = candidate
			break
		}
	}
	if e == nil {
		b.mu.Unlock()
		http.Error(w, "ticket invalid, expired, or used", http.StatusUnauthorized)
		return
	}
	e.socketConnected = true
	bridge := b.bridge
	request := PairRequest{SessionID: e.sessionID, LeaseID: e.leaseID, OwnerID: e.ownerID, CallerID: e.leaseCaller, PermissionRef: e.permissionRef, PairingNonce: e.pairingNonce, TabID: e.tabID, URL: e.tabURL, Title: e.tabTitle, ConsentReceipt: e.consentReceipt, Profile: e.profile, LeaseReceipt: e.leaseReceipt}
	if b.pairingEnabled {
		request.confirmDocument = func(tab, document, origin string) error { return b.confirmDocument(e, tab, document, origin) }
	}
	b.mu.Unlock()
	if bridge == nil {
		http.Error(w, "bridge owner unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, attached, err := attachSelectedTab(w, r, extensionOrigin, bridge, request)
	if err != nil {
		if !errors.Is(err, errReconnect) {
			b.clearSocketTicket(e)
		}
		return
	}
	e.opMu.Lock()
	b.mu.Lock()
	attachAllowed := b.entries[e.sessionID] == e && !e.closed && !e.revoking.Load() && time.Now().Before(e.socketTicketExpiry)
	if attachAllowed {
		e.attachedSocket, e.attachedTab = conn, attached
		go func() {
			<-attached.Done()
			b.mu.RLock()
			consentWasAlreadyRevoked := e.closed
			b.mu.RUnlock()
			if attached.Revoked() && !consentWasAlreadyRevoked {
				e.revoking.Store(true)
				e.operatorActivity.Reset()
			}
			e.opMu.Lock()
			b.mu.Lock()
			if b.entries[e.sessionID] == e && e.attachedTab == attached {
				e.attachedSocket, e.attachedTab = nil, nil
				e.socketConnected = false
				if attached.Revoked() {
					e.closed = true
					delete(b.entries, e.sessionID)
				}
			}
			b.mu.Unlock()
			b.RevokeStreamCookie(e.sessionID)
			e.opMu.Unlock()
			if attached.Revoked() && !consentWasAlreadyRevoked {
				b.revokeTabConsent(e)
			}
		}()
	} else if b.entries[e.sessionID] == e {
		e.socketConnected = false
		e.socketTicketHash = ""
	}
	b.mu.Unlock()
	// Serialize the acknowledgement with the first scope check or action.
	// A client can act immediately after receiving lease_accepted.
	if tab, ok := attached.(*webSocketTab); ok && attachAllowed {
		if err := tab.acceptLease(); err != nil {
			_ = conn.Close()
		}
	}
	e.opMu.Unlock()
	if !attachAllowed {
		_ = attached.Close()
		_ = conn.Close()
	}
}

func (b *Broker) scheduleSocketExpiry(e *entry, expiry time.Time) {
	delay := time.Until(expiry)
	if delay < 0 {
		delay = 0
	}
	time.AfterFunc(delay, func() {
		b.mu.Lock()
		var conn *websocket.Conn
		var tab AttachedTab
		expired := false
		if b.entries[e.sessionID] == e && !time.Now().Before(expiry) {
			e.revoking.Store(true)
			e.operatorActivity.Reset()
			e.closed = true
			e.closedAt = time.Now().UTC()
			conn, tab = e.attachedSocket, e.attachedTab
			delete(b.entries, e.sessionID)
			expired = true
		}
		b.mu.Unlock()
		if tab != nil {
			_ = tab.Close()
		} else if conn != nil {
			_ = conn.Close()
		}
		if expired {
			b.RevokeStreamCookie(e.sessionID)
		}
	})
}

func (b *Broker) expireSelectedTabEntry(e *entry) {
	b.mu.Lock()
	var conn *websocket.Conn
	var tab AttachedTab
	expired := false
	if b.entries[e.sessionID] == e && !e.closed {
		e.revoking.Store(true)
		e.operatorActivity.Reset()
		e.closed = true
		e.closedAt = time.Now().UTC()
		conn, tab = e.attachedSocket, e.attachedTab
		delete(b.entries, e.sessionID)
		expired = true
	}
	b.mu.Unlock()
	if tab != nil {
		_ = tab.Close()
	} else if conn != nil {
		_ = conn.Close()
	}
	if expired {
		b.RevokeStreamCookie(e.sessionID)
	}
}

func (b *Broker) clearSocketTicket(e *entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries[e.sessionID] == e {
		e.socketConnected = false
		e.socketTicketHash = ""
	}
}
func mustJSON(value any) []byte { data, _ := json.Marshal(value); return data }

func bridgeAction(instruction contracts.CompiledInstruction) (TabAction, string, error) {
	if instruction.Action == nil {
		return TabAction{}, "", errors.New("instruction.action is required")
	}
	if nav := instruction.Action.GetNavigate(); nav != nil {
		if nav.GetUrl() == "" {
			return TabAction{}, "", errors.New("navigation URL is required")
		}
		return TabAction{Type: "navigate", URL: nav.GetUrl()}, nav.GetUrl(), nil
	}
	if scroll := instruction.Action.GetScroll(); scroll != nil {
		x, y, dx, dy := scroll.GetX(), scroll.GetY(), scroll.GetDeltaX(), scroll.GetDeltaY()
		if scroll.GetSelector() != "" || !browserinteraction.ValidScroll(x, y, dx, dy) {
			return TabAction{}, "", errors.New("selected-tab scroll requires bounded coordinates and a nonzero bounded delta")
		}
		return TabAction{Type: "scroll", X: x, Y: y, DeltaX: dx, DeltaY: dy}, "", nil
	}
	if click := instruction.Action.GetClick(); click != nil {
		if click.GetSelector() == "" {
			return TabAction{}, "", errors.New("click selector is required")
		}
		return bridgeTarget("click", click.GetSelector(), "")
	}
	if input := instruction.Action.GetInput(); input != nil {
		if input.GetSelector() == "" || input.GetIsSensitive() {
			return TabAction{}, "", errors.New("selected-tab bridge rejects sensitive or unscoped input")
		}
		action, target, err := bridgeTarget("type", input.GetSelector(), input.GetValue())
		action.ClearFirst = input.ClearFirst
		return action, target, err
	}
	if hover := instruction.Action.GetHover(); hover != nil {
		return bridgeTarget("hover", hover.GetSelector(), "")
	}
	if focus := instruction.Action.GetFocus(); focus != nil {
		return bridgeTarget("focus", focus.GetSelector(), "")
	}
	if keyboard := instruction.Action.GetKeyboard(); keyboard != nil {
		key := keyboard.GetKey()
		if key == "" || len(key) > 32 || len(keyboard.GetModifiers()) != 0 {
			return TabAction{}, "", errors.New("selected-tab keyboard action supports one plain key")
		}
		return TabAction{Type: "press_key", Value: key}, "", nil
	}
	return TabAction{}, "", errors.New("selected-tab action is unsupported")
}

func bridgeTarget(kind, selector, value string) (TabAction, string, error) {
	target := TabAction{Type: kind, Value: value}
	if ref, ok := strings.CutPrefix(selector, "@bas-ref:"); ok {
		if !browserinteraction.ValidReference(ref) {
			return TabAction{}, "", sessionpermission.ErrDenied
		}
		target.Ref = ref
	} else {
		if strings.TrimSpace(selector) == "" || strings.HasPrefix(strings.TrimSpace(selector), "@bas-") || len(selector) > 2048 {
			return TabAction{}, "", sessionpermission.ErrDenied
		}
		target.Selector = selector
	}
	return target, "", nil
}
