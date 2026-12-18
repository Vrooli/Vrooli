package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) > 1 && os.Args[1] == "prepare-portal-owner" {
		if err := preparePortalOwner(ctx, os.Args[2:], os.Stdout, os.Stderr, desktophelper.OpenDesktopLogin); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "verify-pan-enrollment" {
		if err := verifyPanEnrollment(ctx, os.Args[2:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// The lifecycle builds this named component; API-default self-rebuild would
	// select the wrong main package for the helper.
	if preflight.Run(preflight.Config{ScenarioName: "device-control", DisableStaleness: true}) {
		return
	}
	processEnv, err := desktophelper.WaitForOwner(ctx, environment.OSReader{})
	if err != nil {
		if ctx.Err() == nil {
			// Invalid runtime directory permissions cannot authorize this login.
			slog.Error("automatic desktop setup unavailable", "error", err)
			<-ctx.Done()
		}
		return
	}
	session := desktophelper.SessionEnvironment{SessionType: environment.Value(processEnv, "XDG_SESSION_TYPE"), WaylandDisplay: environment.Value(processEnv, "WAYLAND_DISPLAY")}
	session.RuntimeInstanceID = environment.Value(processEnv, "VROOLI_RUNTIME_INSTANCE_ID")
	session.ComponentGeneration = environment.Value(processEnv, "VROOLI_COMPONENT_GENERATION")
	run(ctx, environment.Value(processEnv, desktophelper.HelperEnv), environment.Value(processEnv, desktophelper.OwnerEnv), session)
}

func run(ctx context.Context, helperConfig, ownerConfig string, session desktophelper.SessionEnvironment) {
	// The API provisions the public helper config concurrently on first launch.
	// Wait briefly for publication before entering the normal failure backoff.
	if ownerConfig != "" && helperConfig != "" {
		for i := 0; i < 20; i++ {
			if _, err := os.Lstat(helperConfig); !os.IsNotExist(err) {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	for ctx.Err() == nil {
		err := desktophelper.RunBound(ctx, helperConfig, ownerConfig, session)
		if ctx.Err() != nil {
			return
		}
		// A locked or unavailable optional desktop must not tear down the API/UI.
		// Process liveness is not capture/input readiness; admission still requires
		// the bound socket, signed grant, and fresh native/session checks.
		slog.Error("desktop helper unavailable; retrying bootstrap", "error", err)
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
