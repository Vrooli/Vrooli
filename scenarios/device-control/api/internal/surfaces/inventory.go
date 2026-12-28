package surfaces

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Surface struct {
	ManagedExtensions map[string]string `json:"managed_extensions,omitzero"`
	control.DeviceTarget
	Transports         map[string][]string         `json:"transports,omitempty"`
	Isolated           bool                        `json:"isolated,omitempty"`
	ExpiresAt          *time.Time                  `json:"expires_at,omitempty"`
	Pending            *control.TurnRequest        `json:"pending_agent,omitempty"`
	RestoreFailed      bool                        `json:"restore_failed,omitempty"`
	Provider           string                      `json:"provider,omitempty"`
	ControllerProfile  *strategy.ControllerProfile `json:"controller_profile,omitempty"`
	SnapshotIntervalMS int                         `json:"snapshot_interval_ms,omitempty"`
	Capabilities       []string                    `json:"capabilities"`
	LeaseID            string                      `json:"lease_id,omitempty"`
	URL                string                      `json:"url,omitempty"`
	Default            bool                        `json:"is_default,omitempty"`
	DedicatedTab       bool                        `json:"dedicated_tab,omitempty"`
	Device             *control.Device             `json:"device,omitempty"`
}

func browserView(t browser.Target) Surface {
	ready := t.Availability == "ready"
	capabilities := []string{"open", "history"}
	if ready {
		capabilities = append(capabilities, "frame", "frame-stream", "input", "pointer", "keyboard", "wheel", "navigate", "viewport", "record")
	}
	v := Surface{
		ManagedExtensions: t.ManagedExtensions,
		DeviceTarget: control.DeviceTarget{ID: t.ID.String(), Kind: "browser", Name: t.Name, Availability: t.Availability, Driver: t.Driver,
			ControlID: t.ControlID, AgentRunID: t.AgentRunID, ReturnToRunID: t.ReturnToRunID, LeaseExpires: t.LeaseExpires,
			CanObserve: ready, CanControl: ready},
		RestoreFailed: t.RestoreFailed, Provider: t.Provider, LeaseID: t.LeaseID, Capabilities: capabilities, URL: t.URL, Default: t.IsDefault,
	}
	if t.HostedUntil != nil {
		v.ExpiresAt = t.HostedUntil
		if ready && t.Driver == "idle" {
			v.Capabilities = append(v.Capabilities, "close")
		}
	}
	v.handoff()
	return v
}

func nativeView(t control.NativeSurface, guest *deviceworkspace.Guest) Surface {
	v := Surface{DeviceTarget: t.DeviceTarget, Capabilities: make([]string, 0, len(t.Actions)+4), Device: &t.Device}
	// A fresh screen check can withdraw access after the transport inventory
	// was read. Apply the same gate to every view, including lease responses.
	for _, action := range t.Actions {
		display := action == "frame" || action == "frame-stream" || action == "h264-stream"
		if (display && t.CanObserve) || (!display && t.CanControl) {
			v.Capabilities = append(v.Capabilities, action)
		}
	}
	if t.CanControl {
		v.Transports = t.Transports
		v.ControllerProfile = t.ControllerProfile
		v.Capabilities = append(v.Capabilities, "input", "record")
	}
	if t.Android {
		if guest == nil {
			v.Capabilities = append(v.Capabilities, "history")
		} else {
			v.Name = "Temporary Android"
			v.Isolated = true
			v.ExpiresAt = &guest.ExpiresAt
			v.Pending = guest.Pending
			d := t.Device
			v.Device = &control.Device{ID: d.ID, Name: v.Name, Kind: d.Kind, OSVersion: d.OSVersion, StrategyID: d.StrategyID, Status: d.Status, Health: d.Health, Transport: d.Transport, ObservedAt: d.ObservedAt, Capabilities: d.Capabilities}
			v.Capabilities = append(v.Capabilities, "close")
			if v.CanControl && v.Driver == "human" && v.ControlID != "" && v.ReturnToRunID == "" && v.Pending != nil {
				v.Capabilities = append(v.Capabilities, "share")
			}
		}
		if v.CanControl {
			v.handoff()
		}
	}
	if t.Handoff && v.CanControl && !t.Android {
		v.handoff()
	}
	return v
}

