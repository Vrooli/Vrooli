package surfaces

import (
	"context"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
)

func (s *service) extensions(_ http.ResponseWriter, q request) (any, error) {
	items := browserextension.OwnerCatalog(
		q.Context(),
		cliutil.ResolveRepoRoot(),
		func(ctx context.Context, scenario string) (string, error) {
			return discovery.ResolveScenarioURL(ctx, scenario, discovery.UIPortKey)
		},
	)
	return map[string]any{"extensions": items}, nil
}

func chromeView(t browser.Target) Surface {
	v := browserView(t)
	v.SnapshotIntervalMS = 35
	v.Capabilities = []string{"private-view", "frame", "input", "pointer", "keyboard", "wheel", "frame-revision", "atomic-pointer", "navigate", "history", "close"}
	return v
}

func chromeExtensionInstall() browserextension.InstallStatus {
	repoRoot := cliutil.ResolveRepoRoot()
	executable, _ := os.Executable()
	candidates := browserextension.DeviceControlInstallCandidates(repoRoot, executable)
	if envDir := strings.TrimSpace(os.Getenv("VROOLI_DEVICE_CONTROL_EXTENSION_DIR")); envDir != "" {
		candidates = append([]string{envDir}, candidates...)
	}
	return browserextension.BuildInstallStatus(candidates, os.Getenv("VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL"))
}

func (s *service) chromeSetup(_ http.ResponseWriter, q request) (any, error) {
	if !localEnrollmentRequest(q.Request) || s.chrome == nil {
		return map[string]bool{"available": false}, nil
	}
	return chromeExtensionInstall(), nil
}

func (s *service) inviteChrome(_ http.ResponseWriter, q request) (any, error) {
	if !localEnrollmentRequest(q.Request) || empty(q) != nil {
		return nil, errUnsupported
	}
	return s.chrome.Invite(q.owner)
}
