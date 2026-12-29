package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	"web-console/internal/dbx"
)

const chromeHostsPath = "/api/v1/browser/hosts"

// chromePresenceGrace keeps a registered host "online" between polls: the MV3
// service worker suspends and its alarm wakes it roughly once a minute.
const chromePresenceGrace = 90 * time.Second
const chromeExtensionOrigin = "chrome-extension://" + browserextension.DeviceControlExtensionID

// Only the extension's receipt digest survives restart. A registration routes
// requests, never grants browser access. Device Control and Agent Manager still issue and
// consume each one-time code and own the resulting tab lease.
const chromeHostSchema = `CREATE TABLE IF NOT EXISTS chrome_hosts (
 id TEXT PRIMARY KEY, owner_key TEXT NOT NULL, digest TEXT UNIQUE NOT NULL,
 registered_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS chrome_hosts_owner ON chrome_hosts(owner_key);`

// Only these popup preferences cross the host boundary. Chrome grants and
// registration state stay out of the preference protocol.
type chromePreferences struct {
	ShowPointer    bool `json:"showPointer"`
	CloseAgentTabs bool `json:"closeAgentTabs"`
	Background     bool `json:"background"`
}
type chromePreference struct {
	Key   string `json:"key"`
	Value *bool  `json:"value"`
}

func (p chromePreference) valid() bool {
	return p.Value != nil && (p.Key == "showPointer" || p.Key == "closeAgentTabs" || p.Key == "background")
}

var chromePopupActionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type chromePopupCommand struct {
	Action string `json:"action"`
}

type chromePopupAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Return only the display fields and opaque action IDs. A popup receipt
// cannot pass arbitrary extension data, URLs or executable controls.
type chromePopupState struct {
	Title   string              `json:"title"`
	Message *string             `json:"message"`
	Actions []chromePopupAction `json:"actions"`
}

func (p chromePopupState) valid() bool {
	if strings.TrimSpace(p.Title) == "" || len(p.Title) > 256 || p.Message == nil || len(*p.Message) > 1024 || p.Actions == nil || len(p.Actions) > 32 {
		return false
	}
	seen := make(map[string]bool)
	for _, a := range p.Actions {
		if !chromePopupActionID.MatchString(a.ID) || seen[a.ID] || strings.TrimSpace(a.Label) == "" || len(a.Label) > 256 {
			return false
		}
		seen[a.ID] = true
	}
	return true
}

type chromeRequest struct {
	PopupCommand *chromePopupCommand `json:"popup_command,omitempty"`
	ExtensionID  string              `json:"extension_id,omitempty"`
	StopShareID  string              `json:"stop_share_id,omitempty"`
	Preference   *chromePreference   `json:"preference,omitempty"`
	panePairResponse
	RequestID    string `json:"request_id"`
	Destination  string `json:"destination"`
	TabID        int    `json:"tab_id,omitempty"`
	Pending      bool   `json:"pending,omitempty"`
	StudioID     string `json:"studio_id,omitempty"`
	StudioOrigin string `json:"studio_origin,omitempty"`
	StudioCode   string `json:"studio_code,omitempty"`
}
type chromeTabEntry struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Active  bool   `json:"active"`
	FavIcon string `json:"fav_icon,omitempty"`
}
type chromeTabList struct {
	owner   string
	host    string
	expires time.Time
	tabs    []chromeTabEntry
}
type chromeInventoryEntry struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
}

type chromeInventory struct {
	InventoryStatus string                 `json:"inventory_status,omitempty"`
	Inventory       []chromeInventoryEntry `json:"extension_inventory,omitempty"`
}

func (i chromeInventory) valid(version string) bool {
	switch i.InventoryStatus {
	case "":
		return len(i.Inventory) == 0 // Legacy bridge
	case "partial":
		// Without management permission only responding workers are observable.
		if slices.ContainsFunc(i.Inventory, func(entry chromeInventoryEntry) bool { return !entry.Enabled }) {
			return false
		}
	case "complete":
	default:
		return false
	}
	seen := make(map[string]bool)
	for _, entry := range i.Inventory {
		if seen[entry.ID] || browserextension.ValidateVersion(entry.Version) != nil {
			return false
		}
		if !slices.Contains(browserextension.InHouseExtensionIDs(), entry.ID) {
			return false
		}
		if entry.ID == browserextension.DeviceControlExtensionID && (!entry.Enabled || entry.Version != version) {
			return false
		}
		seen[entry.ID] = true
	}
	return seen[browserextension.DeviceControlExtensionID]
}

type chromeHostExtension struct {
	chromeInventory
	StudioID     string             `json:"-"`
	Preferences  *chromePreferences `json:"preferences,omitempty"`
	Version      string             `json:"version,omitempty"`
	Protocols    []string           `json:"protocols,omitempty"`
	Capabilities []string           `json:"capabilities,omitempty"`
}
type chromeOwnerCommand struct {
	inlinePopup  bool
	resumeStudio string
	handoffKey   string
	handoffUntil time.Time
	destination  string
	hostID       string
	accepted     bool
	finished     bool
	result       chromeCommandResult
	notify       chan struct{}
}
type chromeCommandResult struct {
	popupState    *chromePopupState
	status        string
	reason        string
	extension     chromeHostExtension
	compatibility browserextension.CompatibilityAssessment
}

const defaultChromeReloadTimeout = 15 * time.Second

func catalogBridgeVersion() string {
	for _, extension := range browserextension.InHouseExtensions {
		if extension.Scenario == "device-control" {
			return extension.Version
		}
	}
	return ""
}

