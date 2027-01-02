package controlplane

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

type processExit int

func (e processExit) Error() string { return "nonzero exit" }
func (e processExit) ExitCode() int { return int(e) }

const degradedReply = `{"success":true,"scenarios":[{"name":"notes","status":"started","health":"degraded","verdict":"degraded","operation":{"scenario":"notes","operation":"start","status":"succeeded","verdict":"degraded","error":""}}]}`

func TestDegradedStartKeepsAlwaysOnAndWakes(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "when_needed"}}})
	h.door.command = func(ctx context.Context, args ...string) ([]byte, error) {
		_, err := h.vrooli(ctx, args...)
		if err != nil {
			return nil, err
		}
		answer := degradedReply
		if len(h.asked) > 1 {
			answer = strings.Replace(answer, "started", "already_running", 1)
		}
		return []byte(answer), &CommandError{cause: processExit(2)}
	}
	woke, err := h.door.Wake(t.Context(), "notes")
	if err != nil || !woke.WasAsleep {
		t.Fatalf("wake = %+v, %v", woke, err)
	}
	if err := h.door.SetMode(t.Context(), "notes", operatorstate.ModeAlwaysOn); err != nil {
		t.Fatal(err)
	}
	h.askedFor("scenario start notes", "scenario start notes")
}

func TestOnlyConfirmedDegradedStartsMayExitTwo(t *testing.T) {
	issue := &CommandError{cause: processExit(2)}
	for _, tc := range []struct {
		name, reply string
		cause       error
		args        string
	}{
		{"ordinary failure", degradedReply, processExit(1), "scenario start notes"},
		{"timeout", degradedReply, processExit(124), "scenario start notes"},
		{"cancellation", degradedReply, context.Canceled, "scenario start notes"},
		{"other app", degradedReply, issue, "scenario start mail"},
		{"resource", degradedReply, issue, "resource start notes"},
		{"stop", degradedReply, issue, "scenario stop notes"},
		{"no verdict", `{"success":true,"scenarios":[{"name":"notes","status":"started","health":"degraded"}]}`, issue, "scenario start notes"},
		{"false success", strings.Replace(degradedReply, "true", "false", 1), issue, "scenario start notes"},
		{"stopped", strings.Replace(degradedReply, "started", "stopped", 1), issue, "scenario start notes"},
		{"conflicting operation", strings.Replace(degradedReply, "succeeded", "failed", 1), issue, "scenario start notes"},
		{"extra app", strings.Replace(degradedReply, "}]", `},{"name":"mail"}]`, 1), issue, "scenario start notes"},
		{"truncated", degradedReply[:80], issue, "scenario start notes"},
		{"error output", `{"error":"invalid arguments"}`, issue, "scenario start notes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			door := &Door{command: func(context.Context, ...string) ([]byte, error) { return []byte(tc.reply), tc.cause }}
			if _, err := door.vrooli(t.Context(), strings.Fields(tc.args)...); !errors.Is(err, tc.cause) {
				t.Fatalf("lost original failure: %v", err)
			}
		})
	}
}
