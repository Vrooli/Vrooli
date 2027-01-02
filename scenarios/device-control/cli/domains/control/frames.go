package control

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

// deviceFramesCommand captures a bounded batch of workspace frames under a
// held lease. A dispatched node runs it with --bundle-out; the node's local API
// admits the lease locally or confirms it against Bridge before capture.
func deviceFramesCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return command("frames", "Capture a bounded batch of workspace frames under a held lease", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id or unique cross-node identity"}},
		Flags: []cliapp.Flag{
			{Name: "lease", Required: true, Description: "held lease token"},
			{Name: "actor", Default: "cli", Description: "lease actor"},
			{Name: "count", Default: "1", Description: "frames to capture (1-64)"},
			{Name: "max-ms", Default: "1500", Description: "bounded capture window in milliseconds (100-8000)"},
			{Name: "bundle-out", Required: true, Description: "write the bounded frame bundle to this file"},
		},
	}, func(ctx cliapp.RunContext) error {
		count, err := strconv.Atoi(ctx.Flag("count"))
		if err != nil || count < 1 || count > framebundle.MaxFrames {
			return fmt.Errorf("count must be between 1 and %d", framebundle.MaxFrames)
		}
		maxMS, err := strconv.ParseInt(ctx.Flag("max-ms"), 10, 64)
		if err != nil || maxMS < 100 || maxMS > 8000 {
			return fmt.Errorf("max-ms must be between 100 and 8000")
		}
		body, err := json.Marshal(map[string]any{
			"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"),
			"count": count, "max_ms": maxMS,
		})
		if err != nil {
			return err
		}
		path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/frames"
		data, err := core.APIClient.WithTimeout(30*time.Second).Request(http.MethodPost, core.APIPath(path), nil, body)
		if err != nil {
			return err
		}
		frames, err := framebundle.Read(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("decode workspace frame bundle: %w", err)
		}
		out := ctx.Flag("bundle-out")
		if err := writeAtomicFile(out, func(w io.Writer) error {
			_, writeErr := w.Write(data)
			return writeErr
		}); err != nil {
			return fmt.Errorf("write workspace frame bundle: %w", err)
		}
		return emitValue(ctx, map[string]any{"frames": len(frames), "bundle": out}, "Workspace frames")
	})
}
