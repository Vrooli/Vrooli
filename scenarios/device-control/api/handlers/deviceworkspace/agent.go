package deviceworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"device-control/internal/control"
	"device-control/internal/module"
	"device-control/strategy"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	agentPath     = Path + "/{id}/agent"
	ControlHeader = "X-Device-Target-Control"
)

var agentTargetID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

var AgentEndpoints = []module.EndpointDescriptor{
	{ID: "device_target_agent_attach", Path: agentPath + "/attach", Method: "POST", Summary: "Attach the current run to its assigned Android target turn", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_agent_frame", Path: agentPath + "/frame", Method: "GET", Summary: "Observe the Android frame during the current agent turn", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "The native PNG is returned without a JSON encoding round trip.",
	}},
	{ID: "device_target_agent_tap", Path: agentPath + "/tap", Method: "POST", Summary: "Tap one bounded point during the current agent turn", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_agent_release", Path: agentPath + "/release", Method: "POST", Summary: "End the current agent turn without closing the device", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
}

type AgentTargetService interface {
	DeviceTargetAgentTurn(context.Context, string) (control.DeviceTargetRunBinding, string, error)
	GetDeviceTarget(context.Context, string, string) (control.DeviceTarget, error)
	ObserveDeviceTarget(context.Context, string) (strategy.Frame, error)
	WithDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string, func(context.Context) error) error
	TapDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string, control.DeviceTargetTap) error
	ReleaseDeviceTargetAgent(context.Context, control.DeviceTargetRunBinding, string) error
	QueueDeviceTargetCheckpoint(context.Context, control.DeviceTargetRunBinding, string, string, func(context.Context) error)
}

func AgentModule(service AgentTargetService, authority AgentRunAuthority) module.Module {
	return module.Module{Name: "device-workspace-agent", Endpoints: AgentEndpoints, Mount: func(router *mux.Router) {
		frames := make(chan struct{}, 4)
		router.Handle(agentPath+"/attach", requireAgent(service, authority, true,
			func(w http.ResponseWriter, r *http.Request, binding control.DeviceTargetRunBinding, controlID string, verify func(context.Context) error) {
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
				service.QueueDeviceTargetCheckpoint(r.Context(), binding, controlID, "attach", verify)
				writeJSON(w, http.StatusOK, target)
			})).Methods(http.MethodPost)
		router.Handle(agentPath+"/frame", requireAgent(service, authority, false,
			func(w http.ResponseWriter, r *http.Request, binding control.DeviceTargetRunBinding, controlID string, _ func(context.Context) error) {
				select {
				case frames <- struct{}{}:
					defer func() { <-frames }()
				default:
					writeError(w, control.ErrDeviceTargetUnavailable)
					return
				}
				var frame strategy.Frame
				err := service.WithDeviceTargetAgent(r.Context(), binding, controlID, func(ctx context.Context) error {
					var observeErr error
					frame, observeErr = service.ObserveDeviceTarget(ctx, binding.TargetID)
					return observeErr
				})
				if err != nil {
					writeError(w, err)
					return
				}
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Length", strconv.Itoa(len(frame.Bytes)))
				_, _ = w.Write(frame.Bytes)
			})).Methods(http.MethodGet)
		router.Handle(agentPath+"/tap", requireAgent(service, authority, false,
			func(w http.ResponseWriter, r *http.Request, binding control.DeviceTargetRunBinding, controlID string, verify func(context.Context) error) {
				var tap control.DeviceTargetTap
				decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
				decoder.DisallowUnknownFields()
				if decoder.Decode(&tap) != nil || decoder.Decode(new(any)) != io.EOF {
					writeError(w, control.ErrDeviceTargetTap)
					return
				}
				if err := service.TapDeviceTargetAgent(r.Context(), binding, controlID, tap); err != nil {
					writeError(w, err)
					return
				}
				service.QueueDeviceTargetCheckpoint(r.Context(), binding, controlID, "tap", verify)
				w.WriteHeader(http.StatusNoContent)
			})).Methods(http.MethodPost)
		router.Handle(agentPath+"/release", requireAgent(service, authority, false,
			func(w http.ResponseWriter, r *http.Request, binding control.DeviceTargetRunBinding, controlID string, _ func(context.Context) error) {
				if err := service.ReleaseDeviceTargetAgent(r.Context(), binding, controlID); err != nil {
					writeError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})).Methods(http.MethodPost)
	}}
}

type agentTargetHandler func(http.ResponseWriter, *http.Request, control.DeviceTargetRunBinding, string, func(context.Context) error)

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

func requireAgent(service AgentTargetService, authority AgentRunAuthority, attaching bool, next agentTargetHandler) http.Handler {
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
			writeRefusal(w, http.StatusBadRequest, "invalid_target", "An exact Android target ID is required")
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
		binding, admittedEpoch, err := service.DeviceTargetAgentTurn(r.Context(), target)
		if err != nil || binding.TargetID != target {
			writeRefusal(w, http.StatusForbidden, "agent_turn_refused", ErrAgentRunRefused.Error())
			return
		}
		verify := func(ctx context.Context) error {
			return authority.VerifyDeviceTargetGrant(ctx, identity, binding)
		}
		if err := verify(r.Context()); err != nil {
			if errors.Is(err, ErrAgentRunRefused) {
				writeRefusal(w, http.StatusForbidden, "agent_turn_refused", ErrAgentRunRefused.Error())
			} else {
				writeRefusal(w, http.StatusServiceUnavailable, "agent_authority_unavailable", ErrAgentRunUnavailable.Error())
			}
			return
		}
		if attaching {
			controlID = admittedEpoch
		}
		next(w, r, binding, controlID, verify)
	})
}
