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
				case "input", "release":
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
				{method: http.MethodPost, action: "swipe", flags: []string{"--control", controlID, "--x", "0", "--y", "0", "--width", "2", "--height", "2", "--end-x", "1", "--end-y", "1", "--duration-ms", "280"}},
				{method: http.MethodPost, action: "key", flags: []string{"--control", controlID, "--key", "home"}},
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
					action := call.action
					if action == "tap" || action == "swipe" || action == "key" {
						action = "input"
					}
					require.Equal(t, call.method+" /api/v1/device/targets/"+targetID+"/agent/"+action, request)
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

func TestWorkspaceAgentDesktopUsesOrdinaryIdentityAndSingleFrame(t *testing.T) {
	const controlID = "9b87d115-f2f0-43d8-9694-a963cb050f7d"
	run := base64.RawURLEncoding.EncodeToString([]byte(`{"run_id":"agent-fixture","iat":1,"exp":2}`)) + "." +
		base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))))
	observations, inputs := make(chan string, 2), make(chan string, 2)
	app := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
			return
		}
		assert.Empty(t, r.Header.Get(cliutil.HeaderWorkspaceTargetCredential))
		assert.Equal(t, run, r.Header.Get(cliutil.HeaderAgentIdentityToken))
		assert.Equal(t, controlID, r.Header.Get(deviceTargetControlHeader))
		revision := r.Header.Get(desktopFrameHeader)
		switch r.URL.Path {
		case "/api/v1/device/targets/host-desktop/agent/frame":
			observations <- revision
			_, _ = w.Write(picture.Bytes())
		case "/api/v1/device/targets/host-desktop/agent/input":
			inputs <- revision
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Setenv(cliutil.EnvIdentityToken, run)
	commands := workspaceAgentCommands(app, func(context.Context, string, string) (cliutil.WorkspaceTargetCredential, error) {
		t.Fatal("desktop must never attempt to borrow a mobile assignment")
		return cliutil.WorkspaceTargetCredential{}, nil
	})
	app.SetCommandsWithSubgroups(nil, []cliapp.SubcommandGroup{{Name: "agent", NeedsAPI: true, Subcommands: commands}})
	call := func(verb string, flags ...string) error {
		return app.CLI.Run(append([]string{"agent", verb, desktopTarget, "--json", "--control", controlID}, flags...))
	}
	var previous string
	for _, command := range [][]string{{"tap", "--x", "1", "--y", "1", "--width", "2", "--height", "2"}, {"key", "--key", "down"}} {
		require.ErrorContains(t, call(command[0], command[1:]...), "frame-revision")
		require.Empty(t, inputs)
		out := filepath.Join(t.TempDir(), "desktop.png")
		require.NoError(t, call("frame", "--out", out))
		info, err := os.Stat(out)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
		require.Len(t, observations, 1)
		revision := <-observations
		require.Len(t, revision, 36)
		require.NotEqual(t, previous, revision)
		require.NoError(t, call(command[0], append(command[1:], "--frame-revision", revision)...))
		require.Len(t, inputs, 1)
		require.Equal(t, revision, <-inputs)
		previous = revision
	}
	require.Error(t, call("key", "--key", "home", "--frame-revision", previous))
	require.Error(t, call("swipe", "--x", "0", "--y", "0", "--width", "2", "--height", "2", "--end-x", "1", "--end-y", "1", "--duration-ms", "100"))
	require.Empty(t, inputs)
}

func TestDesktopAttachExplainsLocalEntryOnlyForMissingIdentity(t *testing.T) {
	for _, code := range []string{"agent_identity_required", "owner_approval_pending", "agent_turn_refused"} {
		t.Run(code, func(t *testing.T) {
			app := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					_, _ = w.Write([]byte(`{"status":"healthy"}`))
					return
				}
				assert.Equal(t, "/api/v1/device/targets/host-desktop/agent/attach", r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				if code == "agent_identity_required" {
					w.WriteHeader(http.StatusUnauthorized)
				} else {
					w.WriteHeader(http.StatusForbidden)
				}
				_, _ = w.Write([]byte(`{"code":"` + code + `","message":"reviewed turn unavailable"}`))
			}))
			app.SetCommandsWithSubgroups(nil, []cliapp.SubcommandGroup{AgentGroup(app)})
			err := app.CLI.Run([]string{"agent", "attach", desktopTarget, "--json"})
			require.ErrorContains(t, err, "reviewed turn unavailable")
			require.ErrorContains(t, err, code)
			const local = "device-control agent-session create host-desktop"
			if code == "agent_identity_required" {
				require.ErrorContains(t, err, local)
			} else {
				require.NotContains(t, err.Error(), local)
			}
		})
	}
}
