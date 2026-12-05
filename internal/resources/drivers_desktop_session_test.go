package resources

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

func TestDesktopSessionUsesApplicationStatusAndLifecycle(t *testing.T) {
	root := t.TempDir()
	controller := NewController(root, t.TempDir())
	item := Resource{Name: "desktop-fixture", Path: filepath.Join(root, "resources", "desktop-fixture")}
	target := &manifestpkg.ResourceDeploymentTarget{Mode: "native-host-tool", Support: "conditional"}
	manifest := ResourceManifest{
		Driver: "external-cli", Name: item.Name, Binary: "resource-desktop-fixture", Privilege: "user", Bundling: "host-required",
		CLI: &scenario.CLIConfig{Enabled: true, Command: "resource-desktop-fixture"},
		Deployment: manifestpkg.ResourceDeployment{Profiles: map[string]manifestpkg.ResourceDeploymentProfile{
			"desktop": {Linux: target, MacOS: target, Windows: target},
		}},
	}
	writeExecutableOnPath(t, manifest.Binary, shelltest.BashShebang()+`
case "$1" in
  status)
    test "$2" = --json || exit 2
    printf '%s\n' '{"installed":true,"running":false,"healthy":false,"message":"Studio closed"}'
    ;;
  start|stop|restart|logs)
    printf '%s\n' "$*"
    ;;
  *) exit 2;;
esac
`)
	driver, err := driverForManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	status, err := driver.Status(context.Background(), controller, item, manifest, true)
	if err != nil || status.StatusCode != StatusCodeOK || !status.Installed || status.Running || status.Healthy == nil || *status.Healthy {
		t.Fatalf("status = %+v, err = %v", status, err)
	}
	for _, action := range []string{"start", "stop", "restart", "logs"} {
		var stdout bytes.Buffer
		if err := driver.Run(context.Background(), controller, item, manifest, action, nil, &stdout, &stdout); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if got := stdout.String(); got != action+"\n" {
			t.Fatalf("output = %q, want %q", got, action+"\n")
		}
	}
}
