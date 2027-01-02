package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

// deviceMediaStreamCommand opens a persistent node-side live-media session and
// writes its length-prefixed mediabundle records to stdout until the caller
// closes stdin or interrupts the command. It is the node half of the
// persistent Bridge media byte stream.
func deviceMediaStreamCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("media-stream", "Stream persistent live-media bundles as length-prefixed records until stdin closes or interrupted", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id or unique cross-node identity"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "held observation lease token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
			{Name: "mode", Default: mediabundle.ModeFrames, Description: "live media mode: frames or h264"},
		},
	}, func(ctx cliapp.RunContext) error {
		mode := strings.ToLower(strings.TrimSpace(ctx.Flag("mode")))
		if mode != mediabundle.ModeFrames && mode != mediabundle.ModeH264 {
			return fmt.Errorf("mode must be %q or %q", mediabundle.ModeFrames, mediabundle.ModeH264)
		}
		streamCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		go func() {
			var buf [1]byte
			_, _ = mediaStreamInput.Read(buf[:])
			stop()
		}()
		return streamMedia(streamCtx, core, ctx.Positional("id"), ctx.Flag("lease"), ctx.Flag("actor"), mode, ctx.Stdout())
	})
}

var mediaStreamInput io.Reader = os.Stdin

// streamMedia runs the open/pull/close lifecycle and emits one length-prefixed
// mediabundle record per pull. Idle bundles are emitted too so the remote
// viewer can render H.264 liveness heartbeats without a second stream.
func streamMedia(ctx context.Context, core *cliapp.ScenarioApp, id, leaseToken, actor, mode string, out io.Writer) error {
	id = strings.TrimSpace(id)
	leaseToken = strings.TrimSpace(leaseToken)
	actor = strings.TrimSpace(actor)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if id == "" || leaseToken == "" {
		return fmt.Errorf("media stream requires a device id and lease token")
	}
	if actor == "" {
		actor = "cli"
	}
	if mode != mediabundle.ModeFrames && mode != mediabundle.ModeH264 {
		return fmt.Errorf("mode must be %q or %q", mediabundle.ModeFrames, mediabundle.ModeH264)
	}
	openBody, err := json.Marshal(map[string]any{"actor": actor, "lease_token": leaseToken, "mode": mode})
	if err != nil {
		return err
	}
	openPath := "/devices/" + url.PathEscape(id) + "/media-sessions"
	opened, err := core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath(openPath), nil, openBody)
	if err != nil {
		return err
	}
	var info struct {
		SessionID string `json:"session_id"`
		Mode      string `json:"mode"`
	}
	if err := json.Unmarshal(opened, &info); err != nil {
		return fmt.Errorf("decode media stream session: %w", err)
	}
	if strings.TrimSpace(info.SessionID) == "" {
		return fmt.Errorf("media stream open returned no session id")
	}
	if info.Mode != "" && info.Mode != mode {
		return fmt.Errorf("media stream open returned mode %q, want %q", info.Mode, mode)
	}
	sessionID := strings.TrimSpace(info.SessionID)
	closeURL := "/devices/" + url.PathEscape(id) + "/media-sessions/" + url.PathEscape(sessionID) + "/close"
	defer func() {
		body, _ := json.Marshal(map[string]any{"actor": actor, "lease_token": leaseToken})
		_, _ = core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath(closeURL), nil, body)
	}()
	pullURL := "/devices/" + url.PathEscape(id) + "/media-sessions/" + url.PathEscape(sessionID) + "/pull"
	var after uint64
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		body, err := json.Marshal(map[string]any{"actor": actor, "lease_token": leaseToken, "after": after, "max_ms": 1000})
		if err != nil {
			return err
		}
		data, err := core.APIClient.WithTimeout(30*time.Second).Request(http.MethodPost, core.APIPath(pullURL), nil, body)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		bundle, err := mediabundle.Read(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("decode media stream bundle: %w", err)
		}
		if err := mediabundle.WriteRecord(out, bundle); err != nil {
			return fmt.Errorf("write media stream record: %w", err)
		}
		after = bundle.NextSeq
		if bundle.Status == mediabundle.StatusStale {
			return fmt.Errorf("media stream continuation is stale; restart from a keyframe")
		}
	}
}