var chromeExtensionRequirement = browserextension.CompatibilityRequirement{
	RecommendedVersion:   catalogBridgeVersion(),
	ProtocolVersions:     []string{browserextension.ProtocolVersion1},
	RequiredCapabilities: []string{"host-poll"},
}

func newChromeCommandID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func validChromeTokenList(values []string) ([]string, bool) {
	if len(values) > 64 {
		return nil, false
	}
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || len(value) > 64 {
			return nil, false
		}
		for _, char := range value {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' && char != '_' && char != '.' {
				return nil, false
			}
		}
		out = append(out, value)
	}
	return out, true
}

func normalizeChromeHostExtension(version string, protocols, capabilities []string) (chromeHostExtension, bool) {
	version = strings.TrimSpace(version)
	if len(version) > 32 {
		return chromeHostExtension{}, false
	}
	normalizedProtocols, ok := validChromeTokenList(protocols)
	if !ok {
		return chromeHostExtension{}, false
	}
	normalizedCapabilities, ok := validChromeTokenList(capabilities)
	if !ok {
		return chromeHostExtension{}, false
	}
	return chromeHostExtension{Version: version, Protocols: normalizedProtocols, Capabilities: normalizedCapabilities}, true
}

func (meta chromeHostExtension) reported() bool {
	return meta.Version != "" || len(meta.Protocols) > 0 || len(meta.Capabilities) > 0
}

func assessChromeExtension(meta chromeHostExtension) browserextension.CompatibilityAssessment {
	if meta.Version == "" {
		// Early protocol-v1 copies did not report host metadata. They still
		// share protocol 1 and must not be flagged as incompatible.
		return browserextension.CompatibilityAssessment{Status: browserextension.CompatibilityCompatible}
	}
	assessment, err := browserextension.Assess(chromeExtensionRequirement, browserextension.InstalledExtension{
		Version: meta.Version, ProtocolVersions: meta.Protocols, Capabilities: meta.Capabilities,
	})
	if err != nil {
		return browserextension.CompatibilityAssessment{Status: browserextension.CompatibilityUpdateRequired, Reason: "extension reported invalid compatibility metadata"}
	}
	return assessment
}

type chromeOffer struct {
	owner   string
	expires time.Time
}
type chromePending struct {
	owner   string
	host    string
	expires time.Time
}
type chromeHosts struct {
	shared         map[string]chromePending
	db             dbx.Handle
	mu             sync.Mutex
	offers         map[string]chromeOffer
	listeners      map[string]chan chromeRequest
	agentListeners map[string]chan chromeRequest
	popupListeners map[string]chan chromeRequest
	ready          map[string]string
	launching      map[string]bool
	access         map[string]chromeAccess
	returns        map[string]chromeReturn
	pending        map[string]chromePending
	tabLists       map[string]chromeTabList
	pollChanged    chan struct{}
	lastSeen       map[string]time.Time
	agentTabsSeen  map[string]bool
	queued         map[string]chromeRequest
	hub            *ConversationHub
	hosts          map[string]chromeHostExtension
	commands       map[string]*chromeOwnerCommand
	reloadTimeout  time.Duration
	sharing        *chromeSharing
}

func newChromeHosts(db dbx.Handle) *chromeHosts {
	return &chromeHosts{
		shared: make(map[string]chromePending),
		db:     db, offers: make(map[string]chromeOffer),
		popupListeners: make(map[string]chan chromeRequest),
		listeners:      make(map[string]chan chromeRequest), agentListeners: make(map[string]chan chromeRequest),
		ready: make(map[string]string), launching: make(map[string]bool), access: make(map[string]chromeAccess), returns: make(map[string]chromeReturn),
		pending: make(map[string]chromePending), hosts: make(map[string]chromeHostExtension), commands: make(map[string]*chromeOwnerCommand),
		tabLists:      make(map[string]chromeTabList),
		lastSeen:      make(map[string]time.Time),
		agentTabsSeen: make(map[string]bool),
		queued:        make(map[string]chromeRequest),
		reloadTimeout: defaultChromeReloadTimeout,
		sharing:       newChromeSharing(),
	}
}
func chromeDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Chrome host control is not human-gated: the owner's verified agents may
// register, reload and drive the browser for that owner, just as the owner can.
// Same-origin and the web-console capability checks still apply, and an
// unverified caller is rejected.
func chromeOwner(r *http.Request) string {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !validChromeOwner(p) || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return ""
	}
	capability := "web-console:read"
	if r.Method == http.MethodPost {
		if !webSocketSameOrigin(r) {
			return ""
		}
		capability = "web-console:write"
	}
	if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
		return ""
	}
	return chromeDigest(p.OwnerSubject())
}

func validChromeOwner(p identity.Principal) bool {
	if !p.Verified || p.OwnerSubject() == "" {
		return false
	}
	if p.Kind == identity.ActorAgent {
		return true
	}
	return validPaneHuman(p)
}

// The extension checks a pinned loopback origin with an opaque routing
// token. Neither registrations nor selected-tab reminders carry a grant.
type chromeRoute struct {
	API   string `json:"api"`
	Token string `json:"token"`
}

func newChromeRoute() *chromeRoute {
	port, err := strconv.ParseUint(os.Getenv("API_PORT"), 10, 16)
	if err != nil || port == 0 {
		return nil
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil
	}
	return &chromeRoute{API: "http://127.0.0.1:" + strconv.Itoa(int(port)), Token: hex.EncodeToString(key[:])}
}

