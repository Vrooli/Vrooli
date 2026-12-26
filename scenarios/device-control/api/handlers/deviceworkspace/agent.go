package deviceworkspace

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	agentPath     = Path + "/{id}/agent"
	ControlHeader = "X-Device-Target-Control"
	FrameHeader   = "X-Device-Target-Frame"
)

var agentTargetID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

var AgentEndpoints = []module.EndpointDescriptor{
	{ID: "device_target_agent_emulator", Path: Path + "/agent/emulator", Method: "POST", Summary: "Open a fresh temporary emulator for the current Agent Manager run", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_agent_attach", Path: agentPath + "/attach", Method: "POST", Summary: "Attach the current run to its assigned device or request a reviewed desktop turn", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_agent_frame", Path: agentPath + "/frame", Method: "GET", Summary: "Observe the assigned device frame during the current agent turn", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "The native PNG is returned without a JSON encoding round trip.",
	}},
	{ID: "device_target_agent_input", Path: agentPath + "/input", Method: "POST", Summary: "Send a bounded gesture or navigation action in the current turn", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_agent_release", Path: agentPath + "/release", Method: "POST", Summary: "Release the turn and retire an isolated guest, leaving shared devices running", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
}

type AgentTargetService interface {
	DeviceTargetAgentTurn(context.Context, string) (control.DeviceTargetRunBinding, string, error)
	GetDeviceTarget(context.Context, string, string) (control.DeviceTarget, error)
	ObserveDeviceTarget(context.Context, string) (strategy.Frame, error)
	WithDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string, func(context.Context) error) error
	InputDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string, control.DeviceTargetInput) error
	ReleaseDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string) error
	QueueDeviceTargetCheckpoint(context.Context, control.DeviceTargetRunBinding, string, string, func(context.Context) error)
}

