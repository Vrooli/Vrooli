// Package deviceworkspace serves the native Android target contract for the
// verified Web Console gateway.
package deviceworkspace

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/principalrole"
)

const (
	Path          = "/api/v1/device/targets"
	OwnerHeader   = "X-Device-Target-Owner"
	LeaseHeader   = "X-Device-Target-Lease"
	PrepareHeader = "X-Device-Target-Human-Write"
)

var GatewayRole = principalrole.NewRole("scenario-authenticator:device-control", "device-control:device-targets.manage",
	"device-control", "-device-targets", "device targets gateway")

var Endpoints = []module.EndpointDescriptor{
	{ID: "device_targets_list", Path: Path, Method: "GET", Summary: "List local Android workspace targets", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_emulators_list", Path: Path + "/emulators", Method: "GET", Summary: "List configured Android virtual devices", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_emulator_boot_begin", Path: Path + "/emulators/{id}/boot", Method: "POST", Summary: "Start or join an Android emulator boot operation", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_emulator_boot_status", Path: Path + "/emulators/{id}/boot", Method: "GET", Summary: "Read an Android emulator boot operation", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_physical_discover", Path: Path + "/physical", Method: "GET", Summary: "Discover local physical Android devices", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_physical_reconnect", Path: Path + "/{id}/reconnect", Method: "POST", Summary: "Recover a known local Android device or emulator", Category: "devices", RESTException: &module.RESTException{
		Reason:        module.RESTReasonThirdPartyShape,
		Note:          "The workspace gateway uses an empty POST to recover the selected owner-managed transport.",
		ProtoPayloads: module.ThirdPartyJSONREST("GET").ProtoPayloads,
	}},
	{ID: "device_emulator_start", Path: Path + "/emulators/{id}/start", Method: "POST", Summary: "Start a configured Android virtual device", Category: "devices", RESTException: &module.RESTException{
		Reason:        module.RESTReasonThirdPartyShape,
		Note:          "Resource-backed JSON projection remains REST until its proto envelope is published.",
		ProtoPayloads: module.ThirdPartyJSONREST("GET").ProtoPayloads,
	}},
	{ID: "device_target_state", Path: Path + "/{id}/state", Method: "GET", Summary: "Read a native Android target and current controller", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_target_ready", Path: Path + "/{id}/ready", Method: "POST", Summary: "Prepare the owner's physical Android target", Category: "devices", RESTException: &module.RESTException{
		Reason:        module.RESTReasonThirdPartyShape,
		Note:          "The verified workspace gateway uses an empty POST to prepare one exact owner-bound physical Android target.",
		ProtoPayloads: module.ThirdPartyJSONREST("GET").ProtoPayloads,
	}},
	{ID: "device_target_frame", Path: Path + "/{id}/frame", Method: "GET", Summary: "Observe a native Android frame without taking control", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "An ephemeral PNG body is decoded directly by the browser image surface.",
	}},
	{ID: "device_target_frame_stream", Path: Path + "/{id}/frame-stream", Method: "GET", Summary: "Stream a native Android display without taking control", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "An ephemeral binary feed carries bounded JPEG frames and logical Android input dimensions.",
	}},
	{ID: "device_target_activity", Path: Path + "/{id}/activity", Method: "GET", Summary: "Watch transient input feedback for the current Android agent turn", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "The selected device viewer consumes a live NDJSON stream of value-free agent contacts. It has no history.",
	}},
	{ID: "device_target_h264_stream", Path: Path + "/{id}/h264-stream", Method: "GET", Summary: "Stream encoded Android pictures without taking control", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "An ephemeral binary feed carries bounded H.264 pictures with keyframe flags and host receipt times.",
	}},
	{ID: "device_target_claim", Path: Path + "/{id}/claim", Method: "POST", Summary: "Claim or renew exclusive native Android input", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_share", Path: Path + "/{id}/share", Method: "POST", Summary: "Share exclusive native Android input with a verified run", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_take_control", Path: Path + "/{id}/take-control", Method: "POST", Summary: "Take back exclusive native Android input from a run", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_return", Path: Path + "/{id}/return", Method: "POST", Summary: "Return native Android input to the interrupted run", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_release", Path: Path + "/{id}/release", Method: "POST", Summary: "Release the current native Android input lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "device_target_input", Path: Path + "/{id}/input", Method: "POST", Summary: "Send a screen gesture or controller action under the current human lease", Category: "devices", RESTException: module.ThirdPartyJSONREST("POST")},
}

type emulatorLifecycle interface {
	List(context.Context) ([]control.AndroidEmulatorProfile, error)
	Start(context.Context, string) (control.AndroidEmulatorBoot, error)
}

type RunStatusChecker func(context.Context, control.DeviceTargetRunBinding) (bool, error)

func Module(service *control.Service, verifier authn.TokenVerifier) module.Module {
	return ModuleWithRunStatus(service, verifier, nil, NewViewers(service))
}

func ModuleWithRunStatus(service *control.Service, verifier authn.TokenVerifier, status RunStatusChecker, viewers *Viewers) module.Module {
	return moduleWithEmulators(service, verifier, control.AndroidEmulators{}, status, viewers)
}

