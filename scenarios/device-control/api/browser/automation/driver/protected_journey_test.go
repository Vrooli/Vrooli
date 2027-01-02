package driver_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// The Chromium fixture owns a real authenticated driver. Route Secrets Manager
// through the production owner handler under a fresh private lifecycle variant.
// Neither the fixture URL nor the driver credentials enter Secrets Manager.
func TestProtectedOwnerChromiumJourney(t *testing.T) {
	protectedOwnerJourney(t, "TestBrowserCredentialJourneyThroughProtectedDriver", 80*time.Second)
}

func TestProtectedVaultPopup(t *testing.T) {
	if os.Getenv("PHERKAD_TEST_CHROMIUM") == "" || os.Getenv("PHERKAD_TEST_SHOTS") == "" {
		t.Skip("requires isolated popup fixture")
	}
	protectedOwnerJourney(t, "TestNativeLiveDriverPopup", 150*time.Second)
}

func TestProtectedVaultWebPaths(t *testing.T) {
	if os.Getenv("PHERKAD_FLOW_OUT") == "" {
		t.Skip("requires an isolated web journey directory")
	}
	protectedOwnerJourney(t, "TestWebPaths", 220*time.Second)
}

func protectedOwnerJourney(t *testing.T, name string, limit time.Duration) {
	t.Helper()
	origin := os.Getenv("DEVICE_CONTROL_PROTECTED_DRIVER_FIXTURE_URL")
	if origin == "" {
		t.Skip("requires protected-session-transport Chromium fixture")
	}
	endpoint, err := url.Parse(origin)
	key := os.Getenv("DEVICE_CONTROL_DRIVER_KEY")
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" ||
		endpoint.Port() == "" || endpoint.User != nil || endpoint.Path != "" ||
		strings.ContainsAny(origin, "?#") || key == "" {
		t.Fatal("expected an authenticated loopback fixture")
	}
	client, err := driver.NewClientWithURL(origin, driver.WithTransportKey(key))
	if err != nil {
		t.Fatal("configure protected fixture")
	}
	variant := "protected-" + strings.ToLower(rand.Text())
	t.Setenv("VROOLI_VARIANT", variant)
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	namespace := localhttp.ScenarioNamespace("device-control")
	if !strings.Contains(namespace, variant) {
		t.Fatal("fixture variant is not isolated")
	}
	listener, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	api := &http.Server{Handler: client.ProtectedHandler(), ReadHeaderTimeout: 3 * time.Second}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(api, listener) }()
	t.Cleanup(func() {
		_ = api.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})

	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-v", "-count=1", "-run", "^"+name+"$", ".")
	cmd.Dir = filepath.Join("..", "..", "..", "..", "..", "secrets-manager", "api")
	cmd.Env = []string{
		"DEVICE_CONTROL_PROTECTED_FIXTURE=1",
		"VROOLI_VARIANT=" + variant,
		"VROOLI_STORAGE_NAMESPACE=secrets-manager_" + variant,
		"VROOLI_VARIANT_DEPENDENCIES=device-control",
		"GOWORK=off", "GOMAXPROCS=2",
	}
	for _, variable := range []string{"HOME", "PATH", "GOPATH", "GOCACHE", "GOMODCACHE", "TMPDIR", "PHERKAD_FLOW_OUT", "PHERKAD_FLOW_DIST", "PHERKAD_PATHS", "PHERKAD_REQUIRE_PARITY"} {
		if value, ok := os.LookupEnv(variable); ok {
			cmd.Env = append(cmd.Env, variable+"="+value)
		}
	}
	if name == "TestNativeLiveDriverPopup" {
		cmd.Env = append(cmd.Env, "PHERKAD_TEST_CHROMIUM="+os.Getenv("PHERKAD_TEST_CHROMIUM"), "PHERKAD_TEST_SHOTS="+os.Getenv("PHERKAD_TEST_SHOTS"))
	}
	output, err := cmd.CombinedOutput()
	if name == "TestNativeLiveDriverPopup" {
		if writeErr := os.WriteFile(filepath.Join(os.Getenv("PHERKAD_TEST_SHOTS"), "live-popup-tests.txt"), output, 0600); writeErr != nil {
			t.Error(writeErr)
		}
	}
	if name == "TestWebPaths" {
		if writeErr := os.WriteFile(filepath.Join(os.Getenv("PHERKAD_FLOW_OUT"), "web-tests.txt"), output, 0600); writeErr != nil {
			t.Errorf("save web log: %v", writeErr)
		}
	}
	if err != nil || !bytes.Contains(output, []byte("--- PASS: "+name)) {
		t.Fatalf("private owner journey failed: %v\n%s", err, output)
	}
}