func AgentModule(service AgentTargetService, authority AgentRunAuthority) module.Module {
	return module.Module{Name: "device-workspace-agent", Endpoints: AgentEndpoints, Mount: func(router *mux.Router) {
		frames := make(chan struct{}, 4)
		router.HandleFunc(Path+"/agent/emulator", agentEmulator(authority)).Methods(http.MethodPost)
		mount := func(action, method string, handle agentTargetHandler) {
			router.Handle(agentPath+"/"+action, requireAgent(service, authority, action, handle)).Methods(method)
		}
		mount("attach", http.MethodPost,
			func(w http.ResponseWriter, r *http.Request, t agentTurn) {
				if t.desktop != nil {
					target, err := t.desktop.Attach(r.Context())
					if err != nil {
						writeError(w, err)
						return
					}
					writeJSON(w, http.StatusOK, target)
					return
				}
				service, binding, controlID := t.service, t.binding, t.epoch
				var target control.DeviceTarget
				err := service.WithDeviceTargetAgent(r.Context(), binding, controlID, func(ctx context.Context) error {
					var err error
					target, err = service.GetDeviceTarget(ctx, binding.TargetID, binding.Owner)
					if err == nil && target.ControlID != controlID {
						return control.ErrDeviceTargetLease
					}
					if err == nil && !target.CanControl {
						return control.ErrDeviceTargetUnavailable
					}
					return err
				})
				if err != nil {
					writeError(w, err)
					return
				}
				service.QueueDeviceTargetCheckpoint(r.Context(), binding, controlID, "attach", t.verify)
				writeJSON(w, http.StatusOK, target)
			})
		mount("frame", http.MethodGet,
			func(w http.ResponseWriter, r *http.Request, t agentTurn) {
				select {
				case frames <- struct{}{}:
					defer func() { <-frames }()
				default:
					writeError(w, control.ErrDeviceTargetUnavailable)
					return
				}
				var frame strategy.Frame
				var err error
				if t.desktop != nil {
					revision := r.Header.Get(FrameHeader)
					if revision == "" {
						revision = uuid.NewString()
					}
					frame, err = t.desktop.Observe(r.Context(), revision)
					if err == nil {
						w.Header().Set("X-Surface-Frame-Revision", frame.Revision)
					}
				} else {
					err = t.service.WithDeviceTargetAgent(r.Context(), t.binding, t.epoch, func(ctx context.Context) error {
						var observeErr error
						frame, observeErr = t.service.ObserveDeviceTarget(ctx, t.binding.TargetID)
						return observeErr
					})
				}
				if err != nil {
					writeError(w, err)
					return
				}
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Length", strconv.Itoa(len(frame.Bytes)))
				_, _ = w.Write(frame.Bytes)
			})
		mount("input", http.MethodPost,
			func(w http.ResponseWriter, r *http.Request, t agentTurn) {
				input, err := decodeDeviceTargetInput(http.MaxBytesReader(w, r.Body, 16<<10))
				if err != nil {
					writeError(w, err)
					return
				}
				if t.desktop != nil {
					err = t.desktop.Input(r.Context(), r.Header.Get(FrameHeader), input)
				} else {
					err = t.service.InputDeviceTargetAgent(r.Context(), t.binding, t.epoch, input)
					if err == nil {
						t.service.QueueDeviceTargetCheckpoint(r.Context(), t.binding, t.epoch, input.Kind, t.verify)
					}
				}
				if err != nil {
					writeError(w, err)
					return
				}

				w.WriteHeader(http.StatusNoContent)
			})
		mount("release", http.MethodPost,
			func(w http.ResponseWriter, r *http.Request, t agentTurn) {
				if t.desktop != nil {
					if err := t.desktop.Release(r.Context()); err != nil {
						writeError(w, err)
						return
					}
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if err := t.service.ReleaseDeviceTargetAgent(r.Context(), t.binding, t.epoch); err != nil {
					writeError(w, err)
					return
				}
				if err := authority.StopIsolated(t.binding); err != nil {
					writeRefusal(w, http.StatusServiceUnavailable, "guest_cleanup_unverified", "Control ended, but the temporary emulator did not confirm cleanup.")
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
	}}
}

type agentTurn struct {
	service AgentTargetService
	desktop *control.DesktopAgentTurn
	binding control.DeviceTargetRunBinding
	epoch   string
	verify  func(context.Context) error
}
type agentTargetHandler func(http.ResponseWriter, *http.Request, agentTurn)

type desktopAgentProvider interface {
	CurrentDesktopAgent(context.Context) *control.DesktopAgentTurn
	RequestDesktopTurn(context.Context, control.DeviceTargetRunBinding) (*control.TurnRequest, error)
}

func agentTargetCredential(header http.Header) (string, bool) {
	ordinary := header.Values(cliutil.HeaderAgentIdentityToken)
	native := header.Values(cliutil.HeaderWorkspaceTargetCredential)
	if len(ordinary)+len(native) != 1 {
		return "", false
	}
	tokens := ordinary
	if len(native) == 1 {
		tokens = native
	}
	token := strings.TrimSpace(tokens[0])
	return token, token != "" && len(tokens[0]) <= 16<<10 && !strings.Contains(token, ",") &&
		cliutil.IsWorkspaceTargetCredential(token) == (len(native) == 1)
}

func requireAgent(service AgentTargetService, authority AgentRunAuthority, action string, next agentTargetHandler) http.Handler {
	attaching := action == "attach"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if service == nil || authority == nil {
			writeRefusal(w, http.StatusServiceUnavailable, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
			return
		}
		identity, ok := agentTargetCredential(r.Header)
		if !ok {
			writeRefusal(w, http.StatusUnauthorized, "agent_identity_required", "A single active Agent Manager credential is required")
			return
		}
		target := mux.Vars(r)["id"]
		if !agentTargetID.MatchString(target) {
			writeRefusal(w, http.StatusBadRequest, "invalid_target", "An exact device target ID is required")
			return
		}
		var controlID string
		epochs := r.Header.Values(ControlHeader)
		if attaching {
			if len(epochs) != 0 {
				writeError(w, control.ErrDeviceTargetLease)
				return
			}
		} else {
			if len(epochs) != 1 {
				writeError(w, control.ErrDeviceTargetLease)
				return
			}
			epoch, err := uuid.Parse(epochs[0])
			if err != nil || epoch == uuid.Nil || epoch.String() != epochs[0] {
				writeError(w, control.ErrDeviceTargetLease)
				return
			}
			controlID = epochs[0]
		}
		if r.URL.RawQuery != "" || (action != "input" && r.ContentLength != 0) {
			writeError(w, control.ErrDeviceTargetInput)
			return
		}
		if frames := r.Header.Values(FrameHeader); len(frames) != 0 {
			revision, err := uuid.Parse(frames[0])
			if target != hostdesktop.ID || len(frames) != 1 || err != nil || revision == uuid.Nil || revision.String() != frames[0] ||
				(action != "frame" && action != "input") {
				writeError(w, control.ErrDeviceTargetFrame)
				return
			}
		}
		var t agentTurn
		var err error
		if target == hostdesktop.ID {
			t.desktop = resolveDesktopTurn(w, r, service, authority, identity, attaching)
			if t.desktop == nil {
				return
			}
			t.binding, t.epoch = t.desktop.Binding(), t.desktop.ID()
		} else {
			t.service = authority.targetService(target, service)
			t.binding, t.epoch, err = t.service.DeviceTargetAgentTurn(r.Context(), target)
		}
		binding := t.binding
		if err != nil || binding.TargetID != target {
			if attaching && t.desktop == nil {
				requested, requestErr := authority.requestGuestTurn(r.Context(), target, identity)
				if requested != nil {
					writeRefusal(w, http.StatusForbidden, "owner_approval_pending", "Run "+requested.RunID+" requested a turn. Ask the owner to match this run in Live and approve it, then retry attach.")
					return
				}
				if errors.Is(requestErr, ErrAgentRunUnavailable) {
					writeRefusal(w, http.StatusServiceUnavailable, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
					return
				}
			}
			writeRefusal(w, http.StatusForbidden, "agent_turn_refused", ErrAgentRunRefused.Error())
			return
		}
		verify := func(ctx context.Context) error {
			return authority.VerifyDeviceTargetGrant(ctx, identity, binding)
		}
		if err := verify(r.Context()); err != nil {
			if errors.Is(err, ErrAgentRunRefused) {
				message := ErrAgentRunRefused.Error()
				if t.desktop != nil {
					message = "Only the Web Console run approved at this computer can use this desktop turn."
				}
				writeRefusal(w, http.StatusForbidden, "agent_turn_refused", message)
			} else {
				writeRefusal(w, http.StatusServiceUnavailable, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
			}
			return
		}
		if !attaching && controlID != t.epoch {
			writeError(w, control.ErrDeviceTargetLease)
			return
		}
		t.verify = verify
		next(w, r, t)
	})
}

// A desktop invitation proves eligibility only. The control handle, frame
// and input routes remain closed until the local person shares that display.
func resolveDesktopTurn(w http.ResponseWriter, r *http.Request, service AgentTargetService, authority AgentRunAuthority, identity string, attaching bool) *control.DesktopAgentTurn {
	provider, ok := service.(desktopAgentProvider)
	if !ok || cliutil.IsWorkspaceTargetCredential(identity) {
		writeRefusal(w, http.StatusForbidden, "agent_turn_refused", "A current Web Console run and desktop approval are required.")
		return nil
	}
	if turn := provider.CurrentDesktopAgent(r.Context()); turn != nil {
		return turn
	}
	if attaching {
		decision, err := authority.desktopCandidate(r.Context(), identity)
		if errors.Is(err, ErrAgentRunUnavailable) {
			writeRefusal(w, http.StatusServiceUnavailable, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
			return nil
		}
		if err == nil {
			pending, err := provider.RequestDesktopTurn(r.Context(), decision)
			if err == nil {
				writeRefusal(w, http.StatusForbidden, "owner_approval_pending", "Run "+pending.RunID+" requested a short desktop turn. Ask the person at this computer to review it in Device Control, then retry attach.")
				return nil
			}
		}
	}
	writeRefusal(w, http.StatusForbidden, "agent_turn_refused", "No desktop turn is active. An eligible Web Console run can request access with device-control agent attach host-desktop.")
	return nil
}
