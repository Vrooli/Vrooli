package control

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	remoteDeviceDescribeVerb = "device describe"
	remoteSurfaceCacheTTL    = 10 * time.Second
)

type remoteSurfaceCacheEntry struct {
	device  Device
	expires time.Time
}

// remoteDeviceDescription reads one device's live inventory projection from
// the trusted node that hosts it. The describe verb is node-scoped and
// read-only, so it needs no lease; the node still resolves the selector by its
// stable cross-node identity (D-065).
func (s *Service) remoteDeviceDescription(ctx context.Context, deviceID string) (Device, error) {
	node, serial, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return Device{}, fmt.Errorf("device %q is not hosted on a remote node", deviceID)
	}
	if strings.TrimSpace(serial) == "" {
		return Device{}, fmt.Errorf("remote device %q has no stable cross-node identity", deviceID)
	}
	probe, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	run, err := s.DispatchDeviceVerb(probe, FleetJob{
		NodeID: node, Verb: remoteDeviceDescribeVerb, Args: []string{serial, "--json"}, TimeoutSeconds: 10,
	})
	if err != nil {
		return Device{}, err
	}
	if run.ExitCode != 0 || strings.TrimSpace(run.Output) == "" {
		return Device{}, fmt.Errorf("remote device describe on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	var envelope struct {
		Device Device `json:"device"`
	}
	if err := json.Unmarshal([]byte(run.Output), &envelope); err != nil {
		return Device{}, fmt.Errorf("decode remote device describe from node %q: %w", node, err)
	}
	if strings.TrimSpace(envelope.Device.ID) == "" && strings.TrimSpace(envelope.Device.Name) == "" {
		return Device{}, fmt.Errorf("remote device describe on node %q returned no device", node)
	}
	return envelope.Device, nil
}

func (s *Service) cachedRemoteDeviceDescription(ctx context.Context, deviceID string) (Device, error) {
	now := time.Now()
	s.remoteSurfaceMu.Lock()
	if entry, ok := s.remoteSurfaceCache[deviceID]; ok && now.Before(entry.expires) {
		s.remoteSurfaceMu.Unlock()
		return entry.device, nil
	}
	s.remoteSurfaceMu.Unlock()
	device, err := s.remoteDeviceDescription(ctx, deviceID)
	if err != nil {
		return Device{}, err
	}
	s.remoteSurfaceMu.Lock()
	if s.remoteSurfaceCache == nil {
		s.remoteSurfaceCache = make(map[string]remoteSurfaceCacheEntry)
	}
	s.remoteSurfaceCache[deviceID] = remoteSurfaceCacheEntry{device: device, expires: now.Add(remoteSurfaceCacheTTL)}
	s.remoteSurfaceMu.Unlock()
	return device, nil
}

// remoteNativeSurface projects the node's reported transport profiles into the
// same workspace surface model as a local device. Only capabilities the node
// actually declares are offered. When the node declares screenshot observation,
// the bounded remote viewer lane supplies still and live frames (D-069).
func (s *Service) remoteNativeSurface(ctx context.Context, row devices.Record, owner string) (NativeSurface, bool) {
	remote, err := s.cachedRemoteDeviceDescription(ctx, row.ID)
	if err != nil {
		return NativeSurface{}, false
	}
	remote.ID = row.ID
	remote.Name = firstNonEmpty(remote.Name, row.Name, "Device")
	remote.HostNodeID = firstNonEmpty(row.HostNodeID, remote.HostNodeID)
	if remote.DeviceClass == "" {
		remote.DeviceClass = mediaClass(row)
	}
	target := DeviceTarget{ID: row.ID, Name: remote.Name, Kind: "device", Driver: "idle", Availability: "offline"}
	if remote.DeviceClass == strategy.ClassDesktop || remote.Kind == "desktop" {
		target.Kind, target.DeviceClass = "desktop", strategy.ClassDesktop
	} else if remote.Kind == "emulator" {
		target.Kind = "emulator"
	}
	if remote.DeviceClass != "" {
		target.DeviceClass = remote.DeviceClass
		if remote.DeviceClass == strategy.ClassTV || remote.DeviceClass == strategy.ClassSpeaker {
			target.Kind = remote.DeviceClass
		}
	}
	actions := make([]string, 0, 8)
	transports := make(map[string][]string)
	var controller *strategy.ControllerProfile
	var controllerTransport string
	now := time.Now().UTC()
	for _, profile := range remote.Transports {
		if !profileAvailable(profile) {
			continue
		}
		observed := remote.ObservedAt
		if profile.ObservedAt != nil {
			observed = *profile.ObservedAt
		}
		if !recentRouteObservation(observed, now) {
			continue
		}
		available := func(name string) bool { return profile.Capabilities[name].Status == strategy.StatusAvailable }
		if available(strategy.CapScreenshot) {
			actions = append(actions, "frame", "frame-stream")
			if slices.Contains(profile.LiveCapture, "h264-stream") {
				actions = append(actions, "h264-stream")
			}
		}
		if available(strategy.CapInput) {
			input := profile.Capabilities[strategy.CapInput]
			added := false
			for _, step := range []string{"key", "text", "tap", "swipe"} {
				if slices.Contains(input.InputSteps, step) {
					actions = append(actions, step)
					added = true
				}
			}
			if added {
				transports[strategy.CapInput] = append(transports[strategy.CapInput], profile.Name)
			}
		}
		if available(strategy.CapMedia) && len(profile.Operations) > 0 {
			actions = append(actions, strategy.CapMedia)
			transports[strategy.CapMedia] = append(transports[strategy.CapMedia], profile.Name)
		}
		if available(strategy.CapProperty) && slices.ContainsFunc(profile.Properties, func(property strategy.PropertyDescriptor) bool { return property.Writable }) {
			actions = append(actions, strategy.CapProperty)
			transports[strategy.CapProperty] = append(transports[strategy.CapProperty], profile.Name)
		}
		if controller == nil && available(strategy.CapControllerState) && profile.Capabilities[strategy.CapControllerState].ControllerProfile != nil {
			controller = profile.Capabilities[strategy.CapControllerState].ControllerProfile
			controllerTransport = profile.Name
			actions = append(actions, "controller")
		}
	}
	if len(actions) > 0 {
		target.Availability = "ready"
	}
	actions = slices.Compact(actions)
	target.CanObserve = slices.Contains(actions, "frame")
	target.CanControl = slices.ContainsFunc(actions, func(action string) bool {
		return action != "frame" && action != "frame-stream" && action != "h264-stream"
	})
	target = s.targetDriver(ctx, owner, target)
	slices.Sort(actions)
	return NativeSurface{
		DeviceTarget: target, Device: remote, Actions: actions, Android: remote.Kind == "emulator",
		Transports: transports, ControllerProfile: controller, controllerTransport: controllerTransport,
		Handoff: target.CanControl,
	}, true
}
