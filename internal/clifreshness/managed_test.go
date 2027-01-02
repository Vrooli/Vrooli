package clifreshness

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestManagedRuntimeBeforeOptOutAndToolDiscovery(t *testing.T) {
	release, guard, recover := runningRuntime, activationActive, recoverRootBundleAtStartup
	t.Cleanup(func() { runningRuntime, activationActive, recoverRootBundleAtStartup = release, guard, recover })
	t.Setenv(EnvDisable, "0")
	t.Setenv(buildinfo.SourceRootEnvVar, "other")
	t.Setenv(buildinfo.SourceRootFallbackEnvVar, "other")
	var order []string
	guarded := true
	activationActive = func() bool { return guarded }
	recoverRootBundleAtStartup = func(context.Context) (bool, error) { order = append(order, "recover"); return false, nil }
	runningRuntime = func(context.Context) (string, error) {
		order = append(order, "check")
		return "", errors.New("bad signature")
	}
	run := func() RefreshResult {
		return MaybeReexecUserCommand(t.Context(), "other", []string{"version"}, io.Discard, func() { t.Fatal("looked for development tools") })
	}
	if got := run(); got.Disposition != RefreshBlocked || got.Failure != FailureManagedRelease {
		t.Fatalf("stale release %+v", got)
	}
	if len(order) != 2 || order[0] != "recover" || order[1] != "check" {
		t.Fatalf("recovery sequence %v", order)
	}
	runningRuntime = func(context.Context) (string, error) { return "selected", nil }
	if got := run(); got.Disposition != RefreshBlocked || got.Failure != FailureActivationInProgress {
		t.Fatalf("activation %+v", got)
	}
	guarded = false
	if got := run(); got.Disposition != RefreshContinue || CurrentProcessVerified() {
		t.Fatalf("authenticated runtime %+v, checkout verified %t", got, CurrentProcessVerified())
	}
	for _, key := range []string{buildinfo.SourceRootEnvVar, buildinfo.SourceRootFallbackEnvVar} {
		if os.Getenv(key) != "selected" {
			t.Fatal("ambient source still selected", key)
		}
	}
}
