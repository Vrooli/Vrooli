package desktophelper

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/vrooli/api-core/targetmodel"
)

// CreatePortalOwner only initializes a new deployment. An existing directory
// may contain a pinned identity or unresolved leases and must never be replaced.
func CreatePortalOwner(dir, host, device, subject string, native Config) (OwnerBootstrap, error) {
	return createPortalOwner(dir, host, device, subject, native, false)
}

func CreatePairablePortalOwner(dir, host, device string, native Config) (OwnerBootstrap, error) {
	return createPortalOwner(dir, host, device, "", native, true)
}

func createPortalOwner(dir, host, device, subject string, native Config, pair bool) (OwnerBootstrap, error) {
	var empty OwnerBootstrap
	ids := []string{host, device, native.SessionID}
	if !pair {
		ids = append(ids, subject)
	}
	for _, id := range ids {
		if id == "" || len(id) > 256 || strings.TrimSpace(id) != id || strings.ContainsAny(id, "\x00\r\n") {
			return empty, ErrBootstrap
		}
	}
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || len(filepath.Join(dir, "state", "helper.sock")) > 107 || len(filepath.Join(dir, "desktop-owner.sock")) > 107 {
		return empty, ErrBootstrap
	}
	parent := filepath.Dir(dir)
	if _, err := os.Stat(parent); err != nil {
		return empty, err
	}
	if err := privateDirectory(parent); err != nil {
		return empty, err
	}
	// Build all authority-bearing fields locally. Only OS bindings are copied.
	config := OwnerBootstrap{ConfirmOnDesktop: pair, DeviceID: device, OperatorSubject: subject, HelperConfigPath: filepath.Join(dir, "helper.json"), Helper: Config{
		Version: 1, Surface: targetmodel.SurfaceRef{OwnerScenario: "device-control", SurfaceID: "desktop", Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", HostNodeID: host, ResourceID: host}},
		SessionID: native.SessionID, Display: native.Display, XAuthorityFile: native.XAuthorityFile, WaylandBackend: native.WaylandBackend,
		AccessibilitySocket: native.AccessibilitySocket, AccessibilityBusID: native.AccessibilityBusID,
		StateDirectory: filepath.Join(dir, "state"), GrantStatusFile: filepath.Join(dir, "grants.json"),
	}}
	if err := os.Mkdir(dir, 0700); err != nil {
		return empty, err
	}
	path := filepath.Join(dir, "owner.json")
	if err := writePrivateJSON(path, config); err != nil {
		_ = os.Remove(dir)
		return empty, err
	}
	verified, err := LoadOwnerBootstrap(path)
	if err != nil {
		_ = os.Remove(path)
		_ = os.Remove(dir)
		return empty, err
	}
	return verified, nil
}

// PinPortalOperator consumes a single enrollment while the owner holds the
// exclusive socket lock. Never overwrite a changed deployment or an existing pin.
func PinPortalOperator(path string, expected OwnerBootstrap, subject string) error {
	current, err := LoadOwnerBootstrap(path)
	if err != nil || !current.ConfirmOnDesktop || !reflect.DeepEqual(current, expected) || subject == "" || len(subject) > 256 || strings.TrimSpace(subject) != subject || strings.ContainsAny(subject, "\x00\r\n") {
		return ErrBootstrap
	}
	current.ConfirmOnDesktop = false
	current.OperatorSubject = subject
	return writePrivateJSON(path, current)
}
