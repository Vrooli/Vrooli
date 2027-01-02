package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestStartupFailureDesktopUsesOnlyWhitelistedStageCode(t *testing.T) {
	err := fmt.Errorf("private path detail: %w", fmt.Errorf("C:\\Users\\operator\\.vrooli\\secret"))
	for _, test := range []struct {
		stage startupStage
		code  string
	}{
		{startupRuntimeHome, "runtime_home"},
		{startupStateRoots, "state_roots"},
		{startupRunner, "runner_prepare"},
		{startupStateRoute, "state_route"},
		{"'arbitrary stage'", "unknown"},
	} {
		got := startupFailure(test.stage, err, true)
		want := "STARTUP_STAGE=" + test.code + "\n"
		if got != want {
			t.Errorf("desktop stage %q = %q, want %q", test.stage, got, want)
		}
		for _, leaked := range []string{"private", "Users", "secret", "operator"} {
			if strings.Contains(got, leaked) {
				t.Errorf("desktop diagnostic leaked %q: %q", leaked, got)
			}
		}
	}
}

func TestStartupFailureNonDesktopKeepsDetailedStageError(t *testing.T) {
	err := fmt.Errorf("private path detail")
	for _, test := range []struct {
		stage startupStage
		label string
	}{
		{startupRuntimeHome, "configure compiled runtime home"},
		{startupStateRoots, "configure operator state roots"},
		{startupRunner, "prepare apply runner executable"},
		{startupStateRoute, "route operator state roots"},
	} {
		got := startupFailure(test.stage, err, false)
		want := test.label + ": private path detail\n"
		if got != want {
			t.Errorf("non-desktop stage %q = %q, want %q", test.stage, got, want)
		}
	}
}