func moduleWithEmulators(service *control.Service, verifier authn.TokenVerifier, emulators emulatorLifecycle, status RunStatusChecker, viewers *Viewers) module.Module {
	return module.Module{Name: "device-workspace", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		mountHandoff(router, service, verifier)
		mountHistory(router, service, func(next gatewayHandler) http.Handler {
			return requireGateway(service, verifier, next)
		})
		router.Handle(Path, requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, _, _ string) {
			targets, pending := service.DeviceTargetSnapshot(r.Context(), owner)
			writeJSON(w, http.StatusOK, struct {
				Targets          []control.DeviceTarget `json:"targets"`
				DiscoveryPending bool                   `json:"discovery_pending,omitempty"`
			}{Targets: targets, DiscoveryPending: pending})
		})).Methods(http.MethodGet)
		router.Handle(Path+"/physical", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, _, _ string) {
			targets, err := service.DiscoverPhysicalDeviceTargets(r.Context(), owner)
			if err != nil && targets == nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"targets": targets, "discovery_available": err == nil})
		})).Methods(http.MethodGet)
		router.Handle(Path+"/{id}/reconnect", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			target, err := service.ReconnectDeviceTarget(r.Context(), id, owner)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, target)
		})).Methods(http.MethodPost)
		router.Handle(Path+"/{id}/ready", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			body, err := io.ReadAll(io.LimitReader(r.Body, 1))
			if err != nil || len(body) != 0 || r.URL.RawQuery != "" {
				writeRefusal(w, http.StatusBadRequest, "invalid_prepare", "Screen preparation requires an empty request")
				return
			}
			target, err := service.PrepareDeviceTarget(r.Context(), id, owner)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, target)
		})).Methods(http.MethodPost)
		router.Handle(Path+"/emulators", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, _, _, _ string) {
			profiles, err := emulators.List(r.Context())
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"emulators": profiles})
		})).Methods(http.MethodGet)
		router.Handle(Path+"/emulators/{id}/boot", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			body, err := io.ReadAll(io.LimitReader(r.Body, 1))
			if err != nil || len(body) != 0 || r.URL.RawQuery != "" {
				writeRefusal(w, http.StatusBadRequest, "invalid_emulator_boot", "Emulator boot requires an empty request")
				return
			}
			receipt, err := service.BeginAndroidEmulatorBoot(r.Context(), owner, id, emulators.Start)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, receipt)
		})).Methods(http.MethodPost)
		router.Handle(Path+"/emulators/{id}/boot", requireGateway(service, verifier, func(w http.ResponseWriter, _ *http.Request, owner, id, _ string) {
			receipt, ok := service.AndroidEmulatorBootStatus(owner, id)
			if !ok {
				writeRefusal(w, http.StatusNotFound, "unknown_emulator_boot", "Emulator boot operation not found")
				return
			}
			writeJSON(w, http.StatusOK, receipt)
		})).Methods(http.MethodGet)
		router.Handle(Path+"/emulators/{id}/start", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			ctx, cancel := context.WithTimeout(r.Context(), 140*time.Second)
			defer cancel()
			target, err := service.StartAndroidEmulator(ctx, owner, id, emulators.Start)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"target": target})
		})).Methods(http.MethodPost)
		router.Handle(Path+"/{id}/state", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			if status != nil {
				// Temporary authority failure preserves the turn. The agent
				// boundary still fails closed on any unverified operation.
				_ = service.ReconcileDeviceTargetAgent(r.Context(), id, owner, status)
			}
			target, err := service.GetDeviceTarget(r.Context(), id, owner)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, target)
		})).Methods(http.MethodGet)
		for path, serve := range map[string]func(http.ResponseWriter, *http.Request, string){
			"frame": viewers.ServeFrame, "frame-stream": viewers.ServeFrames, "h264-stream": viewers.ServeH264,
		} {
			router.Handle(Path+"/{id}/"+path, requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, _, id, _ string) {
				serve(w, r, id)
			})).Methods(http.MethodGet)
		}
		router.Handle(Path+"/{id}/activity", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
			if r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.Header.Values(LeaseHeader)) != 0 || len(r.Header.Values(ControlHeader)) != 0 {
				writeError(w, control.ErrDeviceTargetInput)
				return
			}
			sub, err := service.SubscribeDeviceTargetActivity(r.Context(), id, owner, status)
			if err != nil {
				writeError(w, err)
				return
			}
			sub.ServeHTTP(w, r)
		})).Methods(http.MethodGet)
		router.Handle(Path+"/{id}/claim", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, token string) {
			target, err := service.ClaimDeviceTarget(r.Context(), id, owner, token)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, target)
		})).Methods(http.MethodPost)
		router.Handle(Path+"/{id}/release", requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, token string) {
			if err := service.ReleaseDeviceTarget(r.Context(), id, owner, token); err != nil {
				writeError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})).Methods(http.MethodPost)
		router.Handle(Path+"/{id}/input", requireGateway(service, verifier, deviceTargetInput(service))).Methods(http.MethodPost)
	}}
}

