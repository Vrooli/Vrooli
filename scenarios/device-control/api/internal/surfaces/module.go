// Package surfaces presents one viewer and recording contract. Device Control
// and the browser engine remain the exclusive owners of their control turns.
package surfaces

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lifecycle"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const (
	Path        = "/api/v1/surfaces"
	LeaseHeader = "X-Surface-Lease"
)

type service struct {
	scenarioPort func(context.Context, string, string) (int, error)
	chrome       *agentaccess.StudioTabs
	agentTabs    AgentTabs
	desktopSetup func(context.Context, bool) desktophelper.EnrollmentStatus
	cloud        *browserbaseSettings
	native       *control.Service
	browsers     *browser.Service
	viewers      *deviceworkspace.Viewers
	recordings   *recorder
	guests       *deviceworkspace.GuestPool
	guest        *deviceworkspace.Guest
	status       deviceworkspace.RunStatusChecker
}

type request struct {
	tab      *agentaccess.StudioTab
	agentTab bool
	*http.Request
	owner, id, token string
	browserID        uuid.UUID
	desktop          *control.DesktopViewer
}

func (q request) browser() bool { return q.browserID != uuid.Nil }

type operation func(*service, http.ResponseWriter, request) (any, error)

// Subscriptions can reconnect after maintenance. Scope them before
// acquiring a viewer or opening an encoder. Mutations finish normally.
func stream(call operation) operation {
	return func(s *service, w http.ResponseWriter, q request) (any, error) {
		ctx, cancel := lifecycle.StreamContext(q.Context())
		defer cancel()
		q.Request = q.WithContext(ctx)
		return call(s, w, q)
	}
}

type route struct {
	id, method, path, summary string
	call                      operation
}

