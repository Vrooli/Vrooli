package deviceworkspace

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

func deviceTargetInput(service *control.Service) gatewayHandler {
	return func(w http.ResponseWriter, r *http.Request, owner, id, token string) {
		action, err := decodeDeviceTargetInput(http.MaxBytesReader(w, r.Body, 16<<10))
		if err != nil || r.URL.RawQuery != "" {
			writeError(w, control.ErrDeviceTargetInput)
			return
		}
		if err := service.InputDeviceTarget(r.Context(), id, owner, token, action); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func decodeDeviceTargetInput(body io.Reader) (control.DeviceTargetInput, error) {
	var action control.DeviceTargetInput
	decoder := json.NewDecoder(body)
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return action, control.ErrDeviceTargetInput
	}
	fields := map[string]any{
		"kind": &action.Kind, "key": &action.Key, "text": &action.Text,
		"x": &action.X, "y": &action.Y,
		"width": &action.Width, "height": &action.Height,
		"end_x": &action.EndX, "end_y": &action.EndY, "duration_ms": &action.DurationMS,
	}
	seen := make(map[string]bool, len(fields))
	for decoder.More() {
		token, err := decoder.Token()
		name, _ := token.(string)
		destination, known := fields[name]
		if err != nil || !known || seen[name] || decoder.Decode(destination) != nil {
			return action, control.ErrDeviceTargetInput
		}
		seen[name] = true
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') || decoder.Decode(new(any)) != io.EOF {
		return action, control.ErrDeviceTargetInput
	}
	// Reject extraneous fields even when a null or zero decoded to the same
	// value as an omitted field. Value and bounds checks live with the owner.
	required := map[string]int{
		"back": 1, "home": 1, "up": 1, "down": 1, "left": 1, "right": 1, "select": 1,
		"volume-down": 1, "volume-up": 1, "mute": 1, "tap": 5, "swipe": 8,
		"key": 2, "text": 2,
	}
	fieldsRequired := required[action.Kind]
	if !seen["kind"] || len(seen) != fieldsRequired {
		return action, control.ErrDeviceTargetInput
	}
	return action, nil
}
