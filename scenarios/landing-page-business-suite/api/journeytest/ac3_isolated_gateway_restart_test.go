//go:build lpbs_qualification && journey

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/consumeridentity"
)

// This verifies the funded handler across a real process restart without
// requiring a host-service manager in Test Genie's private source sandbox.
func TestAC3_IsolatedGatewayProcessRestartRecoversPendingReceiptThroughFundedDoor(t *testing.T) {
	runAC3GatewayRestart(t, isolatedAC3Gateway)
}

func isolatedAC3Gateway(t *testing.T, ctx context.Context, door string) (*consumeridentity.Signer, func() string, func()) {
	t.Helper()
	dir := t.TempDir()
	signer, jwks := ac3ManagedSigner(t, dir)
	binary := filepath.Join(dir, "gateway.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-tags=journey", "-o", binary, "./handlers/inference")
	build.Dir = "../../../ai-gateway/api"
	build.Env = append(os.Environ(), "GOWORK=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile funded Gateway: %v: %s", err, output)
	}
	var shutdown func()
	stop := func() {
		t.Helper()
		if shutdown != nil {
			shutdown()
			shutdown = nil
		}
	}
	t.Cleanup(stop)
	start := func() string {
		t.Helper()
		if shutdown != nil {
			t.Fatal("previous Gateway process still running")
		}
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestFundedRestartJourneyProcess$", "-test.timeout=2m")
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "VROOLI_FUNDED_RESTART_PROCESS=1"}
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(output)
		shutdown = func() {
			_ = input.Close()
			for lines.Scan() {
				t.Log(lines.Text())
			}
			if err := cmd.Wait(); err != nil {
				t.Errorf("stop isolated Gateway: %v: %s", err, &stderr)
			}
		}
		if err = json.NewEncoder(input).Encode(map[string]string{"Door": door, "Device": ac3ManagedDeviceKey, "Issuer": ac3ManagedIssuer, "JWKS": jwks, "Ledger": filepath.Join(dir, "attempts.db")}); err != nil {
			t.Fatal(err)
		}
		for lines.Scan() {
			if value, ok := strings.CutPrefix(lines.Text(), "FUNDED_GATEWAY_URL="); ok {
				return value
			}
			t.Log(lines.Text())
		}
		stop()
		t.Fatalf("Gateway process did not open a local listener: %s", &stderr)
		return ""
	}
	return signer, start, stop
}
