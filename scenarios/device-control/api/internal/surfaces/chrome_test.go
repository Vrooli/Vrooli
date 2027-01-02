package surfaces

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestChromeExtensionInstallPublishesStoreAndLocalContract(t *testing.T) {
	dir := filepath.Join(cliutil.ResolveRepoRoot(), "scenarios", "device-control", "extension")
	t.Setenv("VROOLI_DEVICE_CONTROL_EXTENSION_DIR", dir)
	t.Setenv("VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL", "https://chromewebstore.google.com/detail/vrooli/example")
	status := chromeExtensionInstall()
	if !status.Available || status.InstallMode != "store" || status.StoreURL != "https://chromewebstore.google.com/detail/vrooli/example" ||
		status.Folder != dir || status.ExtensionID != "offokopcpedbcbhcpgfclbhgnibkjeem" || status.Version == "" ||
		status.Channel != "stable" || len(status.ProtocolVersions) == 0 || len(status.Capabilities) == 0 {
		t.Fatalf("install status = %#v", status)
	}
	t.Setenv("VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL", "http://insecure.example/store")
	fallback := chromeExtensionInstall()
	if fallback.InstallMode != "unpacked" || fallback.StoreURL != "" {
		t.Fatalf("insecure store override was accepted: %#v", fallback)
	}
}
