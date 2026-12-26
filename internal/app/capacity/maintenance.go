package capacity

import (
	"fmt"
	"strings"

	"github.com/vrooli/api-core/schedule"
)

type MaintenanceRequest struct {
	Action string
	Path   string
	Window schedule.MaintenanceWindow
}

type MaintenanceOutput struct {
	Path   string                      `json:"path"`
	Window *schedule.MaintenanceStatus `json:"window"`
}

func (s Service) Maintenance(req MaintenanceRequest) (MaintenanceOutput, error) {
	path := strings.TrimSpace(req.Path)
	if path == "" {
		var err error
		path, err = schedule.MaintenancePath(nil)
		if err != nil {
			return MaintenanceOutput{}, err
		}
	}
	switch req.Action {
	case "status":
	case "set":
		if err := schedule.WriteMaintenance(path, req.Window); err != nil {
			return MaintenanceOutput{}, err
		}
	case "clear":
		if err := schedule.ClearMaintenance(path); err != nil {
			return MaintenanceOutput{}, err
		}
	default:
		return MaintenanceOutput{}, fmt.Errorf("unknown maintenance action %q", req.Action)
	}
	window, err := schedule.ReadMaintenance(path, s.now())
	return MaintenanceOutput{Path: path, Window: window}, err
}
