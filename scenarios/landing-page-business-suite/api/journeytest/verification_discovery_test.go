//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Run only the verified, installed client supplied by the local release test.
// The listener records unexpected connections. Discovery needs no worker,
// actual buyer account, network requests or tool calls.
func TestInstalledVerificationPluginDiscovery(t *testing.T) {
	binary := os.Getenv("VROOLI_INSTALLED_VERIFICATION_CLIENT")
	if binary == "" {
		t.Skip("installed verification qualification is not enabled")
	}
	require.True(t, filepath.IsAbs(binary))
	var requests atomic.Int32
	listener := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer listener.Close()

	const pages = "../../ui/public/services/website-verification/agents/"
	read := func(name string, value any) {
		t.Helper()
		raw, err := os.ReadFile(pages + name)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, value))
	}
	var registration struct {
		Offer   string                         `json:"offer_id"`
		Owner   struct{ Args, Tools []string } `json:"private_owner"`
		Service struct {
			Args    []string
			Quote   []string `json:"quote_only"`
			Order   []string `json:"authorized_read_only"`
			Sandbox []string `json:"local_rehearsal"`
		}
	}
	read("plugin.json", &registration)
	var published map[string]any
	read("input.schema.json", &published)
	home := t.TempDir()
	pemFile, ticket := filepath.Join(home, "origin.pem"), filepath.Join(home, "order.json")
	require.NoError(t, os.WriteFile(pemFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: listener.Certificate().Raw}), 0600))
	fake, err := json.Marshal(map[string]string{"origin": listener.URL, "order_id": "57119c73-1846-4453-b0f4-8cc16015df65", "buyer_proof": strings.Repeat("a", 64)})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(ticket, fake, 0600))
	service := registration.Service
	connected := append([]string{}, service.Args...)
	connected = append(connected, "--sandbox-origin", listener.URL, "--sandbox-ca", pemFile)
	for _, tc := range []struct {
		name           string
		args, expected []string
	}{
		{"private owner", registration.Owner.Args, registration.Owner.Tools},
		{"advertised before configuration", service.Args, service.Sandbox},
		{"zero budget", connected, service.Quote},
		{"read only order", append(slices.Clone(connected), "--order-file", ticket), service.Order},
		{"capped rehearsal", append(slices.Clone(connected), "--max-sandbox-usd-minor", "100"), service.Sandbox},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, tc.args...)
			cmd.Dir = home
			cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + home}
			cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"lpbs-discovery","version":"1.0"},"capabilities":{}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}
`)
			output, err := cmd.Output()
			require.NoError(t, err)
			replies := json.NewDecoder(bytes.NewReader(output))
			var init struct {
				ID     int
				Result map[string]any
			}
			require.NoError(t, replies.Decode(&init))
			require.Equal(t, 1, init.ID)
			require.NotEmpty(t, init.Result)
			var listing struct {
				ID     int
				Result struct {
					Tools []struct {
						Name  string
						Input map[string]any `json:"inputSchema"`
					}
				}
			}
			require.NoError(t, replies.Decode(&listing))
			require.Equal(t, 2, listing.ID)
			var names []string
			for _, tool := range listing.Result.Tools {
				names = append(names, tool.Name)
				if tool.Name == registration.Offer || tool.Name == registration.Offer+"-site-challenge" || tool.Name == registration.Offer+"-preflight" {
					require.Equal(t, verificationConstraints(published), verificationConstraints(tool.Input), tool.Name)
				}
			}
			require.NotEmpty(t, names)
			require.ElementsMatch(t, tc.expected, names)
			require.Zero(t, requests.Load())
		})
	}
}

// Documentation can differ between CLI and HTTP. All structural constraints
// and accepted values must agree.
func verificationConstraints(fields map[string]any) map[string]any {
	result := make(map[string]any)
	for k, v := range fields {
		if k == "description" || k == "$schema" {
			continue
		}
		if nested, ok := v.(map[string]any); ok {
			v = verificationConstraints(nested)
		}
		result[k] = v
	}
	return result
}
