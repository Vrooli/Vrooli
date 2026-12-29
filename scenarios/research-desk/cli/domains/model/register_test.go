package model

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
	operatorv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/operator"
	operatorconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/operator/operator_v1connect"
)

type unavailableHubCourier struct {
	operatorconnect.OperatorServiceClient
}

func (unavailableHubCourier) ListNeedsYou(context.Context, *connect.Request[operatorv1.ListNeedsYouRequest]) (*connect.Response[operatorv1.ListNeedsYouResponse], error) {
	return connect.NewResponse(&operatorv1.ListNeedsYouResponse{
		Courier: &operatorv1.CourierStatus{HubReason: "notification-hub is unreachable"},
	}), nil
}

func TestCourierSnapshotReportsThatTheDeskCouldNotReadTheHub(t *testing.T) {
	payload := courierSnapshot(unavailableHubCourier{}, "books,reach")
	require.True(t, json.Valid([]byte(payload)))
	require.JSONEq(t, `{"items":[],"hub_reason":"notification-hub is unreachable"}`, payload)
}

// cliRoot is the CLI source folder as seen from this package's test directory.
const cliRoot = "../.."

func command(t *testing.T, root string) cliapp.Command {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join(cliRoot, "manifest.json"))
	require.NoError(t, err)
	group, err := Register(nil, manifest, root)
	require.NoError(t, err)
	for _, command := range group.Commands {
		if command.Name == "model" {
			return command
		}
	}
	t.Fatal("model command missing")
	return cliapp.Command{}
}

func TestSupervisionReadsTheOwnerHome(t *testing.T) {
	// This fixture represents a standalone local reader with no managed commission.
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "")
	manifest, err := os.ReadFile(filepath.Join(cliRoot, "manifest.json"))
	require.NoError(t, err)
	group, err := Register(nil, manifest, cliRoot)
	require.NoError(t, err)
	var supervision cliapp.Command
	for _, command := range group.Commands {
		if command.Name == "supervision" {
			supervision = command
		}
	}
	require.Equal(t, "supervision", supervision.Name)
	home := t.TempDir()
	ctx, out, errOut := parsed(t, supervision, "--home", home, "--role", "research-manager", "--json")
	require.NoError(t, supervision.RunCtx(ctx), errOut.String())
	var result struct {
		Home        string
		ModeMetrics []json.RawMessage `json:"mode_metrics"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &result))
	require.Equal(t, home, result.Home)
	require.NotNil(t, result.ModeMetrics)
	require.Empty(t, result.ModeMetrics)
	require.NoFileExists(t, filepath.Join(home, "supervision.jsonl"))
	ctx, out, errOut = parsed(t, supervision, "--home", home)
	require.NoError(t, supervision.RunCtx(ctx), errOut.String())
	require.Contains(t, out.String(), "No retained supervision history.")
	t.Setenv("VROOLI_RESEARCH_HOME", home)
	cohort := filepath.Join(home, "cohorts", "sample")
	require.NoError(t, os.MkdirAll(cohort, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cohort, "PACKET.json"), []byte(`{"schema":"research-desk.packet/v1","commission_id":"sample","plan":{"rows":[{"topic":"alpha","ws":"A1","owner":"a1_owner"}]}}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(cohort, "LAUNCH.json"), []byte(`{"schema":"research-desk.launch/v1","commission_id":"sample","web_console_session_id":"s","thread_id":"t"}`), 0600))
	ctx, out, errOut = parsed(t, supervision, "--home", cohort, "--commission-history", "--json")
	require.NoError(t, supervision.RunCtx(ctx), errOut.String())
	require.Contains(t, out.String(), "topic:alpha/A1")
	require.NoFileExists(t, filepath.Join(cohort, "supervision.jsonl"))
}

func parsed(t *testing.T, c cliapp.Command, args ...string) (cliapp.RunContext, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(c.Args, args, nil, &out, &errOut)
	require.NoError(t, err)
	return ctx, &out, &errOut
}

func TestSpecPassesTheVerbAndSuppliedFlagsToModelPy(t *testing.T) {
	c := command(t, cliRoot)
	ctx, _, _ := parsed(t, c, "reading", "--topic", "books", "--ws", "NB1", "--field", "check=a", "--field", "target=b", "--json")
	spec, err := Spec(ctx, cliRoot, ctx.JSON())
	require.NoError(t, err)
	require.Equal(t, "python3", spec.Command)
	require.Equal(t, []string{"-I", filepath.Join(cliRoot, "..", Script), "reading", "--topic", "books", "--ws", "NB1",
		"--field", "check=a", "--field", "target=b", "--json"}, spec.Args)
}

func TestSpecPassesFocusedExplainToModelPy(t *testing.T) {
	c := command(t, cliRoot)
	ctx, _, _ := parsed(t, c, "explain", "--topic", "books", "--focused", "--json")
	spec, err := Spec(ctx, cliRoot, ctx.JSON())
	require.NoError(t, err)
	require.Equal(t, []string{"-I", filepath.Join(cliRoot, "..", Script), "explain", "--topic", "books", "--focused", "--json"}, spec.Args)
}

func TestSpecWithoutTheScriptSaysHowToRunItDirectly(t *testing.T) {
	c := command(t, t.TempDir())
	ctx, _, _ := parsed(t, c, "check")
	_, err := Spec(ctx, t.TempDir(), false)
	require.ErrorContains(t, err, "run python3 -I <scenario>/"+Script+" directly")
	_, err = Spec(ctx, "", false)
	require.ErrorContains(t, err, "built without its source folder")
}

// TestModelCheckRunsTheScript runs `research-desk model check` end to end on
// the device-control proving-ground topic.
func TestModelCheckRunsTheScript(t *testing.T) {
	home := t.TempDir()
	src := filepath.Join(cliRoot, "..", "skills", "research-coordination", "scripts", "testdata", "model", "device-control-and-ambient-devices")
	dst := filepath.Join(home, "topics", "device-control-and-ambient-devices")
	require.NoError(t, filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	}))
	c := command(t, cliRoot)
	ctx, out, errOut := parsed(t, c, "check", "--home", home, "--topic", "device-control-and-ambient-devices")
	require.NoError(t, c.RunCtx(ctx), errOut.String())
	require.True(t, strings.HasPrefix(out.String(), "device-control-and-ambient-devices: ok"), out.String())
}
