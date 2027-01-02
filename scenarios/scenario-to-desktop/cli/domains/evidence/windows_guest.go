package evidence

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"scenario-to-desktop/cli/internal/windowsguest"

	"github.com/vrooli/cli-core/cliapp"
)

func windowsGuestSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "case", Required: true, Description: "Approved Windows lifecycle case JSON", LocalOnly: true},
		{Name: "state-dir", Required: true, Description: "Durable state directory under the approved data_root", LocalOnly: true},
		{Name: "recorder", Description: "Path to Record-WindowsLifecycle.ps1", LocalOnly: true},
		{Name: "ffmpeg", Description: "Explicit ffmpeg.exe path", LocalOnly: true},
		{Name: "ffprobe", Description: "Explicit ffprobe.exe path", LocalOnly: true},
		{Name: "owned-window-only", Bool: true, Description: "Capture only verified application windows; never the desktop", LocalOnly: true},
		{Name: "window-identity", Description: "Strict owned-window-targets/v1 JSON path for approved executable paths and hashes", LocalOnly: true},
		{Name: "resume", Bool: true, Description: "Resume an in-progress approved case after reboot", LocalOnly: true},
		{Name: "verify-only", Bool: true, Description: "Validate case, durable state, receipts and manifest without recording", LocalOnly: true},
	}}
}

type consolePrompter struct{}

func (consolePrompter) Confirm(action, scope, prompt string) (bool, error) {
	fmt.Println(prompt)
	fmt.Printf("Type ALLOW %s %s to grant: ", strings.ToUpper(action), strings.ToUpper(scope))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	want := "ALLOW " + strings.ToUpper(action) + " " + strings.ToUpper(scope)
	return strings.TrimSpace(line) == want, nil
}

func (c *Commands) windowsGuestPrimitive() cliapp.PrimitiveHandler {
	return cliapp.Action(
		func(ctx cliapp.OperationContext) (windowsguest.Outcome, error) {
			if ctx.BoolFlag("verify-only") {
				return windowsguest.VerifyOnly(ctx.Flag("case"), ctx.Flag("state-dir"))
			}
			return windowsguest.Run(ctx.Flag("case"), windowsguest.Runtime{
				Host:               windowsguest.DefaultHost(),
				Prompter:           consolePrompter{},
				Recorder:           ctx.Flag("recorder"),
				FFmpeg:             ctx.Flag("ffmpeg"),
				Ffprobe:            ctx.Flag("ffprobe"),
				StateDir:           ctx.Flag("state-dir"),
				OwnedWindowOnly:    ctx.BoolFlag("owned-window-only"),
				WindowIdentityPath: ctx.Flag("window-identity"),
			}, ctx.BoolFlag("resume"))
		},
		func(_ cliapp.OperationContext, outcome windowsguest.Outcome) cliapp.MutationReport {
			report := cliapp.MutationReport{
				Result:  []string{fmt.Sprintf("Windows guest qualification %s.", outcome.Status)},
				Changes: []string{fmt.Sprintf("State: %s; event log digest: %s", outcome.StatePath, outcome.EventDigest)},
			}
			if len(outcome.Completed) > 0 {
				report.Changes = append(report.Changes, "Completed actions: "+strings.Join(outcome.Completed, ", "))
			}
			return report
		},
	)
}
