package control

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

func TestWorkspaceAgentCommandsUseNativeTargetCredential(t *testing.T) {
	const targetID = "android-0123456789abcdef"
	const controlID = "d6320cc5-8c61-4f29-8a22-8e13825159af"
	const native = "aquila-native-target:v1:fixture"
	ordinary := base64.RawURLEncoding.EncodeToString([]byte(`{"run_id":"ordinary-fixture","iat":1,"exp":2}`)) + "." +
		base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	brokerErr := errors.New("native authority unavailable")
	var frame bytes.Buffer
	require.NoError(t, png.Encode(&frame, image.NewGray(image.Rect(0, 0, 2, 2))))

	for _, fixture := range []struct {
		name       string
		resolveErr error
		wantNative string
		wantBearer string
		wantRun    string
	}{
		{name: "native", wantNative: native},
		{name: "ordinary", resolveErr: cliutil.ErrWorkspaceTargetCredentialMissing, wantBearer: "Bearer ambient-fixture", wantRun: ordinary},
		{name: "authority unavailable", resolveErr: brokerErr},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			requests := make(chan string, 4)
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					_, _ = w.Write([]byte(`{"status":"healthy"}`))
					return
				}
				requests <- r.Method + " " + r.URL.Path
				assert.Equal(t, fixture.wantNative, r.Header.Get(cliutil.HeaderWorkspaceTargetCredential))
				assert.Equal(t, fixture.wantBearer, r.Header.Get("Authorization"))
				assert.Equal(t, fixture.wantRun, r.Header.Get(cliutil.HeaderAgentIdentityToken))
				assert.Empty(t, r.Header.Get(cliutil.HeaderAgentOperationToken))
				switch filepath.Base(r.URL.Path) {
				case "attach":
					assert.Empty(t, r.Header.Get(deviceTargetControlHeader))
					_, _ = w.Write([]byte(`{"control_id":"` + controlID + `"}`))
				case "frame":
					assert.Equal(t, controlID, r.Header.Get(deviceTargetControlHeader))
					_, _ = w.Write(frame.Bytes())
				case "tap", "release":
					assert.Equal(t, controlID, r.Header.Get(deviceTargetControlHeader))
					w.WriteHeader(http.StatusNoContent)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Setenv(cliutil.EnvIdentityToken, ordinary)
			core.Config.Token = "ambient-fixture"
			lookups := 0
			commands := workspaceAgentCommands(core, func(_ context.Context, kind, target string) (cliutil.WorkspaceTargetCredential, error) {
				lookups++
				require.Equal(t, "device", kind)
				require.Equal(t, targetID, target)
				return cliutil.WorkspaceTargetCredential{Token: native}, fixture.resolveErr
			})
			core.SetCommandsWithSubgroups(nil, []cliapp.SubcommandGroup{{Name: "agent", NeedsAPI: true, Subcommands: commands}})
			out := filepath.Join(t.TempDir(), "device-frame.png")
			calls := []struct {
				method string
				action string
				flags  []string
			}{
				{method: http.MethodPost, action: "attach"},
				{method: http.MethodGet, action: "frame", flags: []string{"--control", controlID, "--out", out}},
				{method: http.MethodPost, action: "tap", flags: []string{"--control", controlID, "--x", "0", "--y", "1", "--width", "2", "--height", "2"}},
				{method: http.MethodPost, action: "release", flags: []string{"--control", controlID}},
			}
			for _, call := range calls {
				args := append([]string{"agent", call.action, targetID, "--json"}, call.flags...)
				err := core.CLI.Run(args)
				if fixture.resolveErr == brokerErr {
					require.ErrorContains(t, err, brokerErr.Error())
					continue
				}
				require.NoError(t, err)
				select {
				case request := <-requests:
					require.Equal(t, call.method+" /api/v1/device/targets/"+targetID+"/agent/"+call.action, request)
				default:
					t.Fatal("command made no target request")
				}
			}
			require.Equal(t, len(calls), lookups)
			require.Empty(t, requests)
			if fixture.resolveErr != brokerErr {
				saved, err := os.ReadFile(out)
				require.NoError(t, err)
				require.Equal(t, frame.Bytes(), saved)
			}
		})
	}
}
