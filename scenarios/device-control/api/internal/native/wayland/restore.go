package wayland

import (
	"log/slog"

	"github.com/godbus/dbus/v5"
)

// RestoreGrant belongs to a single serialized companion. Only an explicitly
// started RemoteDesktop session can consume or replace a portal permission.
type RestoreGrant struct {
	Store interface {
		Take() (string, error)
		Remember(string) error
	}
	token       string
	sessionOnly bool
}

func (g *RestoreGrant) selectDevices(options map[string]dbus.Variant) {
	mode := uint32(1) // this application lifetime
	token := g.token
	g.token = ""
	if g.Store != nil && !g.sessionOnly {
		mode = 2 // request until revoked, subject to the desktop user's choice
		if token == "" {
			var err error
			token, err = g.Store.Take()
			if err != nil {
				token = ""
				mode = 1
				g.sessionOnly = true
				slog.Warn("Desktop permissions unavailable. Asking the portal for session-only access.")
			}
		}
	}
	options["persist_mode"] = dbus.MakeVariant(mode)
	if token != "" {
		options["restore_token"] = dbus.MakeVariant(token)
	}
}

func (g *RestoreGrant) remember(token string) {
	if token == "" {
		return
	}
	if g.Store != nil && !g.sessionOnly {
		if err := g.Store.Remember(token); err == nil {
			return
		}
		slog.Warn("Desktop permission could only be remembered for this login")
	}
	g.token = token
}
