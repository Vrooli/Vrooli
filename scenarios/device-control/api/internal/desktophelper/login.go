package desktophelper

import (
	"context"
	"errors"
	"fmt"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
)

// Login deliberately exposes no screen, clipboard, input or grant operations.
type Login interface {
	CheckSession(context.Context) error
	Close() error
}
type OpenLogin func(context.Context, Config) (Login, error)

var (
	ErrLoginChanged       = errors.New("desktop login changed during verification")
	ErrSharingUnavailable = errors.New("the Wayland desktop portal is unavailable or lacks monitor and remote interaction support")
)

func OpenDesktopLogin(ctx context.Context, cfg Config) (Login, error) {
	if cfg.WaylandBackend != "" {
		return wayland.NewForSession(ctx, cfg.WaylandBackend, cfg.SessionID)
	}
	return OpenX11Session(ctx, cfg.Display, cfg.XAuthorityFile, cfg.SessionID)
}

// VerifyLogin is shared with the advanced configuration command. Keep the
// same login open across a confirmation and check it again before committing.
func VerifyLogin(ctx context.Context, cfg *Config, open OpenLogin, confirm func(context.Context) error) error {
	login, err := open(ctx, *cfg)
	if err != nil {
		return fmt.Errorf("desktop login unavailable, check the selected session and host CLI: %w", err)
	}
	defer login.Close()
	if portal, ok := login.(interface{ CheckSharing(context.Context) error }); ok && portal.CheckSharing(ctx) != nil {
		return ErrSharingUnavailable
	}
	if cfg.AccessibilitySocket != "" {
		cfg.AccessibilityBusID, err = atspi.RegistryID(ctx, cfg.AccessibilitySocket, login.CheckSession)
		if err != nil {
			return fmt.Errorf("accessibility registry unavailable: %w", err)
		}
	}
	if ctx.Err() != nil {
		return ErrLoginChanged
	}
	if confirm != nil {
		if err = confirm(ctx); err != nil {
			return err
		}
	}
	if ctx.Err() != nil || login.CheckSession(ctx) != nil {
		return ErrLoginChanged
	}
	return nil
}
