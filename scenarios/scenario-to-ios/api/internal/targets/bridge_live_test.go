package targets

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/vrooli/api-core/operatorsession"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
)

// Check the enrolled host's inventory path independently of release execution.
func TestEnrolledMacDiscovery(t *testing.T) {
	if os.Getenv("IOS_TEST_ENROLLED_MAC") != "1" {
		t.Skip("requires an enrolled Mac")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := validationmatrix.NewClient("", "", nil, validationmatrix.WithPlatform("ios"), validationmatrix.WithTokenProvider(operatorsession.LocalOwnerTokenProvider()))
	inv, err := Discover(ctx, Prober{GOOS: "linux"}, client)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range inv.Targets {
		if target.Transport.Kind == deliveryramp.TransportBridge {
			t.Logf("OS=%s available=%t missing=%s reason=%s", target.OS, target.Available, target.MissingCapability, target.Reason)
			if target.ID != "ios:macos:bridge-unavailable" && (target.OS == "darwin" || target.OS == "macOS") {
				return
			}
		}
	}
	t.Fatal("expected an enrolled Mac in the iOS inventory")
}
