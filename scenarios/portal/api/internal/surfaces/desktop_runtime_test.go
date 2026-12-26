package surfaces

import (
	"context"
	"os"
	"testing"
)

func TestDesktopRuntimeDiscovery(t *testing.T) {
	if os.Getenv("PORTAL_TEST_DESKTOP_DISCOVERY") != "1" {
		t.Skip("requires a configured local desktop owner")
	}
	result, err := (DesktopProvider{Socket: DesktopOwnerSocket()}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Surfaces) != 1 {
		t.Fatal("expected one desktop")
	}
}