var routes = []route{
	{"access", "HEAD", "", "Check Studio access without loading device or browser metadata", nil},
	{"list", "GET", "", "Read current inventory, capabilities and drivers", (*service).list},
	{"local_computer", "GET", "/desktop/local", "Read this computer's Bridge id and the id of its screen, if Studio can open one", (*service).localComputer},
	{"computers", "GET", "/desktop/computers", "Find linked computers without starting a desktop session", (*service).computers},
	{"desktop_check", "GET", "/desktop/setup", "Check this local graphical login without sharing the screen", (*service).configureDesktop},
	{"desktop_setup", "POST", "/desktop/setup", "Confirm local Studio setup on the computer", (*service).configureDesktop},
	{"chrome_setup", "GET", "/chrome", "Check local Chrome pairing and find the bundled extension", (*service).chromeSetup},
	{"extensions", "GET", "/extensions", "List first-party browser extensions available to agents and their owner UI entry points", (*service).extensions},
	{"chrome", "POST", "/chrome", "Offer a short-lived request for the operator to share one Chrome tab", (*service).inviteChrome},
	{"compute", "GET", "/compute", "Read the address of Compute Manager", (*service).computeLink},
	{"browserbase", "GET", "/browserbase", "Read the local hosted browser connection and session limit", (*service).browserbaseSetup},
	{"browserbase_test", "POST", "/browserbase/test", "Check and save a Browserbase project without creating a session", (*service).testBrowserbase},
	{"browserbase_disconnect", "POST", "/browserbase/disconnect", "Remove local access and release active hosted sessions", (*service).disconnectBrowserbase},
	{"browser", "POST", "/browser", "Open the default browser or create a named persistent browser", (*service).openBrowser},
	{"new_guest", "POST", "/emulators", "Start a new temporary Android guest", (*service).newGuest},
	{"guest_status", "GET", "/emulators/{boot}", "Read this owner's temporary Android boot", (*service).guestStatus},
	{"share", "POST", "/{id}/share", "Review an exact agent request for this temporary guest or local desktop", (*service).shareTurn},
	{"close", "POST", "/{id}/close", "End a Chrome share, idle temporary Android guest or reviewed idle hosted browser", (*service).closeSurface},
	{"emulators", "GET", "/emulators", "List Android emulator profiles", (*service).emulators},
	{"boot", "POST", "/emulators/{id}/boot", "Start or join an Android emulator boot", (*service).boot},
	{"boot_status", "GET", "/emulators/{id}/boot", "Read a pending emulator boot", (*service).boot},
	{"state", "GET", "/{id}", "Read one surface and its driver", (*service).state},
	{"open", "POST", "/{id}/open", "Reopen a retained surface", (*service).open},
	{"ready", "POST", "/{id}/ready", "Wake this device and unlock it with its saved unlock method", (*service).ready},
	{"lock", "POST", "/{id}/lock", "Turn the screen off, which locks a device that has a lock; with restore, only one this workspace unlocked", (*service).lock},
	{"unlock", "GET", "/{id}/unlock", "Read how this device unlocks and the methods it can save, never the code", (*service).unlock},
	{"unlock_save", "POST", "/{id}/unlock", "Save or replace how this device unlocks", (*service).saveUnlock},
	{"launcher", "GET", "/{id}/launcher", "Read Portal TV launcher availability, Home selection and override health", (*service).launcherStatus},
	{"launcher_action", "POST", "/{id}/launcher", "Make Portal TV the default Home app, restore the previous TV Home app, or repair the Home override", (*service).launcherAction},
	{"claim", "POST", "/{id}/claim", "Claim input or renew the current human lease", (*service).claim},
	{"release", "POST", "/{id}/release", "Release held input and finish the recording", (*service).release},
	{"take_control", "POST", "/{id}/take-control", "Interrupt the observed agent turn", (*service).take},
	{"return", "POST", "/{id}/return", "Restore a verified suspended run", (*service).returnControl},
	{"frame", "GET", "/{id}/frame", "Read the current display", (*service).frame},
	{"activity", "GET", "/{id}/activity", "Follow value-free feedback on the current agent turn", stream((*service).activity)},
	{"frames", "GET", "/{id}/frame-stream", "Watch encoded JPEG frames with logical input dimensions", stream((*service).frames)},
	{"h264", "GET", "/{id}/h264-stream", "Watch Android H.264 pictures with keyframe and timing data", stream((*service).h264)},
	{"input", "POST", "/{id}/input", "Apply one leased input event", (*service).input},
	{"navigation-history", "GET", "/{id}/navigation-history", "List navigation entries for the controlled tab", (*service).navigationHistory},
	{"extension-action", "POST", "/{id}/extension-action", "Invoke an installed managed browser extension", (*service).extensionAction},
	{"navigate", "POST", "/{id}/navigate", "Navigate the bound page or its history", (*service).navigate},
	{"viewport", "POST", "/{id}/viewport", "Resize the controlled page", (*service).viewport},
	{"recordings", "GET", "/{id}/recordings", "List the owner's saved recordings", (*service).recordingsList},
	{"recording", "GET", "/{id}/recording", "Read the current timeline or one saved recording", (*service).timeline},
	{"start", "POST", "/{id}/recording/start", "Record successful actions in this turn", (*service).start},
	{"stop", "POST", "/{id}/recording/stop", "Finish this turn's recording", (*service).stop},
	{"history", "GET", "/{id}/history", "Read the owner's agent checkpoints", (*service).history},
	{"checkpoint", "GET", "/{id}/history/{checkpoint}", "View a retained agent checkpoint", (*service).checkpoint},
}

var Endpoints = func() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, len(routes))
	for i, rt := range routes {
		exception := module.ThirdPartyJSONREST(rt.method)
		switch rt.id {
		case "access":
			exception = module.BrowserContract(rt.method, "A HEAD request returns operator scope in headers only.")
			exception.ProtoPayloads.Response = module.RESTPayload{Transport: "none", Conformance: "none"}
			exception.ProtoPayloads.Error = module.RESTPayload{Transport: "none", Conformance: "none"}
		case "frame", "frames", "h264", "checkpoint":
			exception = module.BrowserTransport(rt.method, "binary", "The viewer decodes the current display bytes directly.")
		}
		out[i] = module.EndpointDescriptor{ID: "surface_" + rt.id, Method: rt.method, Path: Path + rt.path, Summary: rt.summary, Category: "surfaces", RESTException: exception}
	}
	return out
}()

func Module(targets NativeTargets, browsers *browser.Service, chrome *agentaccess.StudioTabs, agentTabs AgentTabs, db Database, status deviceworkspace.RunStatusChecker) module.Module {
	return (&service{scenarioPort: discovery.ResolveScenarioPort, chrome: chrome, agentTabs: agentTabs, desktopSetup: targets.DesktopSetup.Setup, cloud: newBrowserbaseSettings(db), native: targets.Primary, browsers: browsers, viewers: targets.Viewers, recordings: &recorder{db: db}, status: status, guests: targets.Guests}).module()
}

