package surfaces

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/vrooli/cli-core/cliutil"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
)

func chromeView(t browser.Target) Surface {
	v := browserView(t)
	v.SnapshotIntervalMS = 35
	v.Capabilities = []string{"private-view", "frame", "input", "pointer", "keyboard", "wheel", "frame-revision", "atomic-pointer", "close"}
	return v
}

func (s *service) chromeSetup(_ http.ResponseWriter, q request) (any, error) {
	if !localEnrollmentRequest(q.Request) || s.chrome == nil {
		return map[string]bool{"available": false}, nil
	}
	dir := filepath.Join(cliutil.ResolveRepoRoot(), "scenarios", "device-control", "extension")
	if info, err := os.Stat(filepath.Join(dir, "manifest.json")); !filepath.IsAbs(dir) || err != nil || !info.Mode().IsRegular() {
		dir = ""
	}
	return struct {
		Available bool   `json:"available"`
		Folder    string `json:"folder,omitempty"`
	}{true, dir}, nil
}

func (s *service) inviteChrome(_ http.ResponseWriter, q request) (any, error) {
	if !localEnrollmentRequest(q.Request) || empty(q) != nil {
		return nil, errUnsupported
	}
	return s.chrome.Invite(q.owner)
}