func desktopView(t control.DeviceTarget) Surface {
	capabilities := []string{}
	if t.CanObserve {
		capabilities = append(capabilities, "frame-stream")
		// Polling snapshots would reopen a portal whenever a lease expired.
		if !t.DesktopPortal {
			capabilities = append(capabilities, "frame")
		}
	}
	if t.CanControl {
		capabilities = append(capabilities, "tap", "key", "input", "record")
		if t.Kind == "desktop" {
			capabilities = append(capabilities, "text", "pointer-buttons", "drag", "scroll", "key-chords")
		}
	}
	v := Surface{DeviceTarget: t, Capabilities: capabilities}
	if t.CanControl {
		v.handoff()
	}
	return v
}

func desktopState(q request, t control.DeviceTarget) Surface {
	v := desktopView(t)
	if localEnrollmentRequest(q.Request) && q.desktop.CanRequestAgent(q.Context()) {
		v.Capabilities = append(v.Capabilities, "request-turn")
		v.Pending = q.desktop.PendingAgent()
		if v.Pending != nil && t.Driver == "human" && t.ControlID != "" && t.CanControl && t.CanObserve {
			v.Capabilities = append(v.Capabilities, "share")
		}
	}
	return v
}

func (v *Surface) handoff() {
	if v.Driver == "agent" && v.AgentRunID != "" && v.ControlID != "" {
		v.Capabilities = append(v.Capabilities, "take-control")
	}
	if v.Driver == "human" && v.ReturnToRunID != "" {
		v.Capabilities = append(v.Capabilities, "return")
	}
}

func (s *service) list(_ http.ResponseWriter, q request) (any, error) {
	records, pending := s.native.NativeSurfaces(q.Context(), q.owner)
	surfaces := make([]Surface, 0, len(records)+1)
	providers := []string{}
	var cloud *browserbaseView
	var browserIssue string
	ready := s.browsers != nil
	if ready {
		providers = []string{"managed"}
		cloud = s.cloud.view(q.Context(), q.owner)
		if cloud != nil && cloud.Ready {
			providers = append(providers, "browserbase")
		}
		targets, err := s.browsers.List(q.owner)
		ready = err == nil
		if storeUnavailable(err) {
			browserIssue = credentialStoreUnavailable
		}
		for _, t := range targets {
			surfaces = append(surfaces, browserView(t))
		}
	}
	for _, tab := range s.chrome.Targets(q.owner) {
		surfaces = append(surfaces, chromeView(tab))
	}
	surfaces = append(surfaces, s.listAgentTabs(q.owner)...)
	if q.desktop != nil {
		surfaces = append(surfaces, desktopState(q, q.desktop.State(q.Context())))
	}
	for _, record := range records {
		if q.desktop != nil && record.ID == q.desktop.ID() {
			continue
		}
		surfaces = append(surfaces, nativeView(record, nil))
	}
	guests, availability := s.guests.Inventory(q.Context(), q.owner)
	for _, guest := range guests {
		if t, err := guest.Controller.NativeSurface(q.Context(), guest.ID, q.owner); err == nil {
			surfaces = append(surfaces, nativeView(t, guest))
		}
	}
	return struct {
		Guest        deviceworkspace.GuestAvailability `json:"android_guest"`
		Surfaces     []Surface                         `json:"surfaces"`
		Pending      bool                              `json:"discovery_pending"`
		Browser      bool                              `json:"browser_available"`
		Providers    []string                          `json:"browser_providers"`
		Browserbase  *browserbaseView                  `json:"browserbase,omitempty"`
		BrowserIssue string                            `json:"browser_issue,omitempty"`
	}{availability, surfaces, pending, ready, providers, cloud, browserIssue}, nil
}

func (s *service) openBrowser(_ http.ResponseWriter, q request) (any, error) {
	var creation struct {
		Name     string                 `json:"name"`
		Provider string                 `json:"provider"`
		Consent  *browser.HostedConsent `json:"consent,omitempty"`
	}
	if q.Body != nil && q.Body != http.NoBody && q.ContentLength != 0 {
		if err := decode(q, &creation); err != nil {
			return nil, err
		}
	}
	if q.token != "" || len(q.Header.Values("Idempotency-Key")) > 1 {
		return nil, errInvalid
	}
	var target browser.Target
	var err error
	name, provider := strings.TrimSpace(creation.Name), strings.TrimSpace(creation.Provider)
	key := strings.TrimSpace(q.Header.Get("Idempotency-Key"))
	switch {
	case provider == "browserbase":
		target, err = s.startBrowserbase(q, name, key, creation.Consent)
	case creation.Consent != nil || (provider != "" && provider != "managed"):
		return nil, errInvalid
	case name == "":
		target, err = s.browsers.OpenDefault(q.Context(), q.owner)
	default:
		target, err = s.browsers.Create(q.Context(), q.owner, name, key)
	}
	return browserView(target), err
}

