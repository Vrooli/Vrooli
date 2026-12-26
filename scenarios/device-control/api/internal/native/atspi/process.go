package atspi

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Application identifies one accessible root on the explicitly bound bus.
// Names are presentation only: callers must retain Ref rather than resolve a
// later selection by name or PID, either of which can be reused.
type Application struct {
	Ref  Ref
	Name string
}

// Applications reads root names, never field contents. Non-accessible bus
// clients and other users are omitted. A bounded scan fails rather than
// presenting an apparently complete list after cancellation or overflow.
func (c *Client) Applications(ctx context.Context, busID string) ([]Application, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if c.guard == nil || len(busID) != 32 || ctx.Err() != nil {
		return nil, ErrRefused
	}
	body, err := c.wire.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.GetId")
	var actualID string
	if err != nil || dbus.Store(body, &actualID) != nil || actualID != busID {
		return nil, ErrRefused
	}
	body, err = c.wire.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames")
	var names []string
	if err != nil || dbus.Store(body, &names) != nil || len(names) > 512 {
		return nil, ErrRefused
	}
	result := make([]Application, 0)
	seen := make(map[string]bool)
	bytes := 0
	for _, owner := range names {
		if ctx.Err() != nil {
			return nil, ErrRefused
		}
		if !strings.HasPrefix(owner, ":") || seen[owner] {
			continue
		}
		seen[owner] = true
		body, err := c.wire.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.GetConnectionUnixProcessID", owner)
		var pid uint32
		if err != nil || dbus.Store(body, &pid) != nil || pid == 0 {
			continue
		}
		ref := Ref{BusID: busID, Owner: owner, Path: "/org/a11y/atspi/accessible/root", PID: pid}
		if c.guard(ctx, ref) != nil {
			return nil, ErrRefused
		}
		name, err := c.Name(ctx, ref)
		if err != nil {
			continue
		}
		body, err = c.wire.call(ctx, ref.Owner, ref.Path, "org.a11y.atspi.Accessible.GetRole")
		var role uint32
		// ATSPI_ROLE_APPLICATION. The registry's desktop root is not an app.
		if err != nil || dbus.Store(body, &role) != nil || role != atspiRoleApplication {
			continue
		}
		if c.identity(ctx, ref) != nil {
			return nil, ErrRefused
		}
		bytes += len(name)
		if len(result) >= 128 || bytes > 64*1024 {
			return nil, ErrRefused
		}
		result = append(result, Application{Ref: ref, Name: name})
	}
	if ctx.Err() != nil {
		return nil, ErrRefused
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Ref.Owner < result[j].Ref.Owner
	})
	return result, nil
}

// ApplicationWindow is the optional top-level window summary the accessibility
// bus can establish for one application root. The *Known flags distinguish an
// observed false from a fact the bus did not provide, so absent data is never
// presented as a zero-sized or unfocused window.
type ApplicationWindow struct {
	X, Y           int32
	Width, Height  uint32
	BoundsKnown    bool
	Focused        bool
	FocusedKnown   bool
	Minimized      bool
	MinimizedKnown bool
}

// ApplicationWindow reads bounded metadata for the top-level window children
// of one exact application root. It prefers a bounded read over failing the
// whole application catalog: unsupported or slow objects yield ok=false or a
// partially known summary.
func (c *Client) ApplicationWindow(ctx context.Context, app Application) (ApplicationWindow, bool) {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	var result ApplicationWindow
	children, err := c.Children(ctx, app.Ref)
	if err != nil {
		return result, false
	}
	type windowBounds struct {
		x, y          int32
		width, height uint32
	}
	found, stateRead := false, false
	var fallbackBounds, activeBounds windowBounds
	fallbackKnown, activeKnown := false, false
	for index, child := range children {
		if index >= 16 || ctx.Err() != nil {
			break
		}
		role, err := c.Role(ctx, child)
		if err != nil || (role != 23 && role != 16 && role != 69) {
			continue
		}
		found = true
		active := false
		if states, stateErr := c.State(ctx, child); stateErr == nil {
			stateRead = true
			for _, state := range states {
				switch state {
				case "active", "focused":
					active = true
					result.Focused = true
				case "iconified":
					result.Minimized = true
				}
			}
		}
		x, y, width, height, ok, boundsErr := c.Bounds(ctx, child)
		if boundsErr != nil || !ok {
			continue
		}
		// Prefer the active/focused window's bounds; an app can expose several
		// top-level window children and the first is not necessarily the one
		// the user is looking at.
		if active && !activeKnown {
			activeBounds = windowBounds{x: x, y: y, width: width, height: height}
			activeKnown = true
		} else if !fallbackKnown {
			fallbackBounds = windowBounds{x: x, y: y, width: width, height: height}
			fallbackKnown = true
		}
	}
	if activeKnown {
		result.X, result.Y, result.Width, result.Height = activeBounds.x, activeBounds.y, activeBounds.width, activeBounds.height
		result.BoundsKnown = true
	} else if fallbackKnown {
		result.X, result.Y, result.Width, result.Height = fallbackBounds.x, fallbackBounds.y, fallbackBounds.width, fallbackBounds.height
		result.BoundsKnown = true
	}
	if stateRead {
		result.FocusedKnown = true
		result.MinimizedKnown = true
	}
	return result, found
}

func (c *Client) ProcessRoot(ctx context.Context, busID string, pid uint32) (Ref, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	body, err := c.wire.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames")
	var names []string
	if pid == 0 || err != nil || dbus.Store(body, &names) != nil || len(names) > 512 {
		return Ref{}, ErrRefused
	}
	var found Ref
	for _, name := range names {
		if !strings.HasPrefix(name, ":") {
			continue
		}
		body, err := c.wire.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.GetConnectionUnixProcessID", name)
		var candidate uint32
		if err != nil || dbus.Store(body, &candidate) != nil || candidate != pid {
			continue
		}
		ref := Ref{BusID: busID, Owner: name, Path: "/org/a11y/atspi/accessible/root", PID: pid}
		if _, err := c.Name(ctx, ref); err != nil {
			continue
		}
		if found.Owner != "" {
			return Ref{}, ErrRefused
		}
		found = ref
	}
	if found.Owner == "" {
		return Ref{}, ErrRefused
	}
	return found, nil
}

func (c *Client) Editable(ctx context.Context, ref Ref) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if c.identity(ctx, ref) != nil {
		return false, ErrRefused
	}
	body, err := c.wire.call(ctx, ref.Owner, ref.Path, "org.a11y.atspi.Accessible.GetRole")
	var role uint32
	if err != nil || dbus.Store(body, &role) != nil {
		return false, ErrRefused
	}
	// ATSPI_ROLE_PASSWORD_TEXT. Never cache or expose password contents.
	if role == 40 {
		return false, nil
	}
	body, err = c.wire.call(ctx, ref.Owner, ref.Path, "org.a11y.atspi.Accessible.GetInterfaces")
	var interfaces []string
	if err != nil || dbus.Store(body, &interfaces) != nil || len(interfaces) > 64 {
		return false, ErrRefused
	}
	for _, name := range interfaces {
		if name == "org.a11y.atspi.EditableText" {
			return true, nil
		}
	}
	return false, nil
}