func (h *chromeHosts) offer(r *http.Request, expires time.Time) (string, string) {
	owner := chromeOwner(r)
	if owner == "" || !localOperatorTransport(r) {
		return "", ""
	}
	route := newChromeRoute()
	if route == nil {
		return "", ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for k, v := range h.offers {
		if !v.expires.After(now) {
			delete(h.offers, k)
		}
	}
	if len(h.offers) >= 128 {
		return "", ""
	}
	h.offers[chromeDigest(route.Token)] = chromeOffer{owner, expires}
	return route.Token, route.API
}

// Mount and local workspace authorization share this list. Extension callbacks
// can use the same path with a different method and must keep their own proof.
var chromeConsoleRoutes = []struct{ method, path string }{
	{http.MethodGet, chromeHostsPath},
	{http.MethodGet, chromeHostsPath + "/pending"},
	{http.MethodGet, chromeHostsPath + "/tabs"},
	{http.MethodPost, chromeHostsPath + "/request"},
	{http.MethodPost, chromeHostsPath + "/forget"},
	{http.MethodPost, chromeHostsPath + "/offer"},
	{http.MethodPost, chromeHostsPath + "/reload"},
	{http.MethodPost, chromeHostsPath + "/preference"},
	{http.MethodPost, chromeHostsPath + "/open-extension"},
	{http.MethodPost, chromeHostsPath + "/share-target"},
}

func isChromeConsoleRoute(method, path string) bool {
	for _, route := range chromeConsoleRoutes {
		if route.method == method && route.path == path {
			return true
		}
	}
	return false
}

func (h *chromeHosts) mount(router *mux.Router, resolver *webConsoleBrowserPaneReceiptResolver) {
	for _, route := range chromeConsoleRoutes {
		router.HandleFunc(route.path, h.console(resolver)).Methods(route.method)
	}
	router.HandleFunc(chromeHostsPath+"/agent", h.agent(resolver)).Methods(http.MethodPost)
	router.HandleFunc(chromeHostsPath+"/agent", h.agentStatus(resolver)).Methods(http.MethodGet)
	router.HandleFunc(chromeHostsPath+"/return", h.collectReturn(resolver)).Methods(http.MethodPost)
	router.HandleFunc(chromeHostsPath+"/access", h.conversationAccess(resolver)).Methods(http.MethodPost)
	for _, path := range []string{"/register", "/poll", "/unregister", "/ready", "/pending", "/ack", "/tabs"} {
		router.HandleFunc(chromeHostsPath+path, h.extension).Methods(http.MethodPost)
	}
}

func decodeChromeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeChromeBodyLimit(w, r, v, 4096)
}

// Host tab reports carry a per-tab favicon, so they need a larger body budget
// than the small console/extension control messages.
const chromeTabsBodyLimit = 512 << 10