func (s *service) module() module.Module {
	// Bind opt-in, tab-local previews to this owner and this API lifetime.
	// Clients never receive an account identifier or a reusable grant.
	previewKey := uuid.New()
	return module.Module{Name: "surfaces", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		for i, rt := range routes {
			router.HandleFunc(Endpoints[i].Path, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				owner, ok := operator.Authorize(r)
				if !ok {
					if r.Method == http.MethodHead {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					fail(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
					return
				}
				mac := hmac.New(sha256.New, previewKey[:])
				_, _ = mac.Write([]byte(owner))
				w.Header().Set("X-Surface-Scope", hex.EncodeToString(mac.Sum(nil)[:16]))
				// Opening saved programs or settings requires only this admission,
				// even if all inventory providers are unavailable.
				if r.Method == http.MethodHead {
					w.WriteHeader(http.StatusOK)
					return
				}
				r, cancel := operator.WithDeadline(r)
				defer cancel()
				// The operator of this workspace may wake and unlock its own devices.
				r = r.WithContext(control.WithWorkspacePrepareOwner(r.Context(), owner))
				id := mux.Vars(r)["id"]
				q := request{Request: r, owner: owner, id: id, token: r.Header.Get(LeaseHeader)}
				if len(id) > 512 || len(r.Header.Values(LeaseHeader)) > 1 || (q.token != "" && !validID(q.token)) || (r.Method == http.MethodPost && r.URL.RawQuery != "") {
					refuse(w, errInvalid)
					return
				}
				// Resolve the private controller before routing any operation.
				// A service copy retains the one shared recorder and viewer registry.
				selected := s
				if guest := s.guests.Resolve(owner, id); guest != nil {
					scoped := *s
					scoped.native, scoped.viewers, scoped.guest = guest.Controller, guest.Viewers, guest
					selected = &scoped
					ctx, cancel := context.WithCancel(r.Context())
					stop := context.AfterFunc(guest.Context, cancel)
					defer stop()
					defer cancel()
					q.Request = r.WithContext(ctx)
				} else if desktop := s.native.LocalDesktop(r.Context()); desktop != nil && (rt.id == "list" || id == desktop.ID()) {
					q.desktop = desktop
				} else if tab := s.chrome.Resolve(owner, id); tab != nil {
					switch rt.id {
					case "state", "frame", "input", "claim", "release", "navigate", "navigation-history", "close":
						q.tab = tab
					default:
						refuse(w, errUnsupported)
						return
					}
				} else if validID(id) && s.agentTabs != nil {
					if _, owned := s.agentTabs.OperatorTab(owner, id); owned {
						switch rt.id {
						case "state", "frame", "activity", "input", "claim", "release", "take_control", "navigate", "navigation-history", "close":
							q.agentTab = true
						default:
							refuse(w, errUnsupported)
							return
						}
					} else {
						q.browserID = uuid.MustParse(id)
					}
				} else if validID(id) {
					q.browserID = uuid.MustParse(id)
				}
				if (rt.id == "browser" || q.browser()) && s.browsers == nil {
					refuse(w, browser.ErrUnavailable)
					return
				}
				q.Body = http.MaxBytesReader(w, r.Body, 16<<10)
				value, err := rt.call(selected, w, q)
				if err != nil {
					refuse(w, err)
					return
				}
				if value != nil {
					respond(w, http.StatusOK, value)
				}
			}).Methods(rt.method)
		}
	}}
}

func validID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

func decode(q request, dst any) error {
	payload, err := io.ReadAll(q.Body)
	payload = bytes.TrimSpace(payload)
	if err != nil || len(payload) < 2 || payload[0] != '{' {
		return errInvalid
	}
	d := json.NewDecoder(bytes.NewReader(payload))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(new(any)) != io.EOF {
		return errInvalid
	}
	return nil
}

func empty(q request) error {
	var body struct{}
	if q.Body == nil || q.Body == http.NoBody || q.ContentLength == 0 {
		return nil
	}
	return decode(q, &body)
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	respond(w, status, map[string]string{"code": code, "message": message})
}

var (
	errInvalid     = errors.New("invalid surface request")
	errUnsupported = errors.New("unsupported surface capability")
	errInactive    = errors.New("recording is not active for this control turn")
	errNoGrant     = errors.New("the suspended run is no longer authorized")
)

const credentialStoreUnavailable = "credential_store_unavailable"