func (s *service) open(_ http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	if !q.browser() {
		return nil, errUnsupported
	}
	target, err := s.browsers.Open(q.Context(), q.owner, q.browserID)
	return browserView(target), err
}

func (s *service) state(_ http.ResponseWriter, q request) (any, error) {
	if q.agentTab {
		return s.agentTabState(q)
	}
	if q.tab != nil {
		t, ok := q.tab.State()
		if !ok {
			return nil, browser.ErrOffline
		}
		return chromeView(t), nil
	}
	if q.desktop != nil {
		return desktopState(q, q.desktop.State(q.Context())), nil
	}
	if q.browser() {
		t, err := s.browsers.Get(q.owner, q.browserID)
		return browserView(t), err
	}
	t, err := s.native.NativeSurface(q.Context(), q.id, q.owner)
	if err != nil {
		return nil, err
	}
	if t.Android {
		if s.status != nil {
			_ = s.native.ReconcileDeviceTargetAgent(q.Context(), q.id, q.owner, s.status)
		}
		live, err := s.native.GetDeviceTarget(q.Context(), q.id, q.owner)
		if err != nil {
			return nil, err
		}
		live.Kind = t.Kind
		t.DeviceTarget = live
	}
	return nativeView(t, s.guest), nil
}

// ready wakes a sleeping screen and, when the device is locked, enters the
// unlock method its owner saved. The secret stays in the credential store.
func (s *service) ready(w http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	if q.browser() || q.desktop != nil || s.guest != nil {
		return nil, errUnsupported
	}
	if _, err := s.native.PrepareDeviceTarget(q.Context(), q.id, q.owner); err != nil {
		return nil, err
	}
	return s.state(w, q)
}

// lock turns the screen off. A viewer that is leaving sends restore, which
// locks only a device that was found locked and opened from this workspace.
func (s *service) lock(w http.ResponseWriter, q request) (any, error) {
	var in struct {
		Restore bool `json:"restore"`
	}
	if q.Body != nil && q.Body != http.NoBody && q.ContentLength != 0 {
		if err := decode(q, &in); err != nil {
			return nil, err
		}
	}
	if !s.lockable(q) {
		return nil, errUnsupported
	}
	if _, err := s.native.LockDeviceTarget(q.Context(), q.id, q.owner, in.Restore); err != nil {
		return nil, err
	}
	return s.state(w, q)
}

func (s *service) lockable(q request) bool {
	return !q.browser() && q.desktop == nil && s.guest == nil && q.token == ""
}

func (s *service) unlock(_ http.ResponseWriter, q request) (any, error) {
	if !s.lockable(q) {
		return nil, errUnsupported
	}
	return s.native.DeviceUnlock(q.Context(), q.id, q.owner)
}

// saveUnlock accepts the code once, on the way to the credential store. No
// response, audit record or log carries it.
func (s *service) saveUnlock(_ http.ResponseWriter, q request) (any, error) {
	var in struct {
		Method string `json:"method"`
		Secret string `json:"secret"`
	}
	if err := decode(q, &in); err != nil {
		return nil, err
	}
	if !s.lockable(q) {
		return nil, errUnsupported
	}
	return s.native.SetDeviceUnlock(q.Context(), q.id, q.owner, in.Method, []byte(in.Secret))
}

func (s *service) claim(w http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	var v Surface
	if q.agentTab {
		return s.agentTabClaim(q)
	}
	if q.tab != nil {
		target, err := q.tab.Claim(q.token)
		if err != nil {
			return nil, err
		}
		return chromeView(target), nil
	}
	if q.desktop != nil {
		claim, err := q.desktop.Claim(q.Context(), q.token)
		if err != nil {
			return nil, err
		}
		v = desktopState(q, claim.DeviceTarget)
		v.LeaseID = claim.LeaseToken
	} else if q.browser() {
		t, err := s.browsers.Claim(q.Context(), q.owner, q.browserID, q.token)
		if err != nil {
			return nil, err
		}
		v = browserView(t)
	} else {
		t, err := s.native.ClaimNativeSurface(q.Context(), q.id, q.owner, q.token)
		if err != nil {
			return nil, err
		}
		v, err = s.nativeClaim(q, t)
		if err != nil {
			return nil, err
		}
	}
	s.recordings.renew(w, q, v.ControlID, v.LeaseExpires)
	return v, nil
}