func decodeChromeBodyLimit(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func (h *chromeHosts) console(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		owner := chromeOwner(r)
		if owner == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet {
			if r.URL.Path == chromeHostsPath+"/pending" {
				h.pendingStatus(w, r, owner)
				return
			}
			if r.URL.Path == chromeHostsPath+"/tabs" {
				h.tabListStatus(w, r, owner)
				return
			}
			h.list(w, r, owner)
			return
		}
		// Registration belongs to the host, independent of any agent run or tab.
		if r.URL.Path == chromeHostsPath+"/share-target" {
			h.offerSharedTab(w, r, owner)
			return
		}
		if r.URL.Path == chromeHostsPath+"/offer" {
			expires := time.Now().Add(5 * time.Minute)
			code, origin := h.offer(r, expires)
			if code == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			writeNoStoreJSON(w, http.StatusOK, map[string]any{"registration_code": code, "registration_origin": origin, "expires_at": expires})
			return
		}
		var body struct {
			PopupCommand *chromePopupCommand `json:"popup_command"`
			PaneHandle   string              `json:"pane_handle"`
			StudioID     string              `json:"studio_id"`
			ExtensionID  string              `json:"extension_id"`
			StopShareID  string              `json:"stop_share_id"`
			Host         string              `json:"host_id"`
			Preference   *chromePreference   `json:"preference"`
			Session      string              `json:"web_console_session_id"`
			Destination  string              `json:"destination"`
			TabID        int                 `json:"tab_id"`
		}
		if !decodeChromeBody(w, r, &body) {
			return
		}
		var id string
		if err := h.db.QueryRowContext(r.Context(), "SELECT id FROM chrome_hosts WHERE id=? AND owner_key=?", body.Host, owner).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.WriteHeader(404)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		if cmd := body.PopupCommand; cmd != nil && (r.URL.Path != chromeHostsPath+"/open-extension" || !chromePopupActionID.MatchString(cmd.Action) || (body.PaneHandle == "" && !validBrowserSessionSelector(body.StudioID))) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.StopShareID != "" {
			if _, err := hex.DecodeString(body.StopShareID); r.URL.Path != chromeHostsPath+"/reload" || len(body.StopShareID) != 32 || err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if r.URL.Path == chromeHostsPath+"/forget" {
			h.remove(w, r, id)
			return
		}
		isPreference := r.URL.Path == chromeHostsPath+"/preference"
		isPopup := r.URL.Path == chromeHostsPath+"/open-extension"
		if isPopup != (body.ExtensionID != "") || (!isPopup && (body.StudioID != "" || body.PaneHandle != "")) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if isPopup || isPreference || r.URL.Path == chromeHostsPath+"/reload" {
			destination := "reload-extension"
			if isPreference {
				if body.Preference == nil || !body.Preference.valid() {
					w.WriteHeader(400)
					return
				}
				destination = "preference"
			} else if body.Preference != nil {
				w.WriteHeader(400)
				return
			}
			if isPopup {
				destination = "open-extension"
				if body.PaneHandle != "" {
					// Agent-run panes expose only a short-lived alias. Resolve it
					// here without minting a receipt or changing the controller.
					if !validBrowserPaneHandle(body.PaneHandle) || body.StudioID != "" || resolver == nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					resolver.handlesMu.Lock()
					record, ok := resolver.handles[body.PaneHandle]
					resolver.handlesMu.Unlock()
					if !ok || chromeDigest(record.Owner) != owner || !record.Expires.After(time.Now()) ||
						record.Mode != "user_attached" || !validBrowserSessionSelector(record.SessionID) {
						writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "popup_target_changed"})
						return
					}
					body.StudioID = record.SessionID
				}
				if body.TabID != 0 || !slices.ContainsFunc(browserextension.InHouseExtensions, func(entry browserextension.BuiltInExtension) bool {
					return entry.ID == body.ExtensionID && entry.Popup
				}) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			if strings.TrimSpace(body.Session) != "" || strings.TrimSpace(body.Destination) != "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Owner commands require an acknowledgement. Reload also requires
			// a reconnect receipt. It carries no tab, session or pairing authority.
			requestID, err := newChromeCommandID()
			if err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			command := &chromeOwnerCommand{inlinePopup: body.PopupCommand != nil, hostID: id, destination: destination, notify: make(chan struct{}, 1)}
			h.mu.Lock()
			// The MV3 worker renews its long poll after each command. Wait for
			// that handoff without queueing a command against a stale lease.
			h.waitForHostPollLocked(r.Context(), id)
			if r.Context().Err() != nil {
				h.mu.Unlock()
				return
			}
			listener := h.listeners[id]
			if isPopup && h.popupListeners[id] != nil {
				if body.StudioID == "" {
					h.mu.Unlock()
					writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "popup_target_changed"})
					return
				}
				listener = h.popupListeners[id]
			}
			if isPreference && h.hosts[id].Preferences == nil {
				h.mu.Unlock()
				w.WriteHeader(409)
				return
			}
			if listener == nil {
				h.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "host_offline", "status": "offline", "message": "Chrome is not connected right now."})
				return
			}
			if isPopup && body.StudioID != "" && body.StudioID != h.hosts[id].StudioID {
				h.mu.Unlock()
				writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "popup_target_changed"})
				return
			}
			if isPopup && (!slices.Contains(h.hosts[id].Capabilities, "open-extension") ||
				(command.inlinePopup && !slices.Contains(h.hosts[id].Capabilities, "inline-popup")) ||
				(body.StudioID != "" && !slices.Contains(h.hosts[id].Capabilities, "open-shared-extension"))) {
				h.mu.Unlock()
				writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "extension_update_required", "message": "Update Device Control in Chrome to open popups."})
				return
			}
			// Only the host's authenticated live poll selects a share to resume.
			// A browser client cannot nominate a session or carry forward an
			// earlier confirmation to stop a different share.
			if command.destination == "reload-extension" && slices.Contains(h.hosts[id].Capabilities, "reload-studio") {
				command.resumeStudio = h.hosts[id].StudioID
				body.StudioID = command.resumeStudio
				body.StopShareID = ""
			}
			h.commands[requestID] = command
			select {
			case listener <- chromeRequest{RequestID: requestID, Destination: destination, StudioID: body.StudioID, ExtensionID: body.ExtensionID, PopupCommand: body.PopupCommand, Preference: body.Preference, StopShareID: body.StopShareID}:
				// Each long poll carries one command. Retire it before another
				// caller can deliver into the buffer after the worker reads it.
				if h.listeners[id] == listener {
					delete(h.listeners, id)
					delete(h.agentListeners, id)
				}
				if h.popupListeners[id] == listener {
					delete(h.popupListeners, id)
				}
				h.mu.Unlock()
			default:
				delete(h.commands, requestID)
				h.mu.Unlock()
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			h.waitForCommand(w, r, requestID, command)
			return
		}
		if strings.TrimSpace(body.Session) == "" || (body.Destination != "new-tab" && body.Destination != "existing" && body.Destination != "google-cloud" && body.Destination != "agent-tab" && body.Destination != "share-tab" && body.Destination != "close-tab") {
			w.WriteHeader(400)
			return
		}
		if body.Destination == "close-tab" {
			if body.TabID <= 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			h.mu.Lock()
			online := h.listeners[id] != nil
			h.mu.Unlock()
			if !online {
				w.WriteHeader(http.StatusConflict)
				return
			}
			expiry := time.Now().Add(15 * time.Minute)
			h.queueOrDeliver(id, chromeRequest{Destination: body.Destination, RequestID: body.Session, TabID: body.TabID,
				panePairResponse: panePairResponse{ExpiresAt: expiry}})
			writeNoStoreJSON(w, http.StatusOK, map[string]any{"expires_at": expiry})
			return
		}
		if body.Destination == "share-tab" || body.Destination == "existing" {
			// An existing-tab request only needs the host to enumerate its open
			// tabs; a later share-tab carries the owner's exact choice. Neither
			// needs pairing material, so a remote owner is never stranded.
			if body.Destination == "share-tab" && body.TabID <= 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			expiry := time.Now().Add(15 * time.Minute)
			request := chromeRequest{Destination: body.Destination, RequestID: body.Session, TabID: body.TabID,
				panePairResponse: panePairResponse{ExpiresAt: expiry}}
			response := map[string]any{"expires_at": expiry}
			// The owner watches their own tab at once: mint the one-time studio
			// share and hand the extension the exact code and origin to pair it.
			// No agent run and no second permission are involved. When the mint
			// is unavailable the existing agent-ready request is unchanged.
			if body.Destination == "share-tab" {
				if invite, ok := h.sharing.invite(r.Context(), owner); ok {
					request.StudioID, request.StudioOrigin, request.StudioCode = invite.ID, invite.Origin, invite.Code
					response["studio_target_id"] = invite.ID
				}
			}
			h.queueOrDeliver(id, request)
			writeNoStoreJSON(w, http.StatusOK, response)
			return
		}
		h.mu.Lock()
		listener := h.listeners[id]
		agentTabs := body.Destination != "agent-tab" || h.agentListeners[id] != nil
		h.mu.Unlock()
		if listener == nil {
			w.WriteHeader(409)
			return
		}
		if !agentTabs {
			// A dedicated tab requires the standing extension opt-in. Never
			// fall back to an ordinary tab from this named destination.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"chrome_opt_in_required"}`)
			return
		}
		grant, pairErr := resolver.pairForHostRequest(r, body.Session, body.Host)
		if pairErr != nil {
			var failure *pairForHostFailure
			if errors.As(pairErr, &failure) && failure.code == "browser_run_not_active" {
				expiry := time.Now().Add(8 * time.Hour)
				h.mu.Lock()
				sent := false
				if ch := h.listeners[id]; ch == listener && ch != nil {
					select {
					case ch <- chromeRequest{
						panePairResponse: panePairResponse{ExpiresAt: expiry},
						RequestID:        body.Session,
						Destination:      body.Destination,
						Pending:          true,
					}:
						sent = true
					default:
					}
				}
				h.mu.Unlock()
				if !sent {
					w.WriteHeader(http.StatusConflict)
					return
				}
				writeNoStoreJSON(w, http.StatusOK, map[string]any{"pending": true, "expires_at": expiry})
				return
			}
			if errors.As(pairErr, &failure) {
				writeRequestCatalogError(w, r, "browser_pane.pair", failure.code, failure.message)
			} else {
				writeRequestCatalogError(w, r, "browser_pane.pair", "dependency_unavailable", "Browser pairing is unavailable")
			}
			return
		}
		// Only deliver to the currently listening instance. Forget and disconnect
		// remove its channel. Never spool pairing material to a database or log.
		h.mu.Lock()
		sent := false
		if ch := h.listeners[id]; ch != nil && grant.ExpiresAt.After(time.Now()) {
			select {
			case ch <- chromeRequest{panePairResponse: grant, RequestID: body.Session, Destination: body.Destination}:
				sent = true
			default:
			}
		}
		h.mu.Unlock()
		if !sent {
			w.WriteHeader(409)
			return
		}
		writeNoStoreJSON(w, 200, map[string]time.Time{"expires_at": grant.ExpiresAt})
	}
}

