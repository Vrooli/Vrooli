package control

import (
	"slices"
	"strings"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// DeviceTargetController describes the default virtual controller for a target.
// Action IDs use the same vocabulary as workspace input, so clients can render
// the profile and bind local hardware without maintaining a second API mapping.
type DeviceTargetController struct {
	ID      string                         `json:"id"`
	Name    string                         `json:"name"`
	Kind    string                         `json:"kind"`
	Layout  string                         `json:"layout"`
	Actions []DeviceTargetControllerAction `json:"actions"`
}

type DeviceTargetControllerAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

var touchControllerActions = []DeviceTargetControllerAction{
	{ID: "tap", Label: "Tap"},
	{ID: "swipe", Label: "Swipe"},
	{ID: "back", Label: "Back"},
	{ID: "home", Label: "Home"},
}

var televisionNavigationActions = []DeviceTargetControllerAction{
	{ID: "up", Label: "Up"},
	{ID: "down", Label: "Down"},
	{ID: "left", Label: "Left"},
	{ID: "right", Label: "Right"},
	{ID: "select", Label: "Select"},
	{ID: "back", Label: "Back"},
	{ID: "home", Label: "Home"},
}

var televisionVolumeActions = []DeviceTargetControllerAction{
	{ID: "volume-down", Label: "Volume down"},
	{ID: "volume-up", Label: "Volume up"},
	{ID: "mute", Label: "Mute"},
}

func hasTVRemoteRoute(record devicedomain.Record) bool {
	if strings.TrimSpace(record.TransportKind) == strategy.TransportKindTVRemote || strategy.LegacyTransportKind(record.StrategyID) == strategy.TransportKindTVRemote {
		return true
	}
	for _, profile := range record.Transports {
		if profile.TransportKind == strategy.TransportKindTVRemote || strategy.LegacyTransportKind(profile.StrategyID) == strategy.TransportKindTVRemote {
			return true
		}
	}
	return false
}

func (s *Service) defaultDeviceTargetController(record devicedomain.Record, target DeviceTarget) *DeviceTargetController {
	// Only a verified remote transport may select a remote layout. Model names
	// guide inventory labels, never the set of allowed inputs.
	if hasTVRemoteRoute(record) {
		actions := slices.Clone(televisionNavigationActions)
		for _, action := range televisionVolumeActions {
			if route, _ := s.deviceTargetVolumeRoute(record, action.ID); route != nil {
				actions = append(actions, action)
			}
		}
		return &DeviceTargetController{ID: "android-tv-remote", Name: "TV remote", Kind: "virtual", Layout: "tv-remote", Actions: actions}
	}
	if target.CanControl {
		return &DeviceTargetController{
			ID: "android-touch", Name: "Touch controls", Kind: "virtual", Layout: "touch", Actions: slices.Clone(touchControllerActions),
		}
	}
	return nil
}