func (s *service) nativeClaim(q request, claim control.DeviceTargetClaim) (Surface, error) {
	t, err := s.native.NativeSurface(q.Context(), q.id, q.owner)
	if err != nil || !t.CanControl || t.ControlID != claim.ControlID {
		// A disappearing target must not strand the lease between acquisition
		// and the inventory read needed for the response.
		_ = s.native.ReleaseDeviceTarget(context.WithoutCancel(q.Context()), q.id, q.owner, claim.LeaseToken)
		return Surface{}, control.ErrDeviceTargetLease
	}
	v := nativeView(t, s.guest)
	v.LeaseID = claim.LeaseToken
	return v, nil
}

func (s *service) humanTurn(q request) (string, time.Time, error) {
	if q.token == "" {
		return "", time.Time{}, control.ErrDeviceTargetLease
	}
	if q.desktop != nil {
		return q.desktop.HumanTurn(q.token)
	}
	if q.browser() {
		return s.browsers.HumanTurn(q.Context(), q.owner, q.browserID, q.token)
	}
	return s.native.NativeHumanTurn(q.Context(), q.id, q.owner, q.token)
}

func (s *service) release(w http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	if q.token == "" {
		return nil, control.ErrDeviceTargetLease
	}
	// An operator closing the page can disconnect before the provider has
	// drained held buttons. Cleanup outlives that request under its own bound.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(q.Context()), 5*time.Second)
	defer cancel()
	var err error
	if q.agentTab {
		err = s.agentTabs.ReleaseOperatorTab(q.owner, q.id, q.token)
	} else if q.tab != nil {
		err = q.tab.Release(q.token)
	} else if q.desktop != nil {
		err = q.desktop.Release(ctx, q.token)
	} else if q.browser() {
		err = s.browsers.Release(ctx, q.owner, q.browserID, q.token)
	} else {
		err = s.native.ReleaseDeviceTarget(ctx, q.id, q.owner, q.token)
	}
	if err != nil {
		return nil, err
	}
	s.recordings.disconnect(w, q)
	w.WriteHeader(http.StatusNoContent)
	return nil, nil
}

func (s *service) take(_ http.ResponseWriter, q request) (any, error) {
	var in struct {
		ControlID string `json:"control_id"`
	}
	if decode(q, &in) != nil || !validID(in.ControlID) || q.token != "" {
		return nil, errInvalid
	}
	if q.agentTab {
		return s.agentTabTake(q, in.ControlID)
	}
	if q.desktop != nil {
		claim, err := q.desktop.TakeControl(q.Context(), in.ControlID)
		if err != nil {
			return nil, err
		}
		v := desktopState(q, claim.DeviceTarget)
		v.LeaseID = claim.LeaseToken
		return v, nil
	}
	if q.browser() {
		t, err := s.browsers.TakeControl(q.Context(), q.owner, q.browserID, in.ControlID)
		return browserView(t), err
	}
	claim, err := s.native.TakeDeviceTarget(q.Context(), q.id, q.owner, in.ControlID)
	if err != nil {
		return nil, err
	}
	return s.nativeClaim(q, claim)
}

func (s *service) returnControl(w http.ResponseWriter, q request) (any, error) {
	var in struct {
		ControlID string `json:"control_id"`
		RunID     string `json:"run_id"`
	}
	if decode(q, &in) != nil || !validID(in.ControlID) || !validID(in.RunID) {
		return nil, errInvalid
	}
	epoch, _, err := s.humanTurn(q)
	if err != nil || epoch != in.ControlID {
		return nil, control.ErrDeviceTargetLease
	}
	if q.browser() {
		_, err = s.browsers.ResumeNative(q.Context(), q.owner, q.browserID, q.token, in.ControlID, in.RunID)
	} else {
		_, err = s.native.ResumeDeviceTarget(q.Context(), q.id, q.owner, q.token, in.ControlID, in.RunID, s.status)
	}
	if errors.Is(err, browser.ErrLease) || errors.Is(err, control.ErrDeviceTargetLease) {
		return nil, errNoGrant
	}
	if err != nil {
		return nil, err
	}
	s.recordings.disconnect(w, q)
	return s.state(w, q)
}