// Called with h.mu held. Always return with it held so the caller
// validates the latest target and capabilities before dispatch.
func (h *chromeHosts) waitForHostPollLocked(ctx context.Context, id string) {
	if h.listeners[id] != nil || h.popupListeners[id] != nil || time.Since(h.lastSeen[id]) >= chromePresenceGrace {
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for h.listeners[id] == nil && h.popupListeners[id] == nil {
		if h.pollChanged == nil {
			h.pollChanged = make(chan struct{})
		}
		changed := h.pollChanged
		h.mu.Unlock()
		select {
		case <-changed:
			h.mu.Lock()
		case <-ctx.Done():
			h.mu.Lock()
			return
		case <-timer.C:
			h.mu.Lock()
			return
		}
	}
}

func (h *chromeHosts) waitForCommand(w http.ResponseWriter, r *http.Request, requestID string, command *chromeOwnerCommand) {
	// Closing the phone menu after Chrome accepts a restart must not
	// discard the in-flight recovery key. The command timer still bounds it.
	cancelled := r.Context().Done()
	if command.resumeStudio != "" {
		cancelled = nil
	}
	timeout := h.reloadTimeout
	if timeout <= 0 {
		timeout = defaultChromeReloadTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		h.mu.Lock()
		finished, accepted, result := command.finished, command.accepted, command.result
		h.mu.Unlock()
		if finished {
			switch result.status {
			case "opened":
				response := map[string]any{"status": "opened"}
				if result.popupState != nil {
					response["popup_state"] = result.popupState
				}
				writeNoStoreJSON(w, http.StatusOK, response)
			case "saved":
				writeNoStoreJSON(w, 200, map[string]any{"preferences": result.extension.Preferences})
			case "resume_failed":
				writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "share_not_restored", "message": "Chrome reconnected without confirming the original share. Reconnect the tab."})
			case "reloaded":
				writeNoStoreJSON(w, http.StatusOK, map[string]any{
					"status": "reloaded", "share_restored": command.resumeStudio != "", "extension_version": result.extension.Version,
					"protocol_versions": result.extension.Protocols, "capabilities": result.extension.Capabilities,
					"compatibility": assessChromeExtension(result.extension),
				})
			case "refused":
				if command.destination == "open-extension" {
					if result.reason == "popup_target_changed" {
						writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": result.reason})
						return
					}
					writeNoStoreJSON(w, http.StatusConflict, map[string]string{"code": "popup_unavailable", "message": "Chrome could not open the extension popup."})
					return
				}
				if result.reason == "sharing" && command.destination == "reload-extension" {
					writeNoStoreJSON(w, http.StatusConflict, map[string]any{
						"code": "host_busy", "status": "refused", "reason": result.reason,
						"confirmation_id": requestID, "message": "Confirm stopping the current share to reload Chrome’s extension.",
					})
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": "host_busy", "status": "refused", "reason": result.reason,
					"message": "Chrome is sharing, recording or has a pending request. Finish it before reloading.",
				})
			default:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "host_offline", "status": "offline", "message": "Chrome disconnected before completing the command."})
			}
			return
		}
		select {
		case <-command.notify:
		case <-timer.C:
			h.mu.Lock()
			finished = command.finished
			accepted = command.accepted
			result = command.result
			if !finished {
				delete(h.commands, requestID)
			}
			h.mu.Unlock()
			if finished {
				continue
			}
			if accepted {
				writeNoStoreJSON(w, http.StatusAccepted, map[string]any{"status": "reconnecting"})
			} else {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusGatewayTimeout)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "extension_timeout", "status": "failed", "message": "Chrome did not acknowledge the command."})
			}
			return
		case <-cancelled:
			h.mu.Lock()
			delete(h.commands, requestID)
			h.mu.Unlock()
			return
		}
	}
}

