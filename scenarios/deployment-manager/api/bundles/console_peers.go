package bundles

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

const browserOwner = "device-control"

// hostToolsDir is where a device-control desktop bundle stages the host binaries
// (adb, ffmpeg, ffprobe) it resolves through DEVICE_CONTROL_TOOL_DIR, so an
// Android target works without an SDK install. The API process runs from the
// bundle root, so the relative path resolves beside resources/managed-browser.
const hostToolsDir = "resources/host-tools"

// Web Console can start with no browser when the optional, verified offline
// payload is unavailable. Never fall back to discovery for this authority.
func prepareConsolePeers(m *Manifest, ready func() bool) {
	optional := map[string]bool{}
	skip := map[string]bool{}
	peers := m.Peers[:0]
	for _, p := range m.Peers {
		if p.StartupPolicy == "ignore" {
			optional[p.Scenario] = true
		}
		if p.StartupPolicy == "try_start" {
			switch p.Scenario {
			case "search-hub", "vrooli-memory", "workflow-health":
				// Optional workflow search and recall do not serve the browser pane.
				if p.BundlePolicy == "either" {
					skip[p.Scenario] = true
					continue
				}
			case "agent-manager", browserOwner:
				if p.BundlePolicy == "embed" {
					optional[p.Scenario] = true
					if p.Scenario == browserOwner && !ready() {
						skip[p.Scenario] = true
						continue
					}
				}
			}
		}
		peers = append(peers, p)
	}
	m.Peers = peers
	m.Services = slices.DeleteFunc(m.Services, func(svc ServiceEntry) bool {
		owner, _, _ := strings.Cut(svc.ID, "--")
		return skip[owner]
	})
	for i := range m.Services {
		owner, _, _ := strings.Cut(m.Services[i].ID, "--")
		if optional[owner] {
			m.Services[i].Critical = new(bool)
		}
	}
	prepareDeviceControl(m, browserOwner+"--", "peers/"+browserOwner+"/")
}

// The API owns its authenticated driver process. Convert the development
// listener into an allocation for the same API in either deployment.
func prepareDeviceControl(m *Manifest, servicePrefix, resourcePrefix string) {
	driverID := servicePrefix + "playwright-driver"
	// Native helper commands require a paired host configuration. They are
	// separate operator installs and cannot be started as background services.
	exclude := map[string]bool{driverID: true, servicePrefix + "desktop-helper": true, servicePrefix + "desktop-companion": true}
	if servicePrefix == "" {
		// Optional search, recall and workflow providers can be discovered
		// when present. They own their own stores outside the desktop package.
		for i := range m.Peers {
			peer := &m.Peers[i]
			if peer.StartupPolicy == "try_start" && peer.BundlePolicy == "either" {
				peer.BundlePolicy = "discover"
				peer.StartupPolicy = "ignore"
				for _, svc := range m.Services {
					if strings.HasPrefix(svc.ID, peer.Scenario+"--") {
						exclude[svc.ID] = true
					}
				}
			}
		}
	}
	m.Services = slices.DeleteFunc(m.Services, func(s ServiceEntry) bool { return exclude[s.ID] })
	for i := range m.Services {
		svc := &m.Services[i]
		svc.Dependencies = slices.DeleteFunc(svc.Dependencies, func(id string) bool { return exclude[id] })
		if svc.ID != servicePrefix+"api" {
			if svc.Env["PLAYWRIGHT_DRIVER_PORT"] == "${"+driverID+"."+assets.DriverPort+"}" {
				delete(svc.Env, "PLAYWRIGHT_DRIVER_PORT")
			}
			continue
		}
		if svc.Env == nil {
			svc.Env = map[string]string{}
		}
		if svc.Ports == nil {
			svc.Ports = &ServicePorts{}
		}
		svc.Ports.Requested = slices.DeleteFunc(svc.Ports.Requested, func(p RequestedPort) bool {
			return p.Name == assets.DriverPort || p.Name == "playwright_driver_metrics" || p.EnvVar == "PLAYWRIGHT_DRIVER_PORT" || p.EnvVar == "PLAYWRIGHT_DRIVER_METRICS_PORT"
		})
		svc.Ports.Requested = append(svc.Ports.Requested, RequestedPort{Name: assets.DriverPort, EnvVar: "PLAYWRIGHT_DRIVER_PORT", Range: PortRange{Min: 24400, Max: 24499}})
		for _, key := range []string{"PLAYWRIGHT_DRIVER_URL", "PLAYWRIGHT_DRIVER_METRICS_PORT", "BROWSER_EXECUTABLE_PATH", "PLAYWRIGHT_NODE_PATH"} {
			delete(svc.Env, key)
		}
		svc.Env["PLAYWRIGHT_DRIVER_PORT"] = "${" + svc.ID + "." + assets.DriverPort + "}"
		svc.Env["PLAYWRIGHT_DRIVER_SCRIPT"] = assets.DriverScript
		svc.Env["PLAYWRIGHT_DRIVER_DIR"] = resourcePrefix + assets.DriverDir
		svc.Env["PLAYWRIGHT_BROWSERS_PATH"] = resourcePrefix + assets.BrowserDir
		if dir := resourcePrefix + assets.PackageDir; !slices.Contains(svc.AssetDirs, dir) {
			svc.AssetDirs = append(svc.AssetDirs, dir)
		}
		// Stage the host tools beside the browser payload and point the resolver
		// at them, so a bundled build reaches Android without an SDK install.
		if dir := resourcePrefix + hostToolsDir; !slices.Contains(svc.AssetDirs, dir) {
			svc.AssetDirs = append(svc.AssetDirs, dir)
		}
		svc.Env["DEVICE_CONTROL_TOOL_DIR"] = resourcePrefix + hostToolsDir
	}
}

func browserPayloadReady(root string) bool {
	if root == "" {
		return false
	}
	svc := manifest.Service{ID: "api", Env: map[string]string{"PLAYWRIGHT_DRIVER_DIR": assets.DriverDir, "PLAYWRIGHT_BROWSERS_PATH": assets.BrowserDir}}
	if err := assets.ValidateBrowserPayload(root, svc, nil); err != nil {
		slog.Warn("Web Console browser unavailable", "error", err)
		return false
	}
	return true
}
