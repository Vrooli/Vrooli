// Package homedevices reads which devices at home the person let open Portal.
// The choice is stored once, as the settings of the host safeguard
// local_service_admission in the operator state, and the firewall gets the same.
package homedevices

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/storage"
)

const (
	safeguard = "local_service_admission"
	app       = "portal"
)

// Device is one the person chose. Its address says where a connection comes
// from. It is no proof of which device that is.
type Device struct {
	ID      string `json:"id"`
	Address string `json:"address"`
}

// Chosen lists the devices that may open Portal. It is empty when nothing was
// chosen or the choice is turned off. After an error nobody is known to be
// chosen. One bad entry refuses them all, as the firewall's reader does.
func Chosen() ([]Device, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return nil, fmt.Errorf("find the operator state: %w", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		return nil, fmt.Errorf("find the operator state: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(paths.StateDir, "operator-state.json")) // #nosec G304 -- the path comes from the storage contract
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the operator state: %w", err)
	}
	var state struct {
		Safeguards map[string]struct {
			OptedIn bool `json:"opted_in"`
			Config  struct {
				Bindings []struct {
					ID       string `json:"id"`
					Scenario string `json:"scenario"`
					Listener string `json:"listener"`
					SourceIP string `json:"source_ip"`
				} `json:"bindings"`
			} `json:"config"`
		} `json:"host_safeguards"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("read the operator state: %w", err)
	}
	choice := state.Safeguards[safeguard]
	if !choice.OptedIn {
		return nil, nil
	}
	var devices []Device
	for _, binding := range choice.Config.Bindings {
		ip := net.ParseIP(binding.SourceIP)
		if binding.ID == "" || binding.Listener != "ui" || ip == nil || ip.To4() == nil || !ip.IsPrivate() || ip.String() != binding.SourceIP {
			return nil, fmt.Errorf("the chosen device %q has no usable address", binding.ID)
		}
		if binding.Scenario == app {
			devices = append(devices, Device{ID: binding.ID, Address: binding.SourceIP})
		}
	}
	return devices, nil
}
