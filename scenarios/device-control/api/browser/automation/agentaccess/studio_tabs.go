package agentaccess

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// StudioTabs holds explicitly selected personal tabs for human operators.
// The extension owns tab selection and revocation. This registry has no
// agent grant, profile storage, or path to a different tab.
type StudioTabs struct {
	origin string
	mu     sync.Mutex
	tabs   map[string]*StudioTab
}

type StudioTab struct {
	owner                                  string
	id                                     uuid.UUID
	wire                                   sync.Mutex
	mu                                     sync.Mutex
	code, ticket, receipt, number, address string
	expires                                time.Time
	handshake                              tabHandshake
	connecting, closed                     bool
	socket                                 *webSocketTab
	viewport                               tabViewport
	control, token                         string
	deadline                               time.Time
}

type StudioInvitation struct {
	ID      string    `json:"id"`
	Origin  string    `json:"bridge_origin"`
	Code    string    `json:"pairing_code"`
	Expires time.Time `json:"expires_at"`
}

func NewStudioTabs(origin, extension string) *StudioTabs {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || u.User != nil || origin != "http://"+u.Host || extension != SelectedTabExtensionOrigin {
		return nil
	}
	return &StudioTabs{origin: origin, tabs: make(map[string]*StudioTab)}
}

func (s *StudioTabs) Invite(owner string) (StudioInvitation, error) {
	if s == nil || owner == "" {
		return StudioInvitation{}, browsertargets.ErrUnavailable
	}
	code, err := randomBridgeToken()
	if err != nil {
		return StudioInvitation{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only the operator's last unconsumed request may be answered.
	for id, t := range s.tabs {
		if t.owner != owner {
			continue
		}
		t.mu.Lock()
		if t.code != "" {
			t.closed = true
			delete(s.tabs, id)
		}
		t.mu.Unlock()
	}
	if len(s.tabs) >= 32 {
		return StudioInvitation{}, browsertargets.ErrClaimed
	}
	expires := time.Now().Add(5 * time.Minute)
	invite := StudioInvitation{ID: uuid.NewString(), Origin: s.origin, Code: "studio-" + code, Expires: expires}
	t := &StudioTab{id: uuid.MustParse(invite.ID), owner: owner, code: bridgeDigest(invite.Code), expires: expires, control: uuid.NewString()}
	s.tabs[invite.ID] = t
	s.expire(t, expires)
	return invite, nil
}

func (s *StudioTabs) expire(t *StudioTab, when time.Time) {
	time.AfterFunc(time.Until(when), func() {
		t.mu.Lock()
		expired := t.expires.Equal(when)
		if expired {
			t.closed = true
		}
		t.mu.Unlock()
		if expired {
			s.End(t)
		}
	})
}

func (s *StudioTabs) End(t *StudioTab) {
	s.mu.Lock()
	delete(s.tabs, t.id.String())
	s.mu.Unlock()
	t.mu.Lock()
	t.closed = true
	socket := t.socket
	t.socket = nil
	t.mu.Unlock()
	if socket != nil {
		_ = socket.Close()
	}
}

func (s *StudioTabs) Close() {
	if s == nil {
		return
	}
	for _, t := range s.all() {
		s.End(t)
	}
}

func (s *StudioTabs) all() []*StudioTab {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tabs := make([]*StudioTab, 0, len(s.tabs))
	for _, t := range s.tabs {
		tabs = append(tabs, t)
	}
	return tabs
}

func (s *StudioTabs) Targets(owner string) []browsertargets.Target {
	var targets []browsertargets.Target
	for _, tab := range s.all() {
		if tab.owner == owner {
			if target, ok := tab.State(); ok {
				targets = append(targets, target)
			}
		}
	}
	return targets
}

func (s *StudioTabs) Resolve(owner, id string) *StudioTab {
	if s == nil || owner == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tabs[id]; t != nil && t.owner == owner {
		return t
	}
	return nil
}

// The extension receives the consent code only after Connect Chrome. Its own
// popup requires a second, explicit selection. The code and the socket ticket
// live in disjoint namespaces from Agent Manager's delegated requests.
func (s *StudioTabs) pair(request PairTabRequest) (PairGrant, error) {
	if s == nil || request.Tab.ID <= 0 || len(request.Tab.URL) > 8192 || !studioURL(request.Tab.URL) {
		return PairGrant{}, ErrSessionNotOwned
	}
	hash := bridgeDigest(request.PairingCode)
	for _, t := range s.all() {
		t.mu.Lock()
		if t.code != hash || t.closed || !time.Now().Before(t.expires) {
			t.mu.Unlock()
			continue
		}
		defer t.mu.Unlock()
		ticket, err := randomBridgeToken()
		if err != nil {
			return PairGrant{}, err
		}
		ticket = "studio-" + ticket
		socketURL, err := makeWebSocketURL(s.origin, ticket)
		if err != nil {
			return PairGrant{}, err
		}
		t.code = ""
		t.ticket, t.receipt = bridgeDigest(ticket), randomLeaseReceipt()
		t.number, t.address = strconv.FormatInt(request.Tab.ID, 10), request.Tab.URL
		t.expires = time.Now().Add(8 * time.Hour)
		s.expire(t, t.expires)
		return PairGrant{SessionID: t.id.String(), WebSocketURL: socketURL, LeaseReceipt: t.receipt, ExpiresAt: t.expires,
			PermissionProfile: BridgeProfile{Effect: "act", View: true, Control: true, URLAllow: []string{"https://*/*", "http://*/*"}}}, nil
	}
	return PairGrant{}, ErrSessionNotOwned
}

func studioURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func (s *StudioTabs) connect(w http.ResponseWriter, r *http.Request, ticket string) {
	hash := bridgeDigest(ticket)
	for _, t := range s.all() {
		t.mu.Lock()
		if t.ticket != hash || t.closed || t.connecting || t.socket != nil || !time.Now().Before(t.expires) {
			t.mu.Unlock()
			continue
		}
		t.connecting = true
		req := PairRequest{LeaseReceipt: t.receipt, confirmDocument: func(tab, doc, origin string) error {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.closed {
				return ErrSessionNotOwned
			}
			return t.handshake.confirm(t.address, t.number, tab, doc, origin)
		}}
		t.mu.Unlock()
		_, attached, err := attachSelectedTab(w, r, SelectedTabExtensionOrigin, WebSocketSelectedTabBridge{}, req)
		t.mu.Lock()
		t.connecting = false
		socket, ok := attached.(*webSocketTab)
		accepted := ok && err == nil && !t.closed && time.Now().Before(t.expires)
		if accepted {
			t.socket = socket
			t.viewport = tabViewport{}
			err = socket.acceptLease()
		}
		t.mu.Unlock()
		if !accepted || err != nil {
			if attached != nil {
				_ = attached.Close()
			}
			if !errors.Is(err, errReconnect) {
				s.End(t)
			}
			return
		}
		go func() {
			<-socket.Done()
			t.mu.Lock()
			t.socket = nil
			t.viewport = tabViewport{}
			if socket.Revoked() {
				t.closed = true
			}
			t.mu.Unlock()
			if socket.Revoked() {
				s.End(t)
			}
		}()
		return
	}
	http.Error(w, "Unknown or inactive connection", http.StatusUnauthorized)
}

func (t *StudioTab) ready() bool {
	return !t.closed && t.socket != nil && !t.socket.Revoked() && time.Now().Before(t.expires)
}

func (t *StudioTab) target() browsertargets.Target {
	v := browsertargets.Target{ID: t.id, Provider: "chrome", Name: "Google Chrome", URL: t.address, Availability: "ready", Driver: "idle", ControlID: t.control}
	if time.Now().Before(t.deadline) {
		v.Driver = "human"
		until := t.deadline
		v.LeaseExpires = &until
	}
	return v
}

func (t *StudioTab) State() (browsertargets.Target, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.target(), t.ready()
}

func (t *StudioTab) Claim(token string) (browsertargets.Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready() {
		return browsertargets.Target{}, browsertargets.ErrOffline
	}
	if token != "" {
		if !t.holds(token) {
			return browsertargets.Target{}, browsertargets.ErrLease
		}
	} else {
		if time.Now().Before(t.deadline) {
			return browsertargets.Target{}, browsertargets.ErrClaimed
		}
		t.control, t.token = uuid.NewString(), uuid.NewString()
	}
	t.deadline = time.Now().Add(45 * time.Second)
	v := t.target()
	v.LeaseID = t.token
	return v, nil
}

func (t *StudioTab) holds(token string) bool {
	return token != "" && subtleToken(t.token, token) && time.Now().Before(t.deadline)
}

func (t *StudioTab) Release(token string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.holds(token) {
		return browsertargets.ErrLease
	}
	t.control, t.token, t.deadline = uuid.NewString(), "", time.Time{}
	return nil
}

type StudioFrame struct {
	JPEG          []byte
	Width, Height int
	Revision      string
}

// Serialize the extension protocol without holding up inventory or revocation
// while Chrome waits for the next composite.
func (t *StudioTab) Frame(ctx context.Context) (StudioFrame, error) {
	t.wire.Lock()
	defer t.wire.Unlock()
	t.mu.Lock()
	if !t.ready() {
		t.mu.Unlock()
		return StudioFrame{}, browsertargets.ErrOffline
	}
	socket := t.socket
	t.mu.Unlock()

	// A heavy page can take several seconds to composite a screenshot, and the
	// extension retries once on a slow capture. Keep the capture budget above
	// that so a slow page is late, never "unavailable".
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if ctx.Err() != nil {
		return StudioFrame{}, ctx.Err()
	}
	preview, err := socket.Preview(ctx)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.socket != socket || !t.ready() {
		return StudioFrame{}, browsertargets.ErrOffline
	}
	if err != nil {
		var failure previewFailure
		if errors.As(err, &failure) && string(failure) == "private_content" {
			return StudioFrame{}, browsertargets.ErrPrivateContent
		}
	}
	if err != nil || preview.PreviewSource == "" || len(preview.PreviewSource) > 256 || !studioURL(preview.URL) {
		// A failed capture (a canceled viewer request, a timeout or a document
		// still committing) is not a document change. Keep the last binding:
		// bindViewport already rotates the revision when the document actually
		// changes, and the extension refuses input for a stale document. Clearing
		// here would corrupt the shared viewport for concurrent input.
		return StudioFrame{}, browsertargets.ErrUnavailable
	}
	pixels, err := decodeSelectedTabScreenshot(preview.Screenshot)
	if err != nil || t.viewport.bindViewport(preview) != nil {
		return StudioFrame{}, browsertargets.ErrUnavailable
	}
	return StudioFrame{pixels, preview.Screenshot.Width, preview.Screenshot.Height, t.viewport.tabInputSource}, nil
}

func (t *StudioTab) Input(ctx context.Context, token string, in TabInput) error {
	t.wire.Lock()
	defer t.wire.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready() || !t.holds(token) {
		return browsertargets.ErrLease
	}
	switch in.Type {
	case "keyboard", "pointer", "wheel":
	default:
		return browsertargets.ErrInvalid
	}
	if in.Source == "" {
		// A browser pane sends one input per sampled frame and does not carry
		// the revision; bind it to the last captured frame. The extension
		// still refuses input whose target document no longer matches.
		in.Source = t.viewport.tabInputSource
	}
	action, err := in.action(&t.viewport, studioURL)
	if err != nil {
		var driverErr *driver.Error
		if errors.As(err, &driverErr) {
			return browsertargets.ErrViewportChanged
		}
		return err
	}
	// A wheel can wait on the page's compositor; keep the budget above a slow
	// scroll acknowledgement so a normal input is late, never a false outage.
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	// The extension re-checks the target document (URL, dimensions and hit
	// point) before dispatching and refuses a stale frame, so a separate
	// server-side URL round trip would only add latency and a race against the
	// frame sampler.
	if !t.holds(token) || !t.ready() || ctx.Err() != nil {
		return browsertargets.ErrViewportChanged
	}
	if err = t.socket.Act(ctx, action); err != nil {
		// A page-policy refusal is the target's own decision, not a provider
		// outage. Report it as a rejected input so Web Console shows a clear,
		// local result instead of "service temporarily unavailable".
		if errors.Is(err, sessionpermission.ErrDenied) || errors.Is(err, ErrBrowserActionFailed) ||
			errors.Is(err, errPrivateInputRequired) || errors.Is(err, errReferenceStale) {
			return browsertargets.ErrInputRejected
		}
		return browsertargets.ErrUnavailable
	}
	return nil
}

// Command navigates or changes history under the same short human lease.
// Navigation addresses the document, not a pixel revision, and the extension
// re-checks the destination and current document itself. It therefore needs no
// freshly bound frame, so the address bar stays usable immediately after a
// navigation, before the next preview frame re-binds the viewport.
func (t *StudioTab) Command(ctx context.Context, token string, in TabInput) (string, error) {
	t.wire.Lock()
	defer t.wire.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready() || !t.holds(token) {
		return "", browsertargets.ErrLease
	}
	var action TabAction
	switch in.Type {
	case "navigate":
		if !studioURL(in.URL) {
			return "", browsertargets.ErrInputRejected
		}
		action.Type, action.URL = "navigate", in.URL
	case "history":
		switch in.Operation {
		case "go-back", "go-forward", "reload", "traverse":
			action.EntryID = in.EntryID
			action.Type, action.Value = "history", in.Operation
		default:
			return "", browsertargets.ErrInputRejected
		}
	default:
		return "", browsertargets.ErrInvalid
	}
	// A wheel can wait on the page's compositor; keep the budget above a slow
	// scroll acknowledgement so a normal input is late, never a false outage.
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	// As with Input, the extension is the authority on the current document and
	// destination scope, so no server-side pre-check is needed.
	if !t.holds(token) || !t.ready() || ctx.Err() != nil {
		return "", browsertargets.ErrViewportChanged
	}
	if msg, err := t.socket.performAction(ctx, action, false); err != nil {
		// Studio history has no preview dependency. Older extensions require
		// a frame here and do not implement the corresponding menu action.
		if action.Type == "history" && msg.Type == "denied" && (msg.Reason == "invalid_preview_input" || msg.Reason == "unsupported_action") {
			return "", browsertargets.ErrHistoryExtension
		}
		if errors.Is(err, driver.ErrNavigationUnavailable) {
			return "", err
		}
		if errors.Is(err, sessionpermission.ErrDenied) || errors.Is(err, ErrBrowserActionFailed) ||
			errors.Is(err, errPrivateInputRequired) || errors.Is(err, errReferenceStale) {
			return "", browsertargets.ErrInputRejected
		}
		return "", browsertargets.ErrUnavailable
	}
	if action.Type == "navigate" {
		t.address = action.URL
		return action.URL, nil
	}
	if next, err := t.socket.CurrentURL(ctx); err == nil && next != "" {
		t.address = next
		return next, nil
	}
	return t.address, nil
}
