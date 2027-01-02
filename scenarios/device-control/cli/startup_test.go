package main

import (
	"context"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestAgentCLIRegistersOffline(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DEVICE_CONTROL_API_BASE_URL", "")
	t.Setenv(cliutil.EnvIdentityToken, "local-fixture")
	t.Cleanup(cliutil.SetPortLookupRunner(func(_ context.Context, target, port string) cliutil.ScenarioPortOutcome {
		t.Errorf("registration tried to discover %s %s before command arguments were parsed", target, port)
		return cliutil.ScenarioPortOutcome{}
	}))
	if _, err := NewApp(); err != nil {
		t.Fatal(err)
	}
}
