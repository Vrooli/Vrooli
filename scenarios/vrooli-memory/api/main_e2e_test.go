//go:build e2e

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	harness "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/harness"
	harnessc "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/harness/harness_v1connect"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall"
	recallc "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall/recall_v1connect"
)

// Verify this API entry point serves its own healthy response and terminates.
// boottest owns process setup, isolated storage, deadlines, and diagnostics.
func TestE2E_BinaryBootsAndServesHealth(t *testing.T) {
	variant := "memory-e2e-" + strings.ToLower(rand.Text())
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("# Isolated test instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	boottest.Run(t, boottest.Config{
		Service: "vrooli-memory-api", Variant: variant,
		Env: []string{"HOME=" + t.TempDir(), "VROOLI_MEMORY_WORKSPACE_ROOT=" + workspace, "VROOLI_MEMORY_TEAM_ACCESS=true", "VROOLI_MEMORY_MAINTENANCE_INTERVAL=0", "VROOLI_VARIANT_DEPENDENCIES=source-ledger"},
		AfterHealthy: func(ctx context.Context, shared string) error {
			checkHarness := func(c *http.Client, endpoint string, code connect.Code) error {
				client := harnessc.NewHarnessServiceClient(c, endpoint)
				req := connect.NewRequest(&harness.GetImportStatusRequest{Runtime: "claude-code"})
				req.Header().Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
				_, err := client.GetImportStatus(ctx, req)
				if connect.CodeOf(err) != code {
					return fmt.Errorf("harness ingress: wanted %s, got %v", code, err)
				}
				return nil
			}
			if err := checkHarness(http.DefaultClient, shared, connect.CodePermissionDenied); err != nil || !localhttp.Supported {
				return err
			}
			private := &http.Client{Transport: localhttp.NewTransport(cliutil.InstanceSlug("vrooli-memory", variant), false)}
			if err := checkHarness(private, localhttp.BaseURL, connect.CodeNotFound); err != nil {
				return err
			}
			browser := &http.Client{Transport: localhttp.NewScenarioBrowserTransport("vrooli-memory@" + variant)}
			if err := checkHarness(browser, localhttp.BaseURL, connect.CodePermissionDenied); err != nil {
				return err
			}
			_, err := recallc.NewRecallServiceClient(private, localhttp.BaseURL).Recall(ctx, connect.NewRequest(&recall.RecallRequest{Query: "isolated fixture"}))
			if connect.CodeOf(err) != connect.CodeUnavailable {
				return fmt.Errorf("isolated Ledger outage: wanted unavailable, got %v", err)
			}
			return nil
		},
	})
}