func (h *chromeHosts) list(w http.ResponseWriter, r *http.Request, owner string) {
	rows, err := h.db.QueryContext(r.Context(), "SELECT id FROM chrome_hosts WHERE owner_key=? ORDER BY registered_at DESC,id", owner)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer rows.Close()
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "Host"
	}
	hosts := []map[string]any{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			w.WriteHeader(503)
			return
		}
		h.mu.Lock()
		// A host is online if it is long-polling now or was seen within the grace
		// window. Presence must not flap while the MV3 worker rests between polls.
		online := h.listeners[id] != nil || time.Since(h.lastSeen[id]) < chromePresenceGrace
		agentTabs := h.agentListeners[id] != nil || h.agentTabsSeen[id]
		meta, hasMeta := h.hosts[id]
		h.mu.Unlock()
		entry := map[string]any{"id": id, "label": "Chrome · " + hostname, "online": online, "agent_tabs": agentTabs}
		if hasMeta {
			entry["extension_version"] = meta.Version
			if online && meta.InventoryStatus != "" {
				entry["inventory_status"] = meta.InventoryStatus
				entry["extension_inventory"] = meta.Inventory
			}
			if meta.Preferences != nil {
				entry["preferences"] = meta.Preferences
			}
			entry["protocol_versions"] = meta.Protocols
			entry["capabilities"] = meta.Capabilities
			entry["compatibility"] = assessChromeExtension(meta)
		}
		hosts = append(hosts, entry)
	}
	if rows.Err() != nil {
		w.WriteHeader(503)
		return
	}
	writeNoStoreJSON(w, 200, map[string]any{"hosts": hosts})
}

func (h *chromeHosts) pendingStatus(w http.ResponseWriter, r *http.Request, owner string) {
	session := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if !validBrowserSessionSelector(session) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	entry, ok := h.pending[session]
	if ok && (entry.owner != owner || !entry.expires.After(time.Now())) {
		delete(h.pending, session)
		ok = false
	}
	h.mu.Unlock()
	if !ok {
		writeNoStoreJSON(w, http.StatusOK, map[string]any{"pending": false})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"pending": true, "expires_at": entry.expires})
}

// tabListStatus returns the owner's most recent existing-tab snapshot for a
// session so Web Console can show the real tabs without the extension popup.
func (h *chromeHosts) tabListStatus(w http.ResponseWriter, r *http.Request, owner string) {
	session := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if !validBrowserSessionSelector(session) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	entry, ok := h.tabLists[session]
	if ok && (entry.owner != owner || !entry.expires.After(time.Now())) {
		delete(h.tabLists, session)
		ok = false
	}
	h.mu.Unlock()
	if !ok {
		writeNoStoreJSON(w, http.StatusOK, map[string]any{"tabs": []chromeTabEntry{}})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"tabs": entry.tabs})
}

// queueOrDeliver hands a request to the host's live long poll, or stores the
// latest request for the host's next poll. A host between polls (MV3 worker
// asleep, or just after a server restart) must not fail an owner request.
func (h *chromeHosts) queueOrDeliver(id string, request chromeRequest) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch := h.listeners[id]; ch != nil {
		select {
		case ch <- request:
			return
		default:
		}
	}
	h.queued[id] = request
}

func (h *chromeHosts) remove(w http.ResponseWriter, r *http.Request, id string) {
	var removed []string
	h.mu.Lock()
	if _, err := h.db.ExecContext(r.Context(), "DELETE FROM chrome_hosts WHERE id=?", id); err != nil {
		h.mu.Unlock()
		w.WriteHeader(503)
		return
	}
	delete(h.ready, id)
	for session, entry := range h.returns {
		if entry.host == id {
			delete(h.returns, session)
			removed = append(removed, session)
		}
	}
	for session, entry := range h.pending {
		if entry.host == id {
			delete(h.pending, session)
		}
	}
	for session, entry := range h.tabLists {
		if entry.host == id {
			delete(h.tabLists, session)
		}
	}
	delete(h.lastSeen, id)
	delete(h.agentTabsSeen, id)
	delete(h.agentListeners, id)
	delete(h.hosts, id)
	for requestID, command := range h.commands {
		if command.hostID != id {
			continue
		}
		if !command.finished {
			command.finished = true
			command.result = chromeCommandResult{status: "offline"}
			select {
			case command.notify <- struct{}{}:
			default:
			}
		}
		delete(h.commands, requestID)
	}
	if ch := h.popupListeners[id]; ch != nil {
		delete(h.popupListeners, id)
		close(ch)
	}
	if ch := h.listeners[id]; ch != nil {
		delete(h.listeners, id)
		close(ch)
	}
	h.mu.Unlock()
	for _, session := range removed {
		h.accessChanged(session)
	}
	w.WriteHeader(204)
}

