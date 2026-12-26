package deviceworkspace

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const historyPath = Path + "/{id}/history"

var HistoryEndpoints = []module.EndpointDescriptor{
	{ID: "device_target_history", Path: historyPath, Method: "GET", Summary: "List private Android agent checkpoints for a workspace owner", Category: "devices", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "device_target_history_image", Path: historyPath + "/{checkpoint}", Method: "GET", Summary: "Read the retained PNG for a private Android checkpoint", Category: "devices", RESTException: &module.RESTException{
		Reason: module.RESTReasonBrowserSurface,
		Note:   "The browser displays the private retained PNG directly.",
	}},
}

func mountHistory(router *mux.Router, service *control.Service, require func(gatewayHandler) http.Handler) {
	router.Handle(historyPath, require(func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
		checkpoints, err := service.ListDeviceTargetHistory(r.Context(), id, owner)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints})
	})).Methods(http.MethodGet)
	router.Handle(historyPath+"/{checkpoint}", require(func(w http.ResponseWriter, r *http.Request, owner, id, _ string) {
		checkpoint := mux.Vars(r)["checkpoint"]
		parsed, err := uuid.Parse(checkpoint)
		if err != nil || parsed == uuid.Nil || parsed.String() != checkpoint {
			writeHistoryNotFound(w)
			return
		}
		image, err := service.DeviceTargetHistoryImage(r.Context(), id, owner, checkpoint)
		if errors.Is(err, devicehistory.ErrCheckpointNotFound) || errors.Is(err, control.ErrDeviceTargetUnknown) {
			writeHistoryNotFound(w)
			return
		}
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Length", strconv.Itoa(len(image)))
		_, _ = w.Write(image)
	})).Methods(http.MethodGet)
}

func writeHistoryNotFound(w http.ResponseWriter) {
	writeRefusal(w, http.StatusNotFound, "checkpoint_unavailable", devicehistory.ErrCheckpointNotFound.Error())
}
