package surfaces

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
)

// NativeTargets is the shared source of native controllers for Studio and
// replay. A recorded device ID is never itself authorization to use a guest.
type NativeTargets struct {
	DesktopSetup *desktophelper.LocalEnrollment
	Primary      *control.Service
	Viewers      *deviceworkspace.Viewers
	Guests       *deviceworkspace.GuestPool
}

func (t NativeTargets) NativeController(owner, id string) (*control.Service, bool) {
	if owner == "" || id == "" {
		return nil, false
	}
	if controller, ok := t.GuestController(owner, id); ok {
		return controller, true
	}
	if t.Primary == nil {
		return nil, false
	}
	if !t.Primary.HasNativeSurface(id) {
		return nil, false
	}
	return t.Primary, true
}

// GuestController admits only the owner's active Studio guest. A missing
// or expired guest can never redirect a replay to the primary inventory.
func (t NativeTargets) GuestController(owner, id string) (*control.Service, bool) {
	if owner == "" || id == "" {
		return nil, false
	}
	guest := t.Guests.Resolve(owner, id)
	if guest == nil || guest.Controller == nil || guest.Context.Err() != nil {
		return nil, false
	}
	return guest.Controller, true
}

var errGuestCapacity = errors.New("guest capacity exhausted")

func guestReceipt(ctx context.Context, owner string, b deviceworkspace.GuestBoot) (any, error) {
	response := struct {
		ID     string   `json:"id"`
		State  string   `json:"state"`
		Code   string   `json:"code,omitempty"`
		Target *Surface `json:"target,omitempty"`
	}{ID: b.ID, State: b.State, Code: b.Code}
	if g := b.Target; g != nil {
		record, err := g.Controller.NativeSurface(ctx, g.ID, owner)
		if err != nil {
			return nil, err
		}
		surface := nativeView(record, g)
		response.Target = &surface
	}
	return response, nil
}

func (s *service) newGuest(_ http.ResponseWriter, q request) (any, error) {
	if s.guests == nil {
		return nil, errUnsupported
	}
	key := strings.TrimSpace(q.Header.Get("Idempotency-Key"))
	if empty(q) != nil || q.token != "" || len(q.Header.Values("Idempotency-Key")) != 1 || len(key) < 1 || len(key) > 128 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, errInvalid
	}
	boot, err := s.guests.Begin(q.owner, key)
	if errors.Is(err, control.ErrAndroidEmulatorBusy) {
		return nil, errGuestCapacity
	}
	if err != nil {
		return nil, err
	}
	return guestReceipt(q.Context(), q.owner, boot)
}

func (s *service) guestStatus(_ http.ResponseWriter, q request) (any, error) {
	if s.guests == nil {
		return nil, errUnsupported
	}
	boot, ok := s.guests.Boot(q.owner, mux.Vars(q.Request)["boot"])
	if !ok {
		return nil, control.ErrAndroidEmulatorUnknown
	}
	return guestReceipt(q.Context(), q.owner, boot)
}

func (s *service) closeSurface(w http.ResponseWriter, q request) (any, error) {
	if q.browser() {
		if !localBrowserOperator(q.Context(), q.owner) {
			return nil, errUnsupported
		}
		var in struct {
			Approval string `json:"approval_id"`
			Control  string `json:"control_id"`
		}
		if q.token != "" || decode(q, &in) != nil || !validID(in.Control) || in.Approval == "" {
			return nil, errInvalid
		}
		if err := s.browsers.EndBrowserbase(q.Context(), q.owner, q.browserID, in.Approval, in.Control); err != nil {
			return nil, err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	if empty(q) != nil || q.token != "" {
		return nil, errInvalid
	}
	if q.agentTab {
		if err := s.agentTabs.CloseOperatorTab(q.Context(), q.owner, q.id); err != nil {
			return nil, err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	if q.tab != nil {
		s.chrome.End(q.tab)
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	if s.guest == nil {
		return nil, control.ErrDeviceTargetUnknown
	}
	if err := s.guests.CloseGuest(q.owner, q.id); err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil, nil
}

func (s *service) shareTurn(w http.ResponseWriter, q request) (any, error) {
	if s.guest == nil && q.desktop == nil {
		return nil, control.ErrDeviceTargetUnknown
	}
	var in struct {
		RequestID string `json:"request_id"`
		ControlID string `json:"control_id"`
	}
	if decode(q, &in) != nil || !validID(in.ControlID) || !validID(in.RequestID) {
		return nil, errInvalid
	}
	epoch, _, err := s.humanTurn(q)
	if err != nil || epoch != in.ControlID {
		return nil, control.ErrDeviceTargetLease
	}
	if q.desktop != nil {
		tab := desktopTab(q.Request)
		if tab == "" || s.status == nil {
			fail(w, http.StatusForbidden, "desktop_local_only", "Review sharing on this computer.")
			return nil, nil
		}
		if err = q.desktop.ShareDesktop(q.Context(), in.RequestID, q.token, in.ControlID, tab, s.status); err != nil {
			return nil, err
		}
	} else {
		if err = s.guests.Share(q.Context(), q.owner, q.id, in.RequestID, q.token, in.ControlID); err != nil {
			return nil, err
		}
		s.guest.Pending = nil
	}
	s.recordings.disconnect(w, q)
	return s.state(w, q)
}