// Registration requires a local offer and explicit extension opt-in. A lost response can
// be retried with the same token, even after a server restart.
func (h *chromeHosts) activate(ctx context.Context, digest string, register bool) (string, error) {
	if offer, ok := h.offers[digest]; ok && register {
		if offer.expires.After(time.Now()) {
			var key [16]byte
			if _, err := rand.Read(key[:]); err != nil {
				return "", err
			}
			_, err := h.db.ExecContext(ctx, "INSERT INTO chrome_hosts(id,owner_key,digest,registered_at) VALUES(?,?,?,?)", hex.EncodeToString(key[:]), offer.owner, digest, time.Now().Unix())
			if err != nil {
				return "", err
			}
		}
		delete(h.offers, digest)
	}
	var id string
	err := h.db.QueryRowContext(ctx, "SELECT id FROM chrome_hosts WHERE digest=?", digest).Scan(&id)
	return id, err
}

func chromeExtensionRequest(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.Host != "127.0.0.1:"+os.Getenv("API_PORT") || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != chromeExtensionOrigin {
		w.WriteHeader(403)
		return false
	}
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "CF-Connecting-IP", "Authorization", "Cookie", "X-Vrooli-Test-Mode"} {
		if len(r.Header.Values(header)) > 0 {
			w.WriteHeader(403)
			return false
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", chromeExtensionOrigin)
	return true
}

func (h *chromeHosts) extension(w http.ResponseWriter, r *http.Request) {
	if !chromeExtensionRequest(w, r) {
		return
	}
	var body struct {
		Token     string `json:"token"`
		AgentTabs bool   `json:"agent_tabs"`
		SessionID string `json:"session_id"`
		RequestID string `json:"request_id"`
		chromeInventory
		ExtensionVersion string             `json:"extension_version"`
		ProtocolVersions []string           `json:"protocol_versions"`
		Capabilities     []string           `json:"capabilities"`
		PopupState       *chromePopupState  `json:"popup_state"`
		Outcome          string             `json:"outcome"`
		Reason           string             `json:"reason"`
		Preferences      *chromePreferences `json:"preferences"`
		StudioID         string             `json:"studio_id"`
		HandoffKey       string             `json:"handoff_key"`
		HandoffRequestID string             `json:"handoff_request_id"`
		ReloadRequestID  string             `json:"reload_request_id"`
		Tabs             []chromeTabEntry   `json:"tabs"`
	}
	if !decodeChromeBodyLimit(w, r, &body, chromeTabsBodyLimit) {
		return
	}
	if body.PopupState != nil && (r.URL.Path != chromeHostsPath+"/ack" || !body.PopupState.valid()) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(body.Token) != 64 {
		w.WriteHeader(403)
		return
	}
	meta, validMeta := normalizeChromeHostExtension(body.ExtensionVersion, body.ProtocolVersions, body.Capabilities)
	meta.chromeInventory = body.chromeInventory
	if !validMeta || !meta.chromeInventory.valid(meta.Version) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	digest := chromeDigest(body.Token)
	if r.URL.Path == chromeHostsPath+"/unregister" {
		delete(h.offers, digest)
	}
	register := r.URL.Path == chromeHostsPath+"/register"
	id, err := h.activate(r.Context(), digest, register)
	if err != nil {
		h.mu.Unlock()
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	if r.URL.Path == chromeHostsPath+"/unregister" {
		h.mu.Unlock()
		h.remove(w, r, id)
		return
	}
	// A share is live only for the poll that reports it. Older workers
	// may omit their version but must never inherit another poll's target.
	if !meta.reported() && r.URL.Path == chromeHostsPath+"/poll" {
		previous := h.hosts[id]
		previous.StudioID = ""
		h.hosts[id] = previous
	}
	if meta.reported() {
		meta.Preferences = body.Preferences
		meta.StudioID = body.StudioID
		if body.SessionID != "" && r.URL.Path == chromeHostsPath+"/poll" {
			meta.StudioID = body.SessionID
		}
		h.hosts[id] = meta
	}
	if r.URL.Path == chromeHostsPath+"/poll" || r.URL.Path == chromeHostsPath+"/register" {
		w.Header().Set("Access-Control-Expose-Headers", "X-Vrooli-Host-Inventory")
		w.Header().Set("X-Vrooli-Host-Inventory", "1")
		h.lastSeen[id] = time.Now()
		h.agentTabsSeen[id] = body.AgentTabs
	}
	if r.URL.Path == chromeHostsPath+"/ack" {
		if body.RequestID == "" || len(body.RequestID) > 128 || len(body.Reason) > 64 ||
			(body.Outcome != "accepted" && body.Outcome != "refused") {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		command := h.commands[body.RequestID]
		if command == nil || command.hostID != id {
			h.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if command.accepted {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		if (body.PopupState != nil) != (command.inlinePopup && body.Outcome == "accepted") {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if command.resumeStudio != "" && body.Outcome == "accepted" {
			key, err := base64.StdEncoding.Strict().DecodeString(body.HandoffKey)
			if err != nil || len(key) != 32 || len(body.HandoffKey) != 44 {
				h.mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			command.handoffKey = body.HandoffKey
			command.handoffUntil = time.Now().Add(defaultChromeReloadTimeout)
		}
		if body.Outcome == "refused" {
			command.finished = true
			command.result = chromeCommandResult{status: "refused", reason: strings.TrimSpace(body.Reason)}
			delete(h.commands, body.RequestID)
		} else if command.destination == "open-extension" {
			command.finished = true
			command.result = chromeCommandResult{status: "opened", popupState: body.PopupState}
			delete(h.commands, body.RequestID)
		} else if command.destination == "preference" {
			if body.Preferences == nil {
				h.mu.Unlock()
				w.WriteHeader(400)
				return
			}
			current := h.hosts[id]
			current.Preferences = body.Preferences
			h.hosts[id] = current
			command.finished = true
			command.result = chromeCommandResult{status: "saved", extension: current}
			delete(h.commands, body.RequestID)
		} else {
			command.accepted = true
		}
		select {
		case command.notify <- struct{}{}:
		default:
		}
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if register {
		h.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	if r.URL.Path == chromeHostsPath+"/pending" {
		if !validBrowserSessionSelector(body.RequestID) {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var owner string
		err := h.db.QueryRowContext(r.Context(), "SELECT owner_key FROM chrome_hosts WHERE id=?", id).Scan(&owner)
		if err != nil {
			h.mu.Unlock()
			if errors.Is(err, sql.ErrNoRows) {
				w.WriteHeader(403)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		h.pending[body.RequestID] = chromePending{owner: owner, host: id, expires: time.Now().Add(8 * time.Hour)}
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == chromeHostsPath+"/tabs" {
		if !validBrowserSessionSelector(body.RequestID) || len(body.Tabs) > 500 {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var owner string
		if err := h.db.QueryRowContext(r.Context(), "SELECT owner_key FROM chrome_hosts WHERE id=?", id).Scan(&owner); err != nil {
			h.mu.Unlock()
			if errors.Is(err, sql.ErrNoRows) {
				w.WriteHeader(403)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		h.tabLists[body.RequestID] = chromeTabList{owner: owner, host: id, expires: time.Now().Add(15 * time.Minute), tabs: body.Tabs}
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == chromeHostsPath+"/ready" {
		defer h.mu.Unlock()
		if body.SessionID == "" || len(body.SessionID) > 128 {
			w.WriteHeader(400)
			return
		}
		h.ready[id] = body.SessionID
		w.WriteHeader(204)
		return
	}
	// The reload key exists only in this outstanding owner command. A
	// matching host may claim it once, before reporting the restored share.
	if body.HandoffRequestID != "" {
		command := h.commands[body.HandoffRequestID]
		if body.ReloadRequestID != "" || body.SessionID != "" || command == nil || command.hostID != id || !command.accepted ||
			command.handoffKey == "" || !time.Now().Before(command.handoffUntil) {
			h.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			return
		}
		key := command.handoffKey
		command.handoffKey = ""
		h.mu.Unlock()
		writeNoStoreJSON(w, http.StatusOK, map[string]string{"handoff_key": key})
		return
	}
	if body.ReloadRequestID != "" {
		if len(body.ReloadRequestID) > 128 {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if command := h.commands[body.ReloadRequestID]; command != nil && command.destination == "reload-extension" && command.hostID == id {
			command.finished = true
			if !command.accepted || !meta.reported() || (command.resumeStudio != "" && (command.handoffKey != "" || body.StudioID != command.resumeStudio || body.SessionID != "")) {
				command.result = chromeCommandResult{status: "resume_failed"}
			} else {
				command.result = chromeCommandResult{status: "reloaded", extension: h.hosts[id]}
			}
			delete(h.commands, body.ReloadRequestID)
			select {
			case command.notify <- struct{}{}:
			default:
			}
		}
		// The reload marker is a one-shot reconnect receipt. Answer at once so
		// the extension clears it and opens a fresh long poll.
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// While an agent holds the tab the owner may open a bound toolbar
	// popup. Keep this poll out of launch, reload and queued share delivery.
	popupOnly := body.SessionID != ""
	if queued, ok := h.queued[id]; ok && !popupOnly {
		delete(h.queued, id)
		h.mu.Unlock()
		writeNoStoreJSON(w, http.StatusOK, queued)
		return
	}
	if h.listeners[id] != nil || h.popupListeners[id] != nil {
		h.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	ch := make(chan chromeRequest, 1)
	if h.pollChanged != nil {
		close(h.pollChanged)
		h.pollChanged = nil
	}
	if popupOnly {
		h.popupListeners[id] = ch
	} else {
		delete(h.ready, id)
		h.listeners[id] = ch
		if body.AgentTabs {
			h.agentListeners[id] = ch
		}
	}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.popupListeners[id] == ch {
			delete(h.popupListeners, id)
		}
		if h.listeners[id] == ch {
			delete(h.agentListeners, id)
			delete(h.listeners, id)
		}
		h.mu.Unlock()
	}()
	timer := time.NewTimer(18 * time.Second)
	defer timer.Stop()
	select {
	case request, ok := <-ch:
		if !ok {
			w.WriteHeader(403)
			return
		}
		writeNoStoreJSON(w, 200, request)
	case <-timer.C:
		w.WriteHeader(204)
	case <-r.Context().Done():
	}
}
