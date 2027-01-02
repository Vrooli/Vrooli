// Package planner projects test choices. A selection is intent, never proof
// of a successful installation or a reservation of the device.
package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
)

type Device struct {
	Automatic bool   `json:"automatic,omitempty"`
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
}

type capability struct{ Name, Status string }
type observation struct {
	ID, Model, Kind, Status, Health, Serial, Transport string
	Host                                               string    `json:"host_node_id"`
	TransportKind                                      string    `json:"transport_kind"`
	Strategy                                           string    `json:"strategy_id"`
	Class                                              string    `json:"device_class"`
	Onboarding                                         string    `json:"onboarding_kind"`
	Observed                                           time.Time `json:"observed_at"`
	Capabilities                                       []capability
}

func (o observation) device(now time.Time) (Device, bool) {
	d := Device{ID: o.ID, Name: strings.TrimSpace(o.Model), Kind: o.Kind}
	if d.ID == "" || d.ID == "local" {
		return Device{}, false
	}
	switch {
	case o.Onboarding == "android" || o.Strategy == "android-adb":
		d.Platform = "android"
	case o.Onboarding == "ios-simulator" || o.Onboarding == "ios":
		d.Platform = "ios"
	default:
		return Device{}, false
	}
	if d.Name == "" {
		d.Name = map[string]string{"ios": "iOS", "android": "Android"}[d.Platform] + " device"
	}
	d.Status = o.testStatus(now)
	d.Automatic = d.Status == "available" && o.localAVD() && o.canRecordTest()
	return d, true
}

func (o observation) testStatus(now time.Time) string {
	switch {
	case o.Onboarding == "google-tv" || slices.Contains([]string{"tv", "speaker", "appliance"}, o.Class):
		return "unsupported"
	case o.Status == "":
		return "unknown"
	case o.Status != "available":
		return o.Status
	case o.Health != "" && o.Health != "available":
		return o.Health
	case now.Sub(o.Observed) > 15*time.Minute || o.Observed.After(now.Add(time.Minute)):
		return "stale"
	case !slices.Contains(o.Capabilities, capability{Name: "app-lifecycle", Status: "available"}):
		return "unverified"
	default:
		return "available"
	}
}

func inventory(ctx context.Context) ([]Device, error) {
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	devices := []Device{}
	if slices.Contains([]string{"linux", "windows", "macos"}, platform) {
		devices = append(devices, Device{ID: "local", Platform: platform, Name: "This computer", Kind: "desktop", Status: "available"})
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	port, err := discovery.ResolveScenarioPortDefault(ctx, "device-control")
	if err != nil {
		return devices, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/v1/devices", port), nil)
	if err != nil {
		return devices, err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return devices, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return devices, errors.New("device inventory unavailable")
	}
	var response struct{ Devices []observation }
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&response); err != nil {
		return devices, err
	}
	now := time.Now()
	for _, o := range response.Devices {
		if d, ok := o.device(now); ok {
			devices = append(devices, d)
		}
	}
	return devices, nil
}

// Validate re-reads Device Control at admission. Omitted coverage is allowed,
// but a stale selection requires an explicit change to the plan.
func Validate(ctx context.Context, platforms []string, devices map[string][]string) ([]string, error) {
	var current []Device
	if len(devices) > 0 {
		current, _ = inventory(ctx)
	}
	return validate(platforms, devices, current)
}

func validate(platforms []string, devices map[string][]string, current []Device) ([]string, error) {
	gaps := []string{}
	if len(platforms) == 0 {
		return nil, errors.New("Choose a platform to build.")
	}
	for i, p := range platforms {
		if !slices.Contains([]string{"linux", "windows", "macos", "android", "ios"}, p) || slices.Contains(platforms[:i], p) {
			return nil, errors.New("Choose each supported platform once.")
		}
		if len(devices[p]) == 0 {
			gaps = append(gaps, p)
		}
	}
	for p, ids := range devices {
		if !slices.Contains(platforms, p) {
			return nil, errors.New("Choose devices only for selected platforms.")
		}
		if !availableSelection(p, ids, current) {
			return nil, errors.New("A selected device is unavailable. Refresh devices and review your choices.")
		}
	}
	return gaps, nil
}

func availableSelection(platform string, ids []string, current []Device) bool {
	for i, id := range ids {
		if slices.Contains(ids[:i], id) || !slices.ContainsFunc(current, func(d Device) bool {
			return d.ID == id && d.Platform == platform && d.Status == "available"
		}) {
			return false
		}
	}
	return true
}

// Device Control assigns this durable identity only to verified Android AVDs.
// USB is the Android builder's local emulator route. Never follow a Bridge.
var avdID = regexp.MustCompile(`^emulator-avd-[0-9a-f]{32}$`)

func (o observation) localAVD() bool {
	return avdID.MatchString(o.ID) && o.Serial == o.ID && o.Kind == "emulator" &&
		o.Strategy == "android-adb" && o.TransportKind == "adb" && o.Transport == "usb" && o.Host == ""
}

func AvailableEmulator(ctx context.Context, id string) bool {
	devices, err := inventory(ctx)
	return err == nil && slices.ContainsFunc(devices, func(d Device) bool { return d.ID == id && d.Automatic })
}

// Match the Android catalog's control and recording capabilities. The
// catalog checks both again immediately before a producer run is created.
func (o observation) canRecordTest() bool {
	var control, record bool
	for _, c := range o.Capabilities {
		if c.Status != "available" {
			continue
		}
		switch c.Name {
		case "device-control", "input", "semantic-tree":
			control = true
		case "screen-recording", "native-recording":
			record = true
		}
	}
	return control && record
}
