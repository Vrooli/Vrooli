package world

import (
	"strings"
	"testing"

	clitest "prompt-manager/cli/internal/testutil"
)

func TestCommandsRegistersWorldCommand(t *testing.T) {
	group := Commands(nil)
	if group.Title != "World" || len(group.Commands) != 1 || group.Commands[0].Name != "world" {
		t.Fatalf("unexpected world command group: %+v", group)
	}
	command := group.Commands[0]
	if !command.NeedsAPI || !strings.Contains(command.HelpText, "--ambient-life") || command.Usage == "" {
		t.Fatalf("world help contract incomplete: %+v", command)
	}
}

func TestConfigReadsWorldService(t *testing.T) {
	ctx := clitest.NewContext(t)
	enabled := true
	ctx.Respond("GET", "/world-config", Config{Scene: "park", AmbientLife: &enabled})
	if err := route(ctx, []string{"config"}); err != nil {
		t.Fatalf("route: %v", err)
	}
	request := ctx.LastRequest()
	if request.Method != "GET" || request.Path != "/world-config" {
		t.Fatalf("unexpected request: %+v", request)
	}
}

func TestUpdateReadsThenWritesAmbientLife(t *testing.T) {
	ctx := clitest.NewContext(t)
	enabled := true
	disabled := false
	ctx.Respond("GET", "/world-config", Config{Scene: "park", QualityProfile: "high", AmbientLife: &enabled})
	ctx.Respond("PUT", "/world-config", Config{Scene: "park", QualityProfile: "high", AmbientLife: &disabled})
	if err := route(ctx, []string{"update", "--ambient-life=off"}); err != nil {
		t.Fatalf("route: %v", err)
	}
	requests := ctx.Requests()
	if len(requests) != 2 || requests[0].Method != "GET" || requests[1].Method != "PUT" {
		t.Fatalf("unexpected requests: %+v", requests)
	}
	payload, ok := requests[1].Payload.(Config)
	if !ok {
		t.Fatalf("PUT payload type = %T, want Config", requests[1].Payload)
	}
	if payload.AmbientLife == nil || *payload.AmbientLife || payload.Scene != "park" || payload.QualityProfile != "high" {
		t.Fatalf("unexpected updated config: %+v", payload)
	}
}

func TestUpdateRejectsMissingOrInvalidFlag(t *testing.T) {
	for _, args := range [][]string{{"update"}, {"update", "--ambient-life=maybe"}} {
		ctx := clitest.NewContext(t)
		if err := route(ctx, args); err == nil {
			t.Fatalf("expected error for %v", args)
		}
	}
}