func storeUnavailable(err error) bool {
	return errors.Is(err, credentialauthority.ErrProviderAbsent) || errors.Is(err, credentialauthority.ErrProviderUnavailable)
}

func refuse(w http.ResponseWriter, err error) {
	switch {
	case storeUnavailable(err):
		fail(w, http.StatusServiceUnavailable, credentialStoreUnavailable, "Unlock the device's credential store and retry. Linux requires Secret Service and secret-tool.")
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, control.ErrDeviceTargetUnknown), errors.Is(err, control.ErrAndroidEmulatorUnknown), errors.Is(err, browser.ErrNotFound), errors.Is(err, devicehistory.ErrCheckpointNotFound):
		fail(w, 404, "not_found", "The selected surface or item is unavailable in this workspace.")
	case errors.Is(err, control.ErrDesktopSharingDeclined):
		fail(w, http.StatusConflict, "desktop_sharing_declined", control.ErrDesktopSharingDeclined.Error())
	case errors.Is(err, errGuestCapacity):
		fail(w, 409, "guest_capacity", "The local guest slots are in use. Close a temporary Android guest or try again later.")
	case errors.Is(err, errInvalid), errors.Is(err, control.ErrDeviceTargetInput), errors.Is(err, control.ErrDeviceTargetHandoff), errors.Is(err, browser.ErrInvalid):
		fail(w, 400, "invalid_request", "Check the requested action and its parameters.")
	case errors.Is(err, driver.ErrNavigationUnavailable):
		fail(w, 409, "navigation_unavailable", "That history entry is unavailable in this tab.")
	case errors.Is(err, browser.ErrCreateConflict):
		fail(w, 409, "creation_conflict", "This request already created a different browser.")
	case errors.Is(err, errNoGrant):
		fail(w, 403, "grant_required", "The interrupted turn needs a current Agent Manager grant.")
	case agentaccess.IsCredentialRejected(err):
		fail(w, 403, "grant_required", "The browser run credential has expired or been revoked.")
	case agentaccess.IsPermissionDenied(err):
		fail(w, 403, "permission_denied", "The current browser grant does not allow that action.")
	case errors.Is(err, errUnsupported), errors.Is(err, control.ErrDeviceTargetPrepareForbidden):
		fail(w, 409, "unsupported", "This action is unavailable on the selected surface.")
	case errors.Is(err, control.ErrDeviceTargetLocked):
		fail(w, 409, "unlock_required", "This device is locked. Save its unlock method to open it from here.")
	case errors.Is(err, control.ErrDeviceTargetUnlockRejected):
		fail(w, 409, "unlock_rejected", "The device did not accept the saved code. Save the current one before trying again.")
	case errors.Is(err, errInactive):
		fail(w, 409, "recording_inactive", "This turn has no active recording.")
	case errors.Is(err, control.ErrDeviceTargetBusy), errors.Is(err, browser.ErrClaimed), errors.Is(err, control.ErrAndroidEmulatorBusy):
		fail(w, 409, "control_busy", "Another driver is active or releasing input.")
	case errors.Is(err, control.ErrPortalLauncherUnavailable):
		fail(w, http.StatusConflict, "launcher_unavailable", err.Error())
	case errors.Is(err, control.ErrPortalLauncherNotInstalled), errors.Is(err, control.ErrPortalLauncherNoFallbackHome), errors.Is(err, control.ErrPortalLauncherAction), errors.Is(err, control.ErrPortalLauncherActionFailed):
		fail(w, http.StatusConflict, "launcher_action_failed", err.Error())
	case errors.Is(err, control.ErrDeviceTargetLease), errors.Is(err, browser.ErrLease):
		fail(w, 409, "lease_invalid", "This control turn has ended. Claim control again.")
	case errors.Is(err, control.ErrDeviceTargetFrame), errors.Is(err, browser.ErrViewportChanged):
		fail(w, 409, "frame_changed", "The display changed. Wait for the next frame before sending input.")
	case errors.Is(err, browser.ErrOriginChanged):
		fail(w, 409, "origin_changed", browser.ErrOriginChanged.Error())
	case errors.Is(err, browser.ErrOffline):
		fail(w, 409, "offline", "Open this browser to reconnect.")
	case errors.Is(err, control.ErrDeviceTargetInputUncertain):
		fail(w, 422, "input_uncertain", control.ErrDeviceTargetInputUncertain.Error())
	default:
		fail(w, 503, "unavailable", "The provider could not complete this action. Check the surface before retrying.")
	}
}
