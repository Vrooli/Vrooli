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

// standalone selects a one-shot setup command. Everything else, including
// an unknown command, must pass the server lifecycle check before startup.
func standalone(args []string) func(context.Context) error {
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "prepare-portal-owner":
		return func(ctx context.Context) error {
			return preparePortalOwner(ctx, args[1:], os.Stdout, os.Stderr, desktophelper.OpenDesktopLogin)
		}
	case "verify-pan-enrollment":
		return func(ctx context.Context) error {
			return verifyPanEnrollment(ctx, args[1:], os.Stdout, os.Stderr)
		}
	}
	return nil
}

func main() {
	// The lifecycle builds a named component. Self-rebuild would select
	// the API's main package instead. Only the two one-shot commands run
	// outside the lifecycle and neither can fall through to the server.
	if cmd := standalone(os.Args[1:]); preflight.Run(preflight.Config{
		ScenarioName: "device-control", DisableStaleness: true,
		DisableLifecycleGuard: cmd != nil,
	}) {
		return
	} else if cmd != nil {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err := cmd(ctx)
		cancel()
		if err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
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
