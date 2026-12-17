package bundles

import (
	"log"
	"strings"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

const browserOwner = "browser-automation-studio"

// The analyzer describes development services. In desktop BAS supervises the
// driver itself and needs the verified offline browser payload alongside it.
func prepareConsolePeers(m *Manifest, ready func() bool) {
	optional := map[string]bool{}
	skip := map[string]bool{}
	peers := m.Peers[:0]
	for _, p := range m.Peers {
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
	services := m.Services[:0]
	for _, svc := range m.Services {
		owner, id, _ := strings.Cut(svc.ID, "--")
		if skip[owner] {
			continue
		}
		if optional[owner] {
			svc.Critical = new(bool)
			if owner == browserOwner && id == "playwright-driver" {
				continue
			}
			if owner == browserOwner && id == "api" {
				configureBrowserSidecar(&svc)
			}
		}
		services = append(services, svc)
	}
	m.Services = services
}

func configureBrowserSidecar(svc *ServiceEntry) {
	const prefix = "peers/" + browserOwner + "/"
	if svc.Env == nil {
		svc.Env = map[string]string{}
	}
	for _, k := range []string{"PLAYWRIGHT_DRIVER_PORT", "PLAYWRIGHT_DRIVER_URL", "PLAYWRIGHT_DRIVER_SCRIPT"} {
		delete(svc.Env, k)
	}
	svc.Env["BAS_DB_BACKEND"] = "sqlite"
	svc.Env["BAS_SQLITE_PATH"] = "${data}/data/api/browser-automation-studio.sqlite"
	svc.Env["BAS_SCREENSHOT_STORAGE"] = "local"
	svc.Env["BAS_SIDECAR_ENABLED"] = "true"
	svc.Env["BAS_SIDECAR_DRIVER_DIR"] = prefix + "playwright-driver"
	svc.Env["PLAYWRIGHT_BROWSERS_PATH"] = prefix + "resources/playwright"
	svc.AssetDirs = append(svc.AssetDirs, prefix+"resources/playwright", prefix+"playwright-driver")
}

func browserPayloadReady(root string) bool {
	if root == "" {
		return false
	}
	svc := manifest.Service{ID: browserOwner + "--api", Env: map[string]string{"BAS_SIDECAR_DRIVER_DIR": "playwright-driver", "PLAYWRIGHT_BROWSERS_PATH": "resources/playwright"}}
	if err := assets.ValidateBrowserPayload(root, svc, nil); err != nil {
		log.Printf("Web Console browser unavailable: %v", err)
		return false
	}
	return true
}