func (s *service) emulators(_ http.ResponseWriter, q request) (any, error) {
	list, err := (control.AndroidEmulators{}).List(q.Context())
	return map[string]any{"emulators": list}, err
}
func (s *service) boot(_ http.ResponseWriter, q request) (any, error) {
	if q.Method == http.MethodPost {
		if err := empty(q); err != nil {
			return nil, err
		}
		return s.native.BeginAndroidEmulatorBoot(q.Context(), q.owner, q.id, control.AndroidEmulators{}.Start)
	}
	receipt, ok := s.native.AndroidEmulatorBootStatus(q.owner, q.id)
	if !ok {
		return nil, control.ErrAndroidEmulatorUnknown
	}
	return receipt, nil
}

func (s *service) frame(w http.ResponseWriter, q request) (any, error) {
	if q.browser() {
		s.browsers.ServeFrame(w, q.Request, q.owner, q.browserID)
		return nil, nil
	}
	if q.agentTab {
		return s.agentTabFrame(w, q)
	}
	var frame strategy.Frame
	var err error
	if q.tab != nil {
		preview, e := q.tab.Frame(q.Context())
		if e != nil {
			return nil, e
		}
		frame = strategy.Frame{Bytes: preview.JPEG, MediaType: "image/jpeg", Width: preview.Width, Height: preview.Height, Revision: preview.Revision}
	} else if q.desktop != nil {
		frame, err = q.desktop.Frame(q.Context())
	} else if s.native.IsIOSSimulator(q.id) {
		frame, err = s.native.ObserveIOSSimulator(q.Context(), q.id)
	} else {
		s.viewers.ServeFrame(w, q.Request, q.id)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if frame.Revision != "" {
		w.Header().Set("X-Surface-Frame-Revision", frame.Revision)
	}
	w.Header().Set("Content-Type", frame.MediaType)
	w.Header().Set("X-Surface-Frame-Width", strconv.Itoa(frame.Width))
	w.Header().Set("X-Surface-Frame-Height", strconv.Itoa(frame.Height))
	_, _ = w.Write(frame.Bytes)
	return nil, nil
}
func (s *service) activity(w http.ResponseWriter, q request) (any, error) {
	if q.agentTab {
		sub, expiry, err := s.agentTabs.SubscribeOperatorTabActivity(q.owner, q.id)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithDeadline(q.Context(), expiry)
		defer cancel()
		sub.ServeHTTP(w, q.WithContext(ctx))
		return nil, nil
	}
	if q.browser() {
		s.browsers.ServeActivity(w, q.Request, q.owner, q.browserID)
		return nil, nil
	}
	if q.desktop != nil {
		sub, err := q.desktop.SubscribeActivity(q.Context())
		if err != nil {
			return nil, err
		}
		sub.ServeHTTP(w, q.Request)
		return nil, nil
	}
	sub, err := s.native.SubscribeDeviceTargetActivity(q.Context(), q.id, q.owner, s.status)
	if err != nil {
		return nil, err
	}
	sub.ServeHTTP(w, q.Request)
	return nil, nil
}

func (s *service) frames(w http.ResponseWriter, q request) (any, error) {
	if q.browser() {
		s.browsers.ServeFrameStream(w, q.Request, q.owner, q.browserID)
	} else if q.desktop != nil {
		s.viewers.ServeDesktop(w, q.Request, q.desktop, desktopTab(q.Request))
	} else {
		s.viewers.ServeFrames(w, q.Request, q.id)
	}
	return nil, nil
}
func (s *service) h264(w http.ResponseWriter, q request) (any, error) {
	if q.browser() {
		return nil, errUnsupported
	}
	s.viewers.ServeH264(w, q.Request, q.id)
	return nil, nil
}
func (s *service) history(_ http.ResponseWriter, q request) (any, error) {
	if q.browser() {
		checkpoints, err := s.browsers.History(q.owner, q.browserID)
		return map[string]any{"checkpoints": checkpoints}, err
	}
	checkpoints, err := s.native.ListDeviceTargetHistory(q.Context(), q.id, q.owner)
	return map[string]any{"checkpoints": checkpoints}, err
}
func (s *service) checkpoint(w http.ResponseWriter, q request) (any, error) {
	checkpoint := mux.Vars(q.Request)["checkpoint"]
	if !validID(checkpoint) {
		return nil, errInvalid
	}
	var image []byte
	var err error
	contentType := "image/png"
	if q.browser() {
		contentType = "image/jpeg"
		image, err = s.browsers.HistoryImage(q.owner, q.browserID, uuid.MustParse(checkpoint))
	} else {
		image, err = s.native.DeviceTargetHistoryImage(q.Context(), q.id, q.owner, checkpoint)
	}
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(image)
	return nil, nil
}