type gatewayHandler func(http.ResponseWriter, *http.Request, string, string, string)

type localGatewayKey struct{}

// LocalGatewayHandler mounts the same workspace routes for the private
// transport. The listener must authenticate the Web Console process before
// dispatch. Request headers never select local admission.
func LocalGatewayHandler(workspace module.Module) http.Handler {
	router := mux.NewRouter()
	workspace.Mount(router)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), localGatewayKey{}, true)
		router.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireGateway(service *control.Service, verifier authn.TokenVerifier, next gatewayHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		local := r.Context().Value(localGatewayKey{}) == true
		if service == nil || (!local && verifier == nil) {
			writeRefusal(w, http.StatusServiceUnavailable, "unavailable", "Android workspace is unavailable")
			return
		}
		if !local {
			verifyCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			source, err := GatewayRole.VerifiedSource(verifyCtx, verifier, r.Header)
			cancel()
			if err != nil && !errors.Is(err, principalrole.ErrRefused) {
				writeRefusal(w, http.StatusUnauthorized, "identity_required", "Verified workspace gateway identity is required")
				return
			}
			if err != nil || source != "web-console" {
				writeRefusal(w, http.StatusForbidden, "gateway_refused", "Android workspace gateway is not authorized")
				return
			}
		}
		owner := r.Header.Get(OwnerHeader)
		rawOwner, err := hex.DecodeString(owner)
		if err != nil || len(rawOwner) != 32 || hex.EncodeToString(rawOwner) != owner || len(r.Header.Values(OwnerHeader)) != 1 {
			writeRefusal(w, http.StatusBadRequest, "invalid_owner", "Workspace owner is invalid")
			return
		}
		id := mux.Vars(r)["id"]
		token := r.Header.Get(LeaseHeader)
		if token != "" {
			parsed, err := uuid.Parse(token)
			if err != nil || parsed == uuid.Nil || parsed.String() != token || len(r.Header.Values(LeaseHeader)) != 1 {
				writeError(w, control.ErrDeviceTargetLease)
				return
			}
		}
		if local {
			prepareOwner := ""
			if r.Header.Get(PrepareHeader) == "1" && len(r.Header.Values(PrepareHeader)) == 1 {
				prepareOwner = owner
			}
			r = r.WithContext(control.WithWorkspacePrepareOwner(r.Context(), prepareOwner))
		}
		next(w, r, owner, id, token)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeRefusal(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, control.ErrAndroidEmulatorUnknown):
		writeRefusal(w, http.StatusNotFound, "unknown_emulator", control.ErrAndroidEmulatorUnknown.Error())
	case errors.Is(err, control.ErrAndroidEmulatorBusy):
		writeRefusal(w, http.StatusConflict, "emulator_busy", control.ErrAndroidEmulatorBusy.Error())
	case errors.Is(err, control.ErrAndroidEmulatorUnavailable):
		writeRefusal(w, http.StatusServiceUnavailable, "emulator_unavailable", control.ErrAndroidEmulatorUnavailable.Error())
	case errors.Is(err, control.ErrDeviceTargetUnknown):
		writeRefusal(w, http.StatusNotFound, "unknown_target", control.ErrDeviceTargetUnknown.Error())
	case errors.Is(err, control.ErrDeviceTargetPrepareForbidden):
		writeRefusal(w, http.StatusForbidden, "prepare_forbidden", control.ErrDeviceTargetPrepareForbidden.Error())
	case errors.Is(err, control.ErrDeviceTargetInputUncertain):
		writeRefusal(w, http.StatusUnprocessableEntity, "input_uncertain", control.ErrDeviceTargetInputUncertain.Error())
	case errors.Is(err, control.ErrDesktopSharingDeclined):
		writeRefusal(w, http.StatusConflict, "desktop_sharing_declined", control.ErrDesktopSharingDeclined.Error())
	case errors.Is(err, control.ErrDeviceTargetUnavailable):
		writeRefusal(w, http.StatusServiceUnavailable, "target_unavailable", control.ErrDeviceTargetUnavailable.Error())
	case errors.Is(err, control.ErrDeviceTargetBusy):
		writeRefusal(w, http.StatusConflict, "control_busy", control.ErrDeviceTargetBusy.Error())
	case errors.Is(err, control.ErrDeviceTargetLease):
		writeRefusal(w, http.StatusConflict, "lease_invalid", control.ErrDeviceTargetLease.Error())
	case errors.Is(err, control.ErrDeviceTargetInput):
		writeRefusal(w, http.StatusBadRequest, "invalid_input", control.ErrDeviceTargetInput.Error())
	case errors.Is(err, control.ErrDeviceTargetHandoff):
		writeRefusal(w, http.StatusBadRequest, "invalid_handoff", control.ErrDeviceTargetHandoff.Error())
	case errors.Is(err, control.ErrDeviceTargetFrame):
		writeRefusal(w, http.StatusConflict, "frame_changed", control.ErrDeviceTargetFrame.Error())
	default:
		writeRefusal(w, http.StatusServiceUnavailable, "unavailable", "Android workspace is unavailable")
	}
}
