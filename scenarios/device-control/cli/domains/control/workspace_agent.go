package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const deviceTargetControlHeader = "X-Device-Target-Control"

func workspaceAgentCommands(core *cliapp.ScenarioApp, resolve func(context.Context, string, string) (cliutil.WorkspaceTargetCredential, error)) []cliapp.Command {
	target := []cliapp.Positional{{Name: "target", Required: true, Description: "exact Android target ID from Aquila"}}
	control := cliapp.Flag{Name: "control", Required: true, Description: "control_id from agent attach"}
	request := func(ctx cliapp.RunContext, method, action string, body any) ([]byte, error) {
		targetID := ctx.Positional("target")
		headers := map[string]string{}
		if ctx.FlagDeclared("control") {
			headers[deviceTargetControlHeader] = ctx.Flag("control")
		}
		credential, err := resolve(context.Background(), "device", targetID)
		switch {
		case err == nil:
			headers[cliutil.HeaderWorkspaceTargetCredential] = credential.Token
		case !errors.Is(err, cliutil.ErrWorkspaceTargetCredentialMissing):
			return nil, err
		}
		path := "/device/targets/" + url.PathEscape(targetID) + "/agent/" + action
		return core.RequestWithHeaders(method, path, nil, body, headers)
	}
	return []cliapp.Command{
		command("attach", "Attach this run to an Android target shared in Aquila", cliapp.ArgSchema{Positionals: target}, func(ctx cliapp.RunContext) error {
			data, err := request(ctx, http.MethodPost, "attach", nil)
			if err != nil {
				return err
			}
			return emit(ctx, data, "Agent device turn")
		}),
		command("frame", "Save the current Android frame during this agent turn", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{
			control, {Name: "out", Required: true, Description: "new PNG output path"},
		}}, func(ctx cliapp.RunContext) error {
			data, err := request(ctx, http.MethodGet, "frame", nil)
			if err != nil {
				return err
			}
			frame, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				return fmt.Errorf("decode device PNG: %w", err)
			}
			if err := saveDeviceFrame(ctx.Flag("out"), data); err != nil {
				return err
			}
			return emitValue(ctx, map[string]any{"path": ctx.Flag("out"), "width": frame.Width, "height": frame.Height}, "Device frame saved")
		}),
		command("tap", "Tap a point in the current Android frame during this agent turn", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{
			control,
			{Name: "x", Required: true, Description: "horizontal pixel coordinate"},
			{Name: "y", Required: true, Description: "vertical pixel coordinate"},
			{Name: "width", Required: true, Description: "observed frame width"},
			{Name: "height", Required: true, Description: "observed frame height"},
		}}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"kind": "tap"}
			for _, flag := range []string{"x", "y", "width", "height"} {
				value, err := strconv.Atoi(ctx.Flag(flag))
				if err != nil {
					return fmt.Errorf("%s must be an integer", flag)
				}
				body[flag] = value
			}
			if _, err := request(ctx, http.MethodPost, "tap", body); err != nil {
				return err
			}
			return emitValue(ctx, map[string]string{"status": "applied"}, "Device tap applied")
		}),
		command("release", "End this agent turn and leave the Android target running", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{control}}, func(ctx cliapp.RunContext) error {
			if _, err := request(ctx, http.MethodPost, "release", nil); err != nil {
				return err
			}
			return emitValue(ctx, map[string]string{"status": "released"}, "Agent device turn released")
		}),
	}
}

func saveDeviceFrame(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create device PNG: %w", err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return fmt.Errorf("write device PNG: %w", writeErr)
		}
		return fmt.Errorf("close device PNG: %w", closeErr)
	}
	return nil
}