// deviceMediaOpenCommand opens a persistent node-side live-media session under
// a held or Bridge-confirmed observation lease. The node captures continuously
// between bounded pulls so a remote viewer does not restart an encoder per
// batch.
func deviceMediaOpenCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("media-open", "Open a persistent node-side live-media session under a held lease", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id or unique cross-node identity"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "held observation lease token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
			{Name: "mode", Default: mediabundle.ModeFrames, Description: "live media mode: frames or h264"},
		},
	}, func(ctx cliapp.RunContext) error {
		mode := strings.ToLower(strings.TrimSpace(ctx.Flag("mode")))
		if mode != mediabundle.ModeFrames && mode != mediabundle.ModeH264 {
			return fmt.Errorf("mode must be %q or %q", mediabundle.ModeFrames, mediabundle.ModeH264)
		}
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"), "mode": mode,
		})
		if err != nil {
			return err
		}
		path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/media-sessions"
		data, err := core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath(path), nil, body)
		if err != nil {
			return err
		}
		return emit(ctx, data, "Live media session")
	})
}

// deviceMediaPullCommand pulls the next bounded media bundle from a persistent
// live-media session. Frames are latest-frame; H.264 carries an ordered,
// gap-free picture run or an explicit stale continuation.
func deviceMediaPullCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("media-pull", "Pull the next bounded media batch from a persistent live-media session", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id or unique cross-node identity"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "held observation lease token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
			{Name: "session", Required: true, Description: "media session id from media-open"},
			{Name: "after", Default: "0", Description: "last sequence already received"},
			{Name: "max-ms", Default: "1000", Description: "bounded wait for new media in milliseconds (100-8000)"},
			{Name: "bundle-out", Required: true, Description: "write the bounded media bundle to this file"},
		},
	}, func(ctx cliapp.RunContext) error {
		after, err := strconv.ParseUint(ctx.Flag("after"), 10, 64)
		if err != nil {
			return fmt.Errorf("after must be a non-negative sequence")
		}
		maxMS, err := strconv.ParseInt(ctx.Flag("max-ms"), 10, 64)
		if err != nil || maxMS < 100 || maxMS > 8000 {
			return fmt.Errorf("max-ms must be between 100 and 8000")
		}
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"), "after": after, "max_ms": maxMS,
		})
		if err != nil {
			return err
		}
		path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/media-sessions/" + url.PathEscape(ctx.Flag("session")) + "/pull"
		data, err := core.APIClient.WithTimeout(30*time.Second).Request(http.MethodPost, core.APIPath(path), nil, body)
		if err != nil {
			return err
		}
		bundle, err := mediabundle.Read(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("decode live media bundle: %w", err)
		}
		out := ctx.Flag("bundle-out")
		if err := writeAtomicFile(out, func(w io.Writer) error {
			_, writeErr := w.Write(data)
			return writeErr
		}); err != nil {
			return fmt.Errorf("write live media bundle: %w", err)
		}
		return emitValue(ctx, map[string]any{
			"session": bundle.SessionID, "mode": bundle.Mode, "status": bundle.Status,
			"next_seq": bundle.NextSeq, "frames": len(bundle.Frames), "pictures": len(bundle.Pictures), "bundle": out,
		}, "Live media pull")
	})
}

// deviceMediaCloseCommand stops a persistent live-media session and releases
// its node-local observation session.
func deviceMediaCloseCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("media-close", "Close a persistent node-side live-media session", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id or unique cross-node identity"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "held observation lease token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
			{Name: "session", Required: true, Description: "media session id from media-open"},
		},
	}, func(ctx cliapp.RunContext) error {
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"),
		})
		if err != nil {
			return err
		}
		path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/media-sessions/" + url.PathEscape(ctx.Flag("session")) + "/close"
		data, err := core.APIClient.WithTimeout(20*time.Second).Request(http.MethodPost, core.APIPath(path), nil, body)
		if err != nil {
			return err
		}
		return emit(ctx, data, "Live media session")
	})
}
