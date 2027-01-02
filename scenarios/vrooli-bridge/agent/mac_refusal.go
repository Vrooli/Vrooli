package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"

	"github.com/vrooli/platform-go/desktopowner"
)

// Only an explicit, signed review can ask for the most recent local Apple
// refusal. Never raise privileges, request private fields or forward logs.
// No account name, filter, path or time range comes from the requester.
func appleRefusal(ctx context.Context, account string) desktopowner.MacRefusal {
	const filter = `process == "screensharingd" AND eventMessage CONTAINS "Authentication: FAILED" AND eventMessage CONTAINS "Viewer Address: 127.0.0.1 ::"`
	cmd := exec.CommandContext(ctx, "/usr/bin/log", "show", "--last", "30m", "--style", "ndjson", "--predicate", filter)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return desktopowner.MacRefusalUnknown
	}
	result := lastAppleRefusal(out, account)
	out.Close()
	if cmd.Wait() != nil || ctx.Err() != nil {
		return desktopowner.MacRefusalUnknown
	}
	return result
}

func lastAppleRefusal(input io.Reader, account string) desktopowner.MacRefusal {
	reader := &io.LimitedReader{R: input, N: 128 << 10}
	lines := bufio.NewScanner(reader)
	last := desktopowner.MacRefusalNotFound
	for lines.Scan() {
		var event struct {
			Message string `json:"eventMessage"`
		}
		if json.Unmarshal(lines.Bytes(), &event) != nil {
			continue
		}
		fields, ok := strings.CutPrefix(strings.TrimSpace(event.Message), "Authentication: FAILED :: User Name: ")
		if !ok {
			continue
		}
		name, ok := strings.CutSuffix(fields, " :: Viewer Address: 127.0.0.1 :: Type: DH")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "", "(null)":
			last = desktopowner.MacRefusalNoName
		case account:
			last = desktopowner.MacRefusalPaired
		case "<private>", "<redacted>", "<sensitive>":
			last = desktopowner.MacRefusalPrivate
		default:
			last = desktopowner.MacRefusalOtherName
		}
	}
	if lines.Err() != nil || reader.N == 0 {
		return desktopowner.MacRefusalUnknown
	}
	return last
}
