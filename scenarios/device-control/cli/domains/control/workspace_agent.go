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
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	deviceTargetControlHeader = "X-Device-Target-Control"
	desktopTarget             = "host-desktop"
	desktopFrameHeader        = "X-Device-Target-Frame"
)

func workspaceAgentCommands(core *cliapp.ScenarioApp, resolve func(context.Context, string, string) (cliutil.WorkspaceTargetCredential, error)) []cliapp.Command {
	target := []cliapp.Positional{{Name: "target", Required: true, Description: "shared Android target ID or host-desktop for a reviewed Web Console turn"}}
	control := cliapp.Flag{Name: "control", Required: true, Description: "control_id from agent attach"}
	frameRevision := cliapp.Flag{Name: "frame-revision", Description: "single-use frame_revision from agent frame, required for host-desktop"}
	request := func(ctx cliapp.RunContext, method, action, revision string, body any) ([]byte, error) {
		targetID := ctx.Positional("target")
		headers := map[string]string{}
		if ctx.FlagDeclared("control") {
			headers[deviceTargetControlHeader] = ctx.Flag("control")
		}
		if targetID == desktopTarget {
			if action == "input" {
				parsed, err := uuid.Parse(revision)
				if err != nil || parsed == uuid.Nil || parsed.String() != revision {
					return nil, fmt.Errorf("observe a fresh desktop frame and pass its --frame-revision")
				}
			}
			if revision != "" {
				headers[desktopFrameHeader] = revision
			}
		} else {
			if revision != "" {
				return nil, fmt.Errorf("--frame-revision is only available for host-desktop")
			}
			credential, err := resolve(context.Background(), "device", targetID)
			switch {
			case err == nil:
				headers[cliutil.HeaderWorkspaceTargetCredential] = credential.Token
			case !errors.Is(err, cliutil.ErrWorkspaceTargetCredentialMissing):
				return nil, err
			}
		}
		path := "/device/targets/" + url.PathEscape(targetID) + "/agent/" + action
		return core.RequestWithHeaders(method, path, nil, body, headers)
	}
	gesture := func(kind string) cliapp.Command {
		flags := []cliapp.Flag{
			control,
			{Name: "x", Required: true, Description: "starting horizontal pixel coordinate"},
			{Name: "y", Required: true, Description: "starting vertical pixel coordinate"},
			{Name: "width", Required: true, Description: "observed frame width"},
			{Name: "height", Required: true, Description: "observed frame height"},
		}
		if kind == "swipe" {
			flags = append(flags,
				cliapp.Flag{Name: "end-x", Required: true, Description: "final horizontal pixel coordinate"},
				cliapp.Flag{Name: "end-y", Required: true, Description: "final vertical pixel coordinate"},
				cliapp.Flag{Name: "duration-ms", Required: true, Description: "gesture duration from 1 to 1000 ms"})
		}
		coordinates := flags[1:]
		if kind == "tap" {
			flags = append(flags, frameRevision)
		}
		return command(kind, "Send a bounded "+kind+" in the current device frame", cliapp.ArgSchema{Positionals: target, Flags: flags}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"kind": kind}
			if kind == "swipe" && ctx.Positional("target") == desktopTarget {
				return fmt.Errorf("desktop turns support a primary tap and navigation keys only")
			}
			for _, flag := range coordinates {
				value, err := strconv.Atoi(ctx.Flag(flag.Name))
				if err != nil {
					return fmt.Errorf("%s must be an integer", flag.Name)
				}
				body[strings.ReplaceAll(flag.Name, "-", "_")] = value
			}
			revision := ""
			if kind == "tap" {
				revision = ctx.Flag(frameRevision.Name)
			}
			if _, err := request(ctx, http.MethodPost, "input", revision, body); err != nil {
				return err
			}
			return emitValue(ctx, map[string]string{"status": "applied"}, "Device "+kind+" applied")
		})
	}
	return []cliapp.Command{
		command("emulator", "Start or resume this run's isolated temporary Android emulator", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			data, err := core.APIClient.WithTimeout(155*time.Second).Request(http.MethodPost, core.APIPath("/device/targets/agent/emulator"), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, data, "Agent emulator")
		}),
		command("attach", "Attach to a shared device or request a reviewed Web Console turn. Local operators use agent-session create host-desktop", cliapp.ArgSchema{Positionals: target}, func(ctx cliapp.RunContext) error {
			data, err := request(ctx, http.MethodPost, "attach", "", nil)
			var refusal *cliutil.APIError
			if ctx.Positional("target") == desktopTarget && errors.As(err, &refusal) && refusal.Code == "agent_identity_required" {
				return fmt.Errorf("%s: %s. This command requests a reviewed Web Console turn. For local operator access use device-control agent-session create host-desktop --json", refusal.Code, refusal.Message)
			}
			if err != nil {
				return err
			}
			return emit(ctx, data, "Agent device turn")
		}),
		command("frame", "Save the current device frame during this agent turn", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{
			control, {Name: "out", Required: true, Description: "new PNG output path"},
		}}, func(ctx cliapp.RunContext) error {
			revision := ""
			if ctx.Positional("target") == desktopTarget {
				revision = uuid.NewString()
			}
			data, err := request(ctx, http.MethodGet, "frame", revision, nil)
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
			receipt := map[string]any{"path": ctx.Flag("out"), "width": frame.Width, "height": frame.Height}
			if revision != "" {
				receipt["frame_revision"] = revision
			}
			return emitValue(ctx, receipt, "Device frame saved")
		}),
		gesture("tap"),
		gesture("swipe"),
		command("key", "Send a navigation key during this agent turn", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{control, frameRevision, {Name: "key", Required: true, Description: "back, up, down, left, right, select or home (Android only)"}}}, func(ctx cliapp.RunContext) error {
			key := ctx.Flag("key")
			switch key {
			case "back", "home", "up", "down", "left", "right", "select":
			default:
				return fmt.Errorf("choose a supported navigation key")
			}
			if key == "home" && ctx.Positional("target") == desktopTarget {
				return fmt.Errorf("desktop turns support arrows, back and select")
			}
			if _, err := request(ctx, http.MethodPost, "input", ctx.Flag(frameRevision.Name), map[string]string{"kind": key}); err != nil {
				return err
			}
			return emitValue(ctx, map[string]string{"status": "applied"}, "Navigation key applied")
		}),
		command("release", "End this turn and stop a temporary emulator owned by this run", cliapp.ArgSchema{Positionals: target, Flags: []cliapp.Flag{control}}, func(ctx cliapp.RunContext) error {
			if _, err := request(ctx, http.MethodPost, "release", "", nil); err != nil {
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
